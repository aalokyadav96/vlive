package handlers

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

type LiveClient struct {
	conn   *websocket.Conn
	liveID string
	user   string
}

type LiveHub struct {
	mu      sync.Mutex
	clients map[string][]*LiveClient
	viewers map[string]int
	likes   map[string]int
}

var hub = &LiveHub{
	clients: make(map[string][]*LiveClient),
	viewers: make(map[string]int),
	likes:   make(map[string]int),
}

// --- WebSocket Handler ---
func LiveWebSocket(w http.ResponseWriter, r *http.Request) {
	liveID := r.URL.Query().Get("liveid")
	user := r.URL.Query().Get("user")
	if liveID == "" {
		http.Error(w, "missing liveid", http.StatusBadRequest)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Println("upgrade:", err)
		return
	}

	client := &LiveClient{conn: conn, liveID: liveID, user: user}
	hub.addClient(client)
	defer hub.removeClient(client)

	hub.sendStats(liveID)

	for {
		_, msg, err := conn.ReadMessage()
		if err != nil {
			break
		}

		var data map[string]interface{}
		if err := json.Unmarshal(msg, &data); err != nil {
			continue
		}

		switch data["type"] {
		case "chat":
			hub.broadcast(liveID, map[string]interface{}{
				"type":    "chat",
				"user":    data["user"],
				"message": data["message"],
			})
		case "like":
			hub.incrementLike(liveID)
		}
	}
}

// --- Hub Methods ---

func (h *LiveHub) addClient(c *LiveClient) {
	h.mu.Lock()
	h.clients[c.liveID] = append(h.clients[c.liveID], c)
	h.viewers[c.liveID]++
	h.mu.Unlock()

	log.Printf("[%s] user connected: %s", c.liveID, c.user)
	go h.startPinger(c)
	h.sendStats(c.liveID)
}

func (h *LiveHub) removeClient(c *LiveClient) {
	h.mu.Lock()
	clients := h.clients[c.liveID]
	for i, client := range clients {
		if client == c {
			clients = append(clients[:i], clients[i+1:]...)
			break
		}
	}
	h.clients[c.liveID] = clients
	h.viewers[c.liveID]--
	if h.viewers[c.liveID] < 0 {
		h.viewers[c.liveID] = 0
	}
	h.mu.Unlock()

	_ = c.conn.Close()
	h.sendStats(c.liveID)
	log.Printf("[%s] user disconnected: %s", c.liveID, c.user)
}

func (h *LiveHub) broadcast(liveID string, message interface{}) {
	h.mu.Lock()
	clients := append([]*LiveClient(nil), h.clients[liveID]...)
	h.mu.Unlock()

	data, _ := json.Marshal(message)
	for _, c := range clients {
		if err := c.conn.WriteMessage(websocket.TextMessage, data); err != nil {
			log.Printf("broadcast error [%s]: %v", liveID, err)
			h.removeClient(c)
		}
	}
}

func (h *LiveHub) sendStats(liveID string) {
	h.mu.Lock()
	clients := append([]*LiveClient(nil), h.clients[liveID]...)
	views := h.viewers[liveID]
	likes := h.likes[liveID]
	h.mu.Unlock()

	msg := map[string]interface{}{
		"type":  "stats",
		"views": views,
		"likes": likes,
	}
	data, _ := json.Marshal(msg)

	for _, c := range clients {
		if err := c.conn.WriteMessage(websocket.TextMessage, data); err != nil {
			h.removeClient(c)
		}
	}
}

func (h *LiveHub) incrementLike(liveID string) {
	h.mu.Lock()
	h.likes[liveID]++
	likes := h.likes[liveID]
	h.mu.Unlock()

	log.Printf("[%s] total likes: %d", liveID, likes)
	h.sendStats(liveID)
}

// --- Keepalive ---
func (h *LiveHub) startPinger(c *LiveClient) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for range ticker.C {
		if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
			h.removeClient(c)
			return
		}
	}
}
