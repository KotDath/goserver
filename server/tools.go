package main

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tmc/langchaingo/llms"
)

type ToolRegistry struct {
	tools map[string]LocalTool
}

type LocalTool struct {
	Definition llms.Tool
	Run        func(context.Context, string) (string, error)
}

type ToolResult struct {
	Name      string
	Arguments string
	Content   string
	Summary   string
}

func NewToolRegistry() *ToolRegistry {
	registry := &ToolRegistry{tools: map[string]LocalTool{}}
	registry.register(LocalTool{
		Definition: functionTool(
			"server_health",
			"Returns current local Go server status, uptime, active websocket sessions, model id, API key configuration state, and build metadata.",
			map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
		),
		Run: runServerHealthTool,
	})
	registry.register(LocalTool{
		Definition: functionTool(
			"project_info",
			"Returns built-in project architecture information and compile-time build metadata from the Go binary.",
			map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
		),
		Run: runProjectInfoTool,
	})
	registry.register(LocalTool{
		Definition: functionTool(
			"echo_json",
			"Accepts a JSON payload and returns it in a normalized structured result.",
			map[string]any{
				"type": "object",
				"properties": map[string]any{
					"payload": map[string]any{
						"description": "Any JSON value to echo back.",
					},
				},
				"required":             []string{"payload"},
				"additionalProperties": false,
			},
		),
		Run: runEchoJSONTool,
	})
	registry.register(LocalTool{
		Definition: functionTool(
			"web_search",
			"Searches the web using DuckDuckGo and returns current result titles, URLs, and snippets.",
			map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "Search query.",
					},
					"max_results": map[string]any{
						"type":        "integer",
						"description": "Maximum number of results to return, from 1 to 5.",
					},
				},
				"required":             []string{"query"},
				"additionalProperties": false,
			},
		),
		Run: runWebSearchTool,
	})
	registry.register(LocalTool{
		Definition: functionTool(
			"web_fetch",
			"Fetches a public HTTP or HTTPS page and returns cleaned readable text with a strict size limit.",
			map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url": map[string]any{
						"type":        "string",
						"description": "Public HTTP or HTTPS URL to fetch.",
					},
					"max_chars": map[string]any{
						"type":        "integer",
						"description": "Maximum cleaned text characters to return, from 500 to 12000.",
					},
				},
				"required":             []string{"url"},
				"additionalProperties": false,
			},
		),
		Run: runWebFetchTool,
	})
	return registry
}

func (r *ToolRegistry) register(tool LocalTool) {
	r.tools[tool.Definition.Function.Name] = tool
}

func (r *ToolRegistry) Definitions() []llms.Tool {
	definitions := make([]llms.Tool, 0, len(r.tools))
	for _, tool := range r.tools {
		definitions = append(definitions, tool.Definition)
	}
	return definitions
}

func (r *ToolRegistry) CanExecute(call llms.ToolCall) bool {
	if call.FunctionCall == nil {
		return false
	}
	name := strings.TrimSpace(call.FunctionCall.Name)
	if _, ok := r.tools[name]; !ok {
		return false
	}
	args := strings.TrimSpace(call.FunctionCall.Arguments)
	return args == "" || json.Valid([]byte(args))
}

func (r *ToolRegistry) Execute(ctx context.Context, call llms.ToolCall) (ToolResult, error) {
	if call.FunctionCall == nil {
		return ToolResult{}, fmt.Errorf("tool call has no function payload")
	}
	name := strings.TrimSpace(call.FunctionCall.Name)
	tool, ok := r.tools[name]
	if !ok {
		return ToolResult{}, fmt.Errorf("unknown tool %q", name)
	}

	args := strings.TrimSpace(call.FunctionCall.Arguments)
	if args == "" {
		args = "{}"
	}
	if !json.Valid([]byte(args)) {
		return ToolResult{}, fmt.Errorf("invalid JSON arguments for %s", name)
	}

	content, err := tool.Run(ctx, args)
	if err != nil {
		return ToolResult{}, err
	}
	return ToolResult{
		Name:      name,
		Arguments: args,
		Content:   content,
		Summary:   summarizeToolContent(name, content),
	}, nil
}

func functionTool(name, description string, parameters any) llms.Tool {
	return llms.Tool{
		Type: "function",
		Function: &llms.FunctionDefinition{
			Name:        name,
			Description: description,
			Parameters:  parameters,
		},
	}
}

func runServerHealthTool(_ context.Context, _ string) (string, error) {
	return compactJSON(map[string]any{
		"status":             "ok",
		"uptime":             time.Since(startedAt).String(),
		"active_sessions":    activeSessionCount(),
		"cloud_model":        deepSeekModel,
		"local_model":        localManager.CurrentModel(),
		"api_key_configured": strings.TrimSpace(deepSeekAPIKey) != "",
		"build":              buildMetadata(),
	})
}

func runProjectInfoTool(_ context.Context, _ string) (string, error) {
	return compactJSON(map[string]any{
		"app_name":      "GoServer",
		"platform":      "Aurora OS",
		"ui":            "Qt/QML + Sailfish Silica",
		"server":        "Bundled Go HTTP/WebSocket server launched as a Qt QProcess subprocess",
		"transport":     "localhost HTTP and WebSocket on 127.0.0.1:6543",
		"llm_backend":   "DeepSeek via OpenAI-compatible Chat Completions API",
		"cloud_model":   deepSeekModel,
		"local_models":  localModelRegistry,
		"orchestration": "LangChainGo router chain with local tools",
		"build":         buildMetadata(),
	})
}

func runEchoJSONTool(_ context.Context, rawArgs string) (string, error) {
	var args map[string]any
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return "", fmt.Errorf("decode echo_json arguments: %w", err)
	}
	payload, ok := args["payload"]
	if !ok {
		payload = args
	}
	return compactJSON(map[string]any{
		"normalized": true,
		"payload":    payload,
	})
}

type WebSearchResult struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
}

type WebFetchResult struct {
	URL        string `json:"url"`
	Title      string `json:"title,omitempty"`
	Text       string `json:"text"`
	Truncated  bool   `json:"truncated"`
	StatusCode int    `json:"status_code"`
}

func runWebSearchTool(ctx context.Context, rawArgs string) (string, error) {
	var args struct {
		Query      string `json:"query"`
		MaxResults int    `json:"max_results"`
	}
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return "", fmt.Errorf("decode web_search arguments: %w", err)
	}
	args.Query = strings.TrimSpace(args.Query)
	if args.Query == "" {
		return "", fmt.Errorf("web_search query is empty")
	}
	if args.MaxResults <= 0 || args.MaxResults > 5 {
		args.MaxResults = 5
	}

	searchURL := "https://duckduckgo.com/html/?" + url.Values{"q": []string{args.Query}}.Encode()
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, searchURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Aurora GoServer demo)")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("duckduckgo request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("duckduckgo returned status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	results := parseDuckDuckGoHTML(string(body), args.MaxResults)
	return compactJSON(map[string]any{
		"query":   args.Query,
		"results": results,
	})
}

func parseDuckDuckGoHTML(body string, maxResults int) []WebSearchResult {
	if maxResults <= 0 {
		maxResults = 5
	}
	resultPattern := regexp.MustCompile(`(?s)<a[^>]+class="[^"]*result__a[^"]*"[^>]+href="([^"]+)"[^>]*>(.*?)</a>.*?<a[^>]+class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</a>`)
	matches := resultPattern.FindAllStringSubmatch(body, maxResults)
	results := make([]WebSearchResult, 0, len(matches))
	for _, match := range matches {
		results = append(results, WebSearchResult{
			Title:   cleanHTML(match[2]),
			URL:     cleanDuckDuckGoURL(match[1]),
			Snippet: cleanHTML(match[3]),
		})
	}
	return results
}

func runWebFetchTool(ctx context.Context, rawArgs string) (string, error) {
	var args struct {
		URL      string `json:"url"`
		MaxChars int    `json:"max_chars"`
	}
	if err := json.Unmarshal([]byte(rawArgs), &args); err != nil {
		return "", fmt.Errorf("decode web_fetch arguments: %w", err)
	}
	args.URL = strings.TrimSpace(args.URL)
	if args.MaxChars <= 0 {
		args.MaxChars = 5000
	}
	if args.MaxChars < 500 {
		args.MaxChars = 500
	}
	if args.MaxChars > 12000 {
		args.MaxChars = 12000
	}

	fetchURL, err := validateWebFetchURL(args.URL)
	if err != nil {
		return "", err
	}

	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, fetchURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Aurora GoServer demo)")
	req.Header.Set("Accept", "text/html,text/plain;q=0.9,*/*;q=0.1")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("web_fetch request: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return "", fmt.Errorf("web_fetch returned status %d", resp.StatusCode)
	}

	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if contentType != "" && !strings.Contains(contentType, "text/") && !strings.Contains(contentType, "html") && !strings.Contains(contentType, "json") {
		return "", fmt.Errorf("web_fetch unsupported content type %q", contentType)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	text, title := readablePageText(string(body), contentType)
	truncated := len([]rune(text)) > args.MaxChars
	text = limitRunes(text, args.MaxChars)

	return compactJSON(WebFetchResult{
		URL:        fetchURL,
		Title:      title,
		Text:       text,
		Truncated:  truncated,
		StatusCode: resp.StatusCode,
	})
}

func validateWebFetchURL(rawURL string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", fmt.Errorf("parse web_fetch URL: %w", err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", fmt.Errorf("web_fetch supports only http and https URLs")
	}
	host := parsed.Hostname()
	if host == "" {
		return "", fmt.Errorf("web_fetch URL host is empty")
	}
	if isBlockedFetchHost(host) {
		return "", fmt.Errorf("web_fetch refuses local or private host %q", host)
	}
	ips, err := net.LookupIP(host)
	if err != nil {
		return "", fmt.Errorf("resolve web_fetch host %q: %w", host, err)
	}
	for _, ip := range ips {
		if isBlockedFetchIP(ip) {
			return "", fmt.Errorf("web_fetch refuses local or private address %s", ip.String())
		}
	}
	parsed.Fragment = ""
	return parsed.String(), nil
}

func isBlockedFetchHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

func isBlockedFetchIP(ip net.IP) bool {
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified()
}

func readablePageText(body, contentType string) (string, string) {
	if strings.Contains(contentType, "html") || strings.Contains(body, "<html") || strings.Contains(body, "<body") {
		return cleanHTMLDocument(body)
	}
	return strings.Join(strings.Fields(html.UnescapeString(body)), " "), ""
}

func cleanHTMLDocument(body string) (string, string) {
	title := ""
	if match := regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`).FindStringSubmatch(body); len(match) > 1 {
		title = cleanHTML(match[1])
	}

	dropPatterns := []*regexp.Regexp{
		regexp.MustCompile(`(?is)<head[^>]*>.*?</head>`),
		regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`),
		regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`),
		regexp.MustCompile(`(?is)<noscript[^>]*>.*?</noscript>`),
		regexp.MustCompile(`(?is)<svg[^>]*>.*?</svg>`),
		regexp.MustCompile(`(?is)<header[^>]*>.*?</header>`),
		regexp.MustCompile(`(?is)<footer[^>]*>.*?</footer>`),
		regexp.MustCompile(`(?is)<nav[^>]*>.*?</nav>`),
	}
	for _, pattern := range dropPatterns {
		body = pattern.ReplaceAllString(body, " ")
	}
	body = regexp.MustCompile(`(?i)<br\s*/?>|</p>|</div>|</li>|</h[1-6]>`).ReplaceAllString(body, "\n")
	body = cleanHTML(body)
	return body, title
}

func limitRunes(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max])
}

func cleanHTML(value string) string {
	tagPattern := regexp.MustCompile(`<[^>]+>`)
	value = tagPattern.ReplaceAllString(value, " ")
	value = html.UnescapeString(value)
	value = strings.Join(strings.Fields(value), " ")
	return value
}

func cleanDuckDuckGoURL(value string) string {
	value = html.UnescapeString(value)
	parsed, err := url.Parse(value)
	if err == nil {
		if uddg := parsed.Query().Get("uddg"); uddg != "" {
			if decoded, err := url.QueryUnescape(uddg); err == nil {
				return decoded
			}
			return uddg
		}
	}
	return value
}

func compactJSON(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func summarizeToolContent(name, content string) string {
	switch name {
	case "server_health":
		var data struct {
			Status         string `json:"status"`
			Uptime         string `json:"uptime"`
			ActiveSessions int    `json:"active_sessions"`
			CloudModel     string `json:"cloud_model"`
			LocalModel     string `json:"local_model"`
		}
		if json.Unmarshal([]byte(content), &data) == nil {
			return fmt.Sprintf("status=%s, uptime=%s, sessions=%d, cloud=%s, local=%s", data.Status, data.Uptime, data.ActiveSessions, data.CloudModel, data.LocalModel)
		}
	case "project_info":
		return "built-in project architecture and build metadata returned"
	case "echo_json":
		return "JSON payload normalized"
	case "web_search":
		var data struct {
			Results []WebSearchResult `json:"results"`
		}
		if json.Unmarshal([]byte(content), &data) == nil {
			return "DuckDuckGo returned " + strconv.Itoa(len(data.Results)) + " results"
		}
		return "DuckDuckGo search completed"
	case "web_fetch":
		var data WebFetchResult
		if json.Unmarshal([]byte(content), &data) == nil {
			if data.Title != "" {
				return "Fetched page: " + data.Title
			}
			return "Fetched page: " + data.URL
		}
		return "Web page fetched"
	}
	if len(content) > 160 {
		return content[:160] + "..."
	}
	return content
}
