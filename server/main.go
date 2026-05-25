package main

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

const (
	deepSeekBaseURL = "https://api.deepseek.com/v1"
	deepSeekModel   = "deepseek-v4-flash"
	localLLMPort    = "6544"
)

var (
	deepSeekAPIKey string
	buildVersion   = "dev"
	buildCommit    = "unknown"
	buildTime      = "unknown"
	startedAt      = time.Now()
	localManager   = NewLocalLLMManager()
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

type ClientSession struct {
	Conn    *websocket.Conn
	History []ChatMessage
	Mutex   sync.Mutex
}

type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type ChatRequest struct {
	Type    string `json:"type"`
	Backend string `json:"backend"`
	Model   string `json:"model"`
	Content string `json:"content"`
	Message string `json:"message"`
}

type ChatResponse struct {
	Type       string         `json:"type"`
	Stage      string         `json:"stage,omitempty"`
	Backend    string         `json:"backend,omitempty"`
	Model      string         `json:"model,omitempty"`
	Route      string         `json:"route,omitempty"`
	Tool       string         `json:"tool,omitempty"`
	ToolPolicy string         `json:"tool_policy,omitempty"`
	Content    string         `json:"content,omitempty"`
	Metadata   map[string]any `json:"metadata,omitempty"`
	Done       bool           `json:"done"`
}

var (
	clients      = make(map[*websocket.Conn]*ClientSession)
	clientsMutex sync.Mutex
)

func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", handleHealth)
	mux.HandleFunc("/echo", handleEcho)
	mux.HandleFunc("/ws", handleWebSocket)

	addr := "127.0.0.1:6543"
	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		localManager.Stop()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Println("HTTP shutdown error:", err)
		}
	}()

	log.Printf("Starting server on %s", addr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"status":          "ok",
		"uptime":          time.Since(startedAt).String(),
		"active_sessions": activeSessionCount(),
		"cloud_model":     deepSeekModel,
		"local_model":     localManager.CurrentModel(),
		"build":           buildMetadata(),
	})
}

func handleEcho(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		body = map[string]any{"error": err.Error()}
	}
	writeJSON(w, body)
}

func handleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Println("WebSocket upgrade failed:", err)
		return
	}
	defer conn.Close()

	session := &ClientSession{Conn: conn}

	clientsMutex.Lock()
	clients[conn] = session
	clientsMutex.Unlock()

	defer func() {
		clientsMutex.Lock()
		delete(clients, conn)
		clientsMutex.Unlock()
	}()

	for {
		messageType, message, err := conn.ReadMessage()
		if err != nil {
			log.Println("WebSocket read error:", err)
			break
		}
		if messageType != websocket.TextMessage {
			continue
		}

		var req ChatRequest
		if err := json.Unmarshal(message, &req); err != nil {
			sendError(conn, "Invalid message format")
			continue
		}

		switch req.Type {
		case "chat":
			handleChatMessage(session, req)
		case "clear":
			handleClearHistory(session)
		case "echo":
			handleWebSocketEcho(conn, req)
		default:
			// Keep the original demo behavior for legacy messages from MainPage.
			if req.Type == "" && req.Message != "" {
				handleWebSocketEcho(conn, req)
				continue
			}
			sendError(conn, "Unknown message type: "+req.Type)
		}
	}
}

func handleChatMessage(session *ClientSession, req ChatRequest) {
	content := req.Content
	content = strings.TrimSpace(content)
	if content == "" {
		sendError(session.Conn, "Message is empty")
		return
	}

	backend := normalizeBackend(req.Backend)
	modelID := normalizeRequestedModel(req.Model)
	model, resolvedModel, err := modelForRequest(context.Background(), backend, modelID)
	if err != nil {
		log.Println("LLM init error:", err)
		sendError(session.Conn, "Failed to initialize LLM: "+err.Error())
		return
	}

	session.Mutex.Lock()
	priorHistory := append([]ChatMessage(nil), session.History...)
	session.Mutex.Unlock()

	workflow := NewWorkflow(model, backend, resolvedModel)
	reply, err := workflow.HandleMessage(context.Background(), session, priorHistory, content)
	if err != nil {
		log.Println("Chat workflow error:", err)
		sendError(session.Conn, "Failed to get response: "+err.Error())
		return
	}

	session.Mutex.Lock()
	session.History = append(session.History,
		ChatMessage{Role: "user", Content: content},
		ChatMessage{Role: "assistant", Content: reply},
	)
	session.Mutex.Unlock()
}

func handleClearHistory(session *ClientSession) {
	session.Mutex.Lock()
	session.History = nil
	session.Mutex.Unlock()

	sendMessage(session.Conn, ChatResponse{
		Type:  "clear",
		Stage: "clear",
		Done:  true,
	})
}

func handleWebSocketEcho(conn *websocket.Conn, req ChatRequest) {
	content := req.Content
	if content == "" {
		content = req.Message
	}
	sendMessage(conn, ChatResponse{
		Type:    "echo",
		Stage:   "echo",
		Content: content,
		Metadata: map[string]any{
			"server_time": time.Now().Format(time.RFC3339),
		},
		Done: true,
	})
}

func sendMessage(conn *websocket.Conn, msg ChatResponse) {
	data, err := json.Marshal(msg)
	if err != nil {
		log.Println("Marshal error:", err)
		return
	}
	if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
		log.Println("Write error:", err)
	}
}

func sendError(conn *websocket.Conn, errMsg string) {
	sendMessage(conn, ChatResponse{
		Type:    "error",
		Stage:   "error",
		Content: errMsg,
		Done:    true,
	})
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		log.Println("JSON encode error:", err)
	}
}

func activeSessionCount() int {
	clientsMutex.Lock()
	defer clientsMutex.Unlock()
	return len(clients)
}

func buildMetadata() map[string]string {
	return map[string]string{
		"version": buildVersion,
		"commit":  buildCommit,
		"time":    buildTime,
	}
}
