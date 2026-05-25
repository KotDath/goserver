# GoServer

Aurora OS Qt/QML application with a bundled Go HTTP/WebSocket server.

The demo shows how an Aurora app can launch a local Go server and use it as an
LLM orchestration backend. The Go server uses LangChainGo with either DeepSeek
or a bundled local `llama-server`.

## Features

- Qt/QML UI starts the bundled Go server as a subprocess.
- QML communicates with the server through `127.0.0.1:6543`.
- HTTP endpoints:
  - `GET /health`
  - `POST /echo`
- WebSocket endpoint:
  - `ws://127.0.0.1:6543/ws`
- AI chat workflow:
  - router chain chooses a route;
  - route-specific prompt handles Aurora, Go server, summary, or general chat;
  - tool route can call local Go tools or DuckDuckGo web search;
  - UI shows backend/model/route/tool trace and streaming answer.
- Local models bundled with the app:
  - `LFM2.5-350M-Q8_0.gguf`
  - `LFM2.5-1.2B-Instruct-Q6_K.gguf`

## Router Routes

- `aurora_help`: Aurora OS, Qt/QML, Sailfish Silica, local subprocess integration.
- `go_server`: Go backend, HTTP/WebSocket protocol, build-time API key, LangChainGo.
- `summarize`: concise summaries.
- `tool`: local runtime/project facts or web search.
- `general`: ordinary chat.

## Local Tools

- `server_health`: uptime, active sessions, model, API key state, build metadata.
- `project_info`: built-in project architecture and build metadata from the binary.
- `echo_json`: structured JSON echo/normalization.
- `web_search`: DuckDuckGo HTML search, up to five results.

`project_info` does not read source files on the device. The information is
compiled into the Go binary, with build metadata injected through `ldflags`.

## Build

Pass the DeepSeek API key at build time:

```bash
sfdk build -- -DDEEPSEEK_API_KEY=sk-...
```

The key is embedded into the bundled Go server binary through:

```bash
go build -ldflags="-X main.deepSeekAPIKey=..."
```

If the key is empty, the server still starts and health/echo/local chat work,
but cloud chat requests return a controlled configuration error.

Local chat does not need a DeepSeek key. It starts `llama-server` on demand from
the bundled Conan `llama-cpp/b9310@aurora` package and talks to it through the
OpenAI-compatible endpoint at `http://127.0.0.1:6544/v1`.

The WebSocket chat payload supports:

```json
{
  "type": "chat",
  "backend": "cloud",
  "model": "lfm2.5-1.2b-q6",
  "content": "Привет"
}
```

Use `backend: "local"` with model ids:

- `lfm2.5-350m-q8`
- `lfm2.5-1.2b-q6`

## Development Checks

```bash
cd server
go test ./...
```
