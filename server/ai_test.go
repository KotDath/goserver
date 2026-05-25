package main

import (
	"encoding/json"
	"testing"
)

func TestParseRouteDecision(t *testing.T) {
	decision, err := parseRouteDecision(`{"route":"tool","tool_policy":"required","reason":"needs runtime data"}`)
	if err != nil {
		t.Fatalf("parseRouteDecision returned error: %v", err)
	}
	if decision.Route != RouteTool {
		t.Fatalf("route = %q, want %q", decision.Route, RouteTool)
	}
	if decision.Reason != "needs runtime data" {
		t.Fatalf("reason = %q", decision.Reason)
	}
	if decision.ToolPolicy != ToolPolicyRequired {
		t.Fatalf("tool policy = %q, want %q", decision.ToolPolicy, ToolPolicyRequired)
	}
}

func TestParseRouteDecisionRejectsUnknownRoute(t *testing.T) {
	if _, err := parseRouteDecision(`{"route":"unknown","reason":"x"}`); err == nil {
		t.Fatal("parseRouteDecision accepted an unknown route")
	}
}

func TestParseRouteDecisionRejectsInvalidJSON(t *testing.T) {
	if _, err := parseRouteDecision(`not json`); err == nil {
		t.Fatal("parseRouteDecision accepted invalid JSON")
	}
}

func TestFallbackRoute(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"health", "Проверь состояние сервера", RouteTool},
		{"search", "Найди свежую информацию про LFM2.5", RouteTool},
		{"summary", "Суммируй этот длинный текст", RouteSummarize},
		{"aurora", "Как QML общается с Go на Аврора?", RouteAuroraHelp},
		{"go", "Как передается API key в Go server?", RouteGoServer},
		{"general", "Привет, как дела?", RouteGeneral},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := fallbackRoute(tt.input)
			if got.Route != tt.want {
				t.Fatalf("fallbackRoute(%q) = %q, want %q", tt.input, got.Route, tt.want)
			}
		})
	}
}

func TestFallbackRouteSetsToolPolicy(t *testing.T) {
	required := fallbackRoute("Найди свежую информацию про llama.cpp")
	if required.ToolPolicy != ToolPolicyRequired {
		t.Fatalf("search policy = %q, want required", required.ToolPolicy)
	}
	notAllowed := fallbackRoute("Привет, расскажи шутку")
	if notAllowed.ToolPolicy != ToolPolicyNotAllowed {
		t.Fatalf("general policy = %q, want not_allowed", notAllowed.ToolPolicy)
	}
}

func TestFallbackToolCall(t *testing.T) {
	call := fallbackToolCall("Проверь состояние сервера")
	if call.FunctionCall == nil {
		t.Fatal("fallbackToolCall returned nil FunctionCall")
	}
	if call.FunctionCall.Name != "server_health" {
		t.Fatalf("tool = %q, want server_health", call.FunctionCall.Name)
	}
}

func TestFallbackToolCallSearch(t *testing.T) {
	call := fallbackToolCall("Найди свежую информацию про LFM2.5")
	if call.FunctionCall == nil {
		t.Fatal("fallbackToolCall returned nil FunctionCall")
	}
	if call.FunctionCall.Name != "web_search" {
		t.Fatalf("tool = %q, want web_search", call.FunctionCall.Name)
	}
}

func TestFallbackToolCallFetch(t *testing.T) {
	call := fallbackToolCall("Прочитай https://example.com/page.")
	if call.FunctionCall == nil {
		t.Fatal("fallbackToolCall returned nil FunctionCall")
	}
	if call.FunctionCall.Name != "web_fetch" {
		t.Fatalf("tool = %q, want web_fetch", call.FunctionCall.Name)
	}
	var args struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal([]byte(call.FunctionCall.Arguments), &args); err != nil {
		t.Fatalf("arguments are not JSON: %v", err)
	}
	if args.URL != "https://example.com/page" {
		t.Fatalf("url = %q", args.URL)
	}
}

func TestWebFetchCallFromSearchResult(t *testing.T) {
	content := `{"results":[{"title":"A","url":"https://example.com/a","snippet":"s"}]}`
	call, ok := webFetchCallFromSearchResult(content)
	if !ok {
		t.Fatal("webFetchCallFromSearchResult returned ok=false")
	}
	if call.FunctionCall == nil || call.FunctionCall.Name != "web_fetch" {
		t.Fatalf("tool call = %#v, want web_fetch", call.FunctionCall)
	}
}
