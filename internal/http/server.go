package http

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sync"

	"github.com/gorilla/websocket"
)

// Server handles HTTP and WebSocket connections
type Server struct {
	httpServer *http.Server
	upgrader   websocket.Upgrader

	connectedClients map[*websocket.Conn]*clientState
	mu               sync.RWMutex

	onMessage func(conn *websocket.Conn, msgType string, data []byte)
}

type clientState struct {
	writeMu sync.Mutex
}

// NewServer creates a new HTTP/WebSocket server
func NewServer(addr string) *Server {
	upgrader := websocket.Upgrader{
		CheckOrigin: func(r *http.Request) bool {
			return true // Allow all origins for development
		},
	}

	s := &Server{
		upgrader:         upgrader,
		connectedClients: make(map[*websocket.Conn]*clientState),
	}

	mux := http.NewServeMux()

	// WebSocket endpoint
	mux.HandleFunc("/signal", s.handleWebSocket)

	// Static file serving
	mux.HandleFunc("/", s.handleStatic)

	s.httpServer = &http.Server{
		Addr:    addr,
		Handler: mux,
	}

	return s
}

// OnMessage sets a callback for WebSocket messages
func (s *Server) OnMessage(f func(conn *websocket.Conn, msgType string, data []byte)) {
	s.onMessage = func(conn *websocket.Conn, msgType string, data []byte) {
		f(conn, msgType, data)
	}
}

// handleWebSocket handles WebSocket connections for signaling
func (s *Server) handleWebSocket(w http.ResponseWriter, r *http.Request) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("WebSocket upgrade error: %v", err)
		return
	}
	defer conn.Close()

	s.mu.Lock()
	s.connectedClients[conn] = &clientState{}
	s.mu.Unlock()

	defer func() {
		s.mu.Lock()
		delete(s.connectedClients, conn)
		s.mu.Unlock()
	}()

	log.Printf("WebSocket client connected from %s", r.RemoteAddr)

	// Read messages
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("WebSocket error: %v", err)
			}
			break
		}

		// Parse message type from JSON
		var msg map[string]interface{}
		if err := json.Unmarshal(data, &msg); err == nil {
			if msgType, ok := msg["type"].(string); ok && s.onMessage != nil {
				if msgType != "input" {
					log.Printf("Received message type: %s", msgType)
				}
				s.onMessage(conn, msgType, data)
			}
		} else {
			log.Printf("Failed to parse message: %v, data: %s", err, string(data))
		}
	}

	log.Printf("WebSocket client disconnected")
}

// handleStatic serves static files
func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	if path == "/" || path == "" {
		path = "/index.html"
	}

	w.Header().Set("Cache-Control", "no-store")

	// Use absolute path to web directory
	filePath := "/root/code/webrtc-x11/web" + path
	http.ServeFile(w, r, filePath)
}

// Broadcast sends a message to all connected clients
func (s *Server) Broadcast(data []byte) error {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for conn, client := range s.connectedClients {
		if err := writeText(client, conn, data); err != nil {
			log.Printf("Error writing to client: %v", err)
			conn.Close()
		}
	}

	return nil
}

// Send sends a message to a specific client
func (s *Server) Send(conn *websocket.Conn, data []byte) error {
	s.mu.RLock()
	client, ok := s.connectedClients[conn]
	s.mu.RUnlock()
	if !ok {
		return websocket.ErrCloseSent
	}

	return writeText(client, conn, data)
}

func writeText(client *clientState, conn *websocket.Conn, data []byte) error {
	client.writeMu.Lock()
	defer client.writeMu.Unlock()
	return conn.WriteMessage(websocket.TextMessage, data)
}

// Start starts the HTTP server
func (s *Server) Start() error {
	log.Printf("HTTP server starting on %s", s.httpServer.Addr)
	return s.httpServer.ListenAndServe()
}

// Shutdown gracefully shuts down the server
func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

// StartAsync starts the server in a goroutine
func (s *Server) StartAsync() {
	go func() {
		if err := s.Start(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("HTTP server error: %v", err)
		}
	}()
}
