package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/tmc/langchaingo/llms"
)

func TestToolRegistryExecuteServerHealth(t *testing.T) {
	registry := NewToolRegistry()
	result, err := registry.Execute(context.Background(), llms.ToolCall{
		ID:   "call_1",
		Type: "function",
		FunctionCall: &llms.FunctionCall{
			Name:      "server_health",
			Arguments: "{}",
		},
	})
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal([]byte(result.Content), &payload); err != nil {
		t.Fatalf("tool result is not JSON: %v", err)
	}
	if payload["status"] != "ok" {
		t.Fatalf("status = %v, want ok", payload["status"])
	}
	if payload["cloud_model"] != deepSeekModel {
		t.Fatalf("cloud_model = %v, want %s", payload["cloud_model"], deepSeekModel)
	}
}

func TestToolRegistryExecuteProjectInfo(t *testing.T) {
	registry := NewToolRegistry()
	result, err := registry.Execute(context.Background(), llms.ToolCall{
		ID:   "call_1",
		Type: "function",
		FunctionCall: &llms.FunctionCall{
			Name:      "project_info",
			Arguments: "{}",
		},
	})
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal([]byte(result.Content), &payload); err != nil {
		t.Fatalf("tool result is not JSON: %v", err)
	}
	if payload["platform"] != "Aurora OS" {
		t.Fatalf("platform = %v, want Aurora OS", payload["platform"])
	}
	if payload["build"] == nil {
		t.Fatal("project_info did not include build metadata")
	}
}

func TestToolRegistryExecuteEchoJSON(t *testing.T) {
	registry := NewToolRegistry()
	result, err := registry.Execute(context.Background(), llms.ToolCall{
		ID:   "call_1",
		Type: "function",
		FunctionCall: &llms.FunctionCall{
			Name:      "echo_json",
			Arguments: `{"payload":{"hello":"aurora"}}`,
		},
	})
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}

	var payload struct {
		Normalized bool           `json:"normalized"`
		Payload    map[string]any `json:"payload"`
	}
	if err := json.Unmarshal([]byte(result.Content), &payload); err != nil {
		t.Fatalf("tool result is not JSON: %v", err)
	}
	if !payload.Normalized {
		t.Fatal("normalized = false, want true")
	}
	if payload.Payload["hello"] != "aurora" {
		t.Fatalf("payload.hello = %v, want aurora", payload.Payload["hello"])
	}
}

func TestToolRegistryRejectsUnknownTool(t *testing.T) {
	registry := NewToolRegistry()
	_, err := registry.Execute(context.Background(), llms.ToolCall{
		ID:   "call_1",
		Type: "function",
		FunctionCall: &llms.FunctionCall{
			Name:      "missing_tool",
			Arguments: "{}",
		},
	})
	if err == nil {
		t.Fatal("Execute accepted an unknown tool")
	}
}

func TestToolRegistryRejectsInvalidArguments(t *testing.T) {
	registry := NewToolRegistry()
	_, err := registry.Execute(context.Background(), llms.ToolCall{
		ID:   "call_1",
		Type: "function",
		FunctionCall: &llms.FunctionCall{
			Name:      "server_health",
			Arguments: "{",
		},
	})
	if err == nil {
		t.Fatal("Execute accepted invalid JSON arguments")
	}
}

func TestParseDuckDuckGoHTML(t *testing.T) {
	body := `<html><body>
<div class="result">
<a rel="nofollow" class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Fone">Example <b>One</b></a>
<a class="result__snippet">First &amp; useful result</a>
</div>
</body></html>`
	results := parseDuckDuckGoHTML(body, 5)
	if len(results) != 1 {
		t.Fatalf("len(results) = %d, want 1", len(results))
	}
	if results[0].Title != "Example One" {
		t.Fatalf("title = %q", results[0].Title)
	}
	if results[0].URL != "https://example.com/one" {
		t.Fatalf("url = %q", results[0].URL)
	}
	if results[0].Snippet != "First & useful result" {
		t.Fatalf("snippet = %q", results[0].Snippet)
	}
}

func TestToolRegistryIncludesWebFetch(t *testing.T) {
	registry := NewToolRegistry()
	if _, ok := registry.tools["web_fetch"]; !ok {
		t.Fatal("web_fetch tool is not registered")
	}
}

func TestValidateWebFetchURLRejectsLocalhost(t *testing.T) {
	if _, err := validateWebFetchURL("http://localhost:6543/health"); err == nil {
		t.Fatal("validateWebFetchURL accepted localhost")
	}
}

func TestCleanHTMLDocument(t *testing.T) {
	body := `<html><head><title>Example &amp; Test</title><style>.x{}</style></head>
<body><nav>Menu</nav><h1>Heading</h1><script>alert(1)</script><p>Hello <b>Aurora</b></p></body></html>`
	text, title := cleanHTMLDocument(body)
	if title != "Example & Test" {
		t.Fatalf("title = %q", title)
	}
	if text != "Heading Hello Aurora" {
		t.Fatalf("text = %q", text)
	}
}
