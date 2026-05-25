package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/tmc/langchaingo/llms"
)

const (
	RouteAuroraHelp = "aurora_help"
	RouteGoServer   = "go_server"
	RouteSummarize  = "summarize"
	RouteTool       = "tool"
	RouteGeneral    = "general"

	ToolPolicyNotAllowed = "not_allowed"
	ToolPolicyOptional   = "optional"
	ToolPolicyRequired   = "required"
)

type RouteDecision struct {
	Route      string `json:"route"`
	Reason     string `json:"reason"`
	ToolPolicy string `json:"tool_policy"`
}

type Workflow struct {
	model   llms.Model
	tools   *ToolRegistry
	backend string
	modelID string
}

func NewWorkflow(model llms.Model, backend string, modelID string) *Workflow {
	return &Workflow{
		model:   model,
		tools:   NewToolRegistry(),
		backend: backend,
		modelID: modelID,
	}
}

func (w *Workflow) HandleMessage(ctx context.Context, session *ClientSession, priorHistory []ChatMessage, content string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()

	var decision RouteDecision
	if w.backend == BackendLocal {
		decision = fallbackRoute(content)
		decision.Reason = "Local backend uses deterministic routing to avoid an extra CPU inference pass."
	} else {
		var err error
		decision, err = w.Route(ctx, content)
		if err != nil {
			decision = fallbackRoute(content)
			decision.Reason = "Router LLM failed, deterministic fallback was used: " + err.Error()
		}
	}

	sendMessage(session.Conn, ChatResponse{
		Type:       "route",
		Stage:      "route_selected",
		Backend:    w.backend,
		Model:      w.modelID,
		Route:      decision.Route,
		ToolPolicy: decision.ToolPolicy,
		Content:    decision.Reason,
		Done:       false,
	})

	switch decision.ToolPolicy {
	case ToolPolicyOptional, ToolPolicyRequired:
		return w.runToolWorkflow(ctx, session, priorHistory, content, decision)
	}

	switch decision.Route {
	case RouteSummarize, RouteAuroraHelp, RouteGoServer, RouteGeneral:
		return w.runPromptWorkflow(ctx, session, priorHistory, content, decision.Route)
	default:
		return w.runPromptWorkflow(ctx, session, priorHistory, content, RouteGeneral)
	}
}

func (w *Workflow) Route(ctx context.Context, content string) (RouteDecision, error) {
	messages := []llms.MessageContent{
		llms.TextParts(llms.ChatMessageTypeSystem, routerPrompt()),
		llms.TextParts(llms.ChatMessageTypeHuman, content),
	}

	resp, err := w.model.GenerateContent(ctx, messages,
		llms.WithJSONMode(),
		llms.WithTemperature(0),
	)
	if err != nil {
		return RouteDecision{}, err
	}
	if len(resp.Choices) == 0 {
		return RouteDecision{}, errors.New("empty router response")
	}
	return parseRouteDecision(resp.Choices[0].Content)
}

func (w *Workflow) runPromptWorkflow(ctx context.Context, session *ClientSession, priorHistory []ChatMessage, content, route string) (string, error) {
	messages := buildPromptMessages(promptForRoute(route), priorHistory, content)
	return w.streamFinalAnswer(ctx, session, route, "", messages)
}

func (w *Workflow) runToolWorkflow(ctx context.Context, session *ClientSession, priorHistory []ChatMessage, content string, decision RouteDecision) (string, error) {
	messages := buildPromptMessages(toolPlannerPrompt(), priorHistory, content)
	if w.backend == BackendLocal && decision.ToolPolicy == ToolPolicyRequired {
		toolCalls := []llms.ToolCall{fallbackToolCall(content)}
		return w.runToolResultWorkflow(ctx, session, messages, toolCalls, content, decision)
	}

	resp, err := w.model.GenerateContent(ctx, messages,
		llms.WithTools(w.tools.Definitions()),
		llms.WithToolChoice("auto"),
		llms.WithTemperature(0),
	)
	if err != nil {
		if decision.ToolPolicy == ToolPolicyOptional {
			messages = append(messages, llms.TextParts(llms.ChatMessageTypeHuman,
				"Tool calling was unavailable. Answer directly in Russian without inventing live data.",
			))
			return w.streamFinalAnswer(ctx, session, decision.Route, "", messages)
		}
		toolCalls := []llms.ToolCall{fallbackToolCall(content)}
		return w.runToolResultWorkflow(ctx, session, messages, toolCalls, content, decision)
	}
	if len(resp.Choices) == 0 {
		return "", errors.New("empty tool planning response")
	}

	choice := resp.Choices[0]
	toolCalls := choice.ToolCalls
	if len(toolCalls) == 0 {
		if decision.ToolPolicy == ToolPolicyOptional {
			messages = append(messages, llms.TextParts(llms.ChatMessageTypeHuman,
				"No tool call was selected. Answer directly in Russian without inventing live data.",
			))
			return w.streamFinalAnswer(ctx, session, decision.Route, "", messages)
		}
		toolCalls = []llms.ToolCall{fallbackToolCall(content)}
	}
	return w.runToolResultWorkflow(ctx, session, messages, toolCalls, content, decision)
}

func (w *Workflow) runToolResultWorkflow(ctx context.Context, session *ClientSession, messages []llms.MessageContent, toolCalls []llms.ToolCall, content string, decision RouteDecision) (string, error) {
	if decision.ToolPolicy == ToolPolicyRequired {
		for _, call := range toolCalls {
			if !w.tools.CanExecute(call) {
				toolCalls = []llms.ToolCall{fallbackToolCall(content)}
				break
			}
		}
	}

	for i := range toolCalls {
		if toolCalls[i].ID == "" {
			toolCalls[i].ID = fmt.Sprintf("tool_call_%d", i+1)
		}
	}

	assistantWithTools := llms.MessageContent{Role: llms.ChatMessageTypeAI}
	for _, call := range toolCalls {
		assistantWithTools.Parts = append(assistantWithTools.Parts, call)
	}
	messages = append(messages, assistantWithTools)

	var firstToolName string
	hasExplicitFetch := hasToolCallNamed(toolCalls, "web_fetch")
	for _, call := range toolCalls {
		result, err := w.executeAndAppendToolResult(ctx, session, &messages, call, decision)
		if err != nil {
			return "", err
		}
		if firstToolName == "" {
			firstToolName = result.Name
		}
		if result.Name == "web_search" && !hasExplicitFetch {
			fetchCall, ok := webFetchCallFromSearchResult(result.Content)
			if ok {
				messages = append(messages, llms.MessageContent{
					Role:  llms.ChatMessageTypeAI,
					Parts: []llms.ContentPart{fetchCall},
				})
				if _, err := w.executeAndAppendToolResult(ctx, session, &messages, fetchCall, decision); err != nil {
					w.appendToolErrorResult(session, &messages, fetchCall, decision, err)
				}
			}
		}
	}

	messages = append(messages, llms.TextParts(llms.ChatMessageTypeHuman,
		"Use the tool result above to answer the user in Russian. Mention concrete values from the tool result. Do not call more tools.",
	))

	return w.streamFinalAnswer(ctx, session, decision.Route, firstToolName, messages)
}

func (w *Workflow) executeAndAppendToolResult(ctx context.Context, session *ClientSession, messages *[]llms.MessageContent, call llms.ToolCall, decision RouteDecision) (ToolResult, error) {
	result, err := w.tools.Execute(ctx, call)
	if err != nil {
		return ToolResult{}, err
	}

	sendMessage(session.Conn, ChatResponse{
		Type:       "tool",
		Stage:      "tool_called",
		Backend:    w.backend,
		Model:      w.modelID,
		Route:      decision.Route,
		Tool:       result.Name,
		ToolPolicy: decision.ToolPolicy,
		Content:    result.Summary,
		Metadata: map[string]any{
			"arguments": result.Arguments,
		},
		Done: false,
	})

	*messages = append(*messages, llms.MessageContent{
		Role: llms.ChatMessageTypeTool,
		Parts: []llms.ContentPart{
			llms.ToolCallResponse{
				ToolCallID: call.ID,
				Name:       result.Name,
				Content:    result.Content,
			},
		},
	})
	return result, nil
}

func (w *Workflow) appendToolErrorResult(session *ClientSession, messages *[]llms.MessageContent, call llms.ToolCall, decision RouteDecision, err error) {
	name := ""
	if call.FunctionCall != nil {
		name = call.FunctionCall.Name
	}
	content, _ := compactJSON(map[string]any{
		"error": err.Error(),
	})
	sendMessage(session.Conn, ChatResponse{
		Type:       "tool",
		Stage:      "tool_called",
		Backend:    w.backend,
		Model:      w.modelID,
		Route:      decision.Route,
		Tool:       name,
		ToolPolicy: decision.ToolPolicy,
		Content:    name + " failed: " + err.Error(),
		Metadata: map[string]any{
			"arguments": "{}",
		},
		Done: false,
	})
	*messages = append(*messages, llms.MessageContent{
		Role: llms.ChatMessageTypeTool,
		Parts: []llms.ContentPart{
			llms.ToolCallResponse{
				ToolCallID: call.ID,
				Name:       name,
				Content:    content,
			},
		},
	})
}

func (w *Workflow) streamFinalAnswer(ctx context.Context, session *ClientSession, route, tool string, messages []llms.MessageContent) (string, error) {
	var reply strings.Builder
	resp, err := w.model.GenerateContent(ctx, messages,
		llms.WithTemperature(0.3),
		llms.WithStreamingFunc(func(_ context.Context, chunk []byte) error {
			text := string(chunk)
			if text == "" {
				return nil
			}
			reply.WriteString(text)
			sendMessage(session.Conn, ChatResponse{
				Type:    "chat",
				Stage:   "chat_delta",
				Backend: w.backend,
				Model:   w.modelID,
				Route:   route,
				Tool:    tool,
				Content: text,
				Done:    false,
			})
			return nil
		}),
	)
	if err != nil {
		return "", err
	}

	final := reply.String()
	if final == "" && len(resp.Choices) > 0 {
		final = resp.Choices[0].Content
		if final != "" {
			sendMessage(session.Conn, ChatResponse{
				Type:    "chat",
				Stage:   "chat_delta",
				Backend: w.backend,
				Model:   w.modelID,
				Route:   route,
				Tool:    tool,
				Content: final,
				Done:    false,
			})
		}
	}

	sendMessage(session.Conn, ChatResponse{
		Type:    "chat",
		Stage:   "chat_done",
		Backend: w.backend,
		Model:   w.modelID,
		Route:   route,
		Tool:    tool,
		Done:    true,
	})

	return final, nil
}

func buildPromptMessages(systemPrompt string, priorHistory []ChatMessage, content string) []llms.MessageContent {
	messages := []llms.MessageContent{llms.TextParts(llms.ChatMessageTypeSystem, systemPrompt)}
	for _, item := range trimHistory(priorHistory, 8) {
		switch item.Role {
		case "user":
			messages = append(messages, llms.TextParts(llms.ChatMessageTypeHuman, item.Content))
		case "assistant":
			messages = append(messages, llms.TextParts(llms.ChatMessageTypeAI, item.Content))
		}
	}
	messages = append(messages, llms.TextParts(llms.ChatMessageTypeHuman, content))
	return messages
}

func trimHistory(history []ChatMessage, max int) []ChatMessage {
	if len(history) <= max {
		return history
	}
	return history[len(history)-max:]
}

func parseRouteDecision(raw string) (RouteDecision, error) {
	clean := strings.TrimSpace(raw)
	clean = strings.TrimPrefix(clean, "```json")
	clean = strings.TrimPrefix(clean, "```")
	clean = strings.TrimSuffix(clean, "```")
	clean = strings.TrimSpace(clean)

	var decision RouteDecision
	if err := json.Unmarshal([]byte(clean), &decision); err != nil {
		return RouteDecision{}, fmt.Errorf("parse router JSON: %w", err)
	}
	decision.Route = strings.TrimSpace(decision.Route)
	decision.Reason = strings.TrimSpace(decision.Reason)
	if !isKnownRoute(decision.Route) {
		return RouteDecision{}, fmt.Errorf("unknown route %q", decision.Route)
	}
	if decision.Reason == "" {
		decision.Reason = "Router selected " + decision.Route
	}
	decision.ToolPolicy = strings.TrimSpace(decision.ToolPolicy)
	if !isKnownToolPolicy(decision.ToolPolicy) {
		decision.ToolPolicy = defaultToolPolicy(decision.Route)
	}
	return decision, nil
}

func fallbackRoute(content string) RouteDecision {
	text := strings.ToLower(content)
	switch {
	case containsAny(text, "суммиру", "summary", "summarize", "tl;dr", "кратко", "выдели главное"):
		return RouteDecision{Route: RouteSummarize, ToolPolicy: ToolPolicyNotAllowed, Reason: "The request asks for summarization."}
	case containsAny(text, "найди", "поиск", "поищи", "в интернете", "duckduckgo", "latest", "current", "свеж", "актуальн", "новост", "http://", "https://", "ссылк"):
		return RouteDecision{Route: RouteTool, ToolPolicy: ToolPolicyRequired, Reason: "The request needs web access."}
	case containsAny(text, "состояние", "status", "health", "uptime", "активн", "какая модель", "what model", "что это за приложение", "информация о проекте", "project info", "проверь сервер"):
		return RouteDecision{Route: RouteTool, ToolPolicy: ToolPolicyRequired, Reason: "The request needs runtime or project information from local tools."}
	case containsAny(text, "aurora", "аврора", "qml", "qt", "sailfish", "silica"):
		return RouteDecision{Route: RouteAuroraHelp, ToolPolicy: ToolPolicyNotAllowed, Reason: "The request is about Aurora OS or Qt/QML integration."}
	case containsAny(text, "go", "websocket", "http", "api key", "ключ", "langchain", "langgraph", "deepseek", "сервер"):
		return RouteDecision{Route: RouteGoServer, ToolPolicy: ToolPolicyNotAllowed, Reason: "The request is about the Go server or LLM backend."}
	default:
		return RouteDecision{Route: RouteGeneral, ToolPolicy: ToolPolicyNotAllowed, Reason: "No specialized route matched."}
	}
}

func fallbackToolCall(content string) llms.ToolCall {
	name := "project_info"
	args := "{}"
	text := strings.ToLower(content)
	if directURL := extractFirstHTTPURL(content); directURL != "" {
		name = "web_fetch"
		payload, _ := json.Marshal(map[string]any{"url": directURL, "max_chars": 5000})
		args = string(payload)
	}
	if name == "project_info" && containsAny(text, "найди", "поиск", "поищи", "в интернете", "duckduckgo", "latest", "current", "свеж", "актуальн", "новост") {
		name = "web_search"
		payload, _ := json.Marshal(map[string]any{"query": content, "max_results": 5})
		args = string(payload)
	}
	if name == "project_info" && containsAny(text, "состояние", "status", "health", "uptime", "активн", "какая модель", "проверь сервер") {
		name = "server_health"
	}
	if name == "project_info" && containsAny(text, "json", "echo") {
		name = "echo_json"
		payload, _ := json.Marshal(map[string]any{"payload": content})
		args = string(payload)
	}
	return llms.ToolCall{
		ID:   "fallback_tool_call",
		Type: "function",
		FunctionCall: &llms.FunctionCall{
			Name:      name,
			Arguments: args,
		},
	}
}

func hasToolCallNamed(calls []llms.ToolCall, name string) bool {
	for _, call := range calls {
		if call.FunctionCall != nil && call.FunctionCall.Name == name {
			return true
		}
	}
	return false
}

func webFetchCallFromSearchResult(content string) (llms.ToolCall, bool) {
	var data struct {
		Results []WebSearchResult `json:"results"`
	}
	if json.Unmarshal([]byte(content), &data) != nil || len(data.Results) == 0 {
		return llms.ToolCall{}, false
	}
	pageURL := strings.TrimSpace(data.Results[0].URL)
	if pageURL == "" {
		return llms.ToolCall{}, false
	}
	payload, _ := json.Marshal(map[string]any{"url": pageURL, "max_chars": 5000})
	return llms.ToolCall{
		ID:   "auto_web_fetch_1",
		Type: "function",
		FunctionCall: &llms.FunctionCall{
			Name:      "web_fetch",
			Arguments: string(payload),
		},
	}, true
}

func extractFirstHTTPURL(content string) string {
	matches := regexp.MustCompile(`https?://[^\s<>"']+`).FindString(content)
	return strings.TrimRight(matches, ".,;:!?)]}")
}

func isKnownRoute(route string) bool {
	switch route {
	case RouteAuroraHelp, RouteGoServer, RouteSummarize, RouteTool, RouteGeneral:
		return true
	default:
		return false
	}
}

func isKnownToolPolicy(policy string) bool {
	switch policy {
	case ToolPolicyNotAllowed, ToolPolicyOptional, ToolPolicyRequired:
		return true
	default:
		return false
	}
}

func defaultToolPolicy(route string) string {
	if route == RouteTool {
		return ToolPolicyRequired
	}
	return ToolPolicyNotAllowed
}

func containsAny(text string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

func routerPrompt() string {
	return `Classify the user request into exactly one route.

Routes:
- aurora_help: Aurora OS, Qt/QML, Sailfish Silica, local subprocess, localhost integration.
- go_server: Go backend, HTTP/WebSocket protocol, build, API key, LangChainGo, DeepSeek backend.
- summarize: summarization, compression, extracting main points.
- tool: requests requiring live local runtime facts, server status, model information, project metadata, or web search.
- general: ordinary chat.

Return only a JSON object with this shape:
{"route":"tool","tool_policy":"required","reason":"short reason"}

Tool policy:
- not_allowed: no tool should be called.
- optional: a tool may help, but direct answer is acceptable.
- required: the user asks for live local or web data, so a tool is required.`
}

func promptForRoute(route string) string {
	switch route {
	case RouteAuroraHelp:
		return "You are an Aurora OS Qt/QML integration assistant. Answer in Russian. Focus on QML, Sailfish Silica, local Go subprocesses, localhost HTTP/WebSocket communication, and Aurora packaging."
	case RouteGoServer:
		return "You are a Go backend assistant for this Aurora demo. Answer in Russian. Focus on Go handlers, WebSocket protocol, build-time API key injection, LangChainGo, and DeepSeek."
	case RouteSummarize:
		return "Summarize the user's content in Russian. Be concise, structured, and preserve important technical details."
	default:
		return "You are a helpful assistant inside an Aurora OS demo app. Answer in Russian unless the user asks otherwise."
	}
}

func toolPlannerPrompt() string {
	return `You are an assistant inside a local Aurora OS demo app. The user needs local runtime/project facts.
Use one of the available tools when it helps:
- server_health for current server status, uptime, sessions, model and API key state.
- project_info for built-in project architecture and build metadata.
- echo_json for structured JSON echo/normalization.
- web_search for current internet information through DuckDuckGo.
- web_fetch for reading a specific public HTTP/HTTPS page.
After the tool result is available, answer in Russian with a concise explanation.`
}
