package stream

import (
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// Event is a single Server-Sent Event broadcast to connected Web and Flutter clients.
type Event struct {
	Type    string `json:"type"`
	Payload any    `json:"payload"`
}

// Hub fans out real-time status, event, and job updates over /api/v1/stream (SSE).
type Hub struct {
	mu      sync.RWMutex
	clients map[chan []byte]string // channel -> authenticated userID
	pingDur time.Duration
}

// NewHub constructs an SSE broadcast hub.
func NewHub() *Hub {
	return &Hub{
		clients: make(map[chan []byte]string),
		pingDur: 15 * time.Second,
	}
}

func formatSSEFrame(eventType string, payload any) ([]byte, bool) {
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, false
	}
	return []byte(fmt.Sprintf("event: %s\ndata: %s\n\n", eventType, data)), true
}

// Publish encodes and non-blockingly sends an SSE frame to all connected subscribers.
func (h *Hub) Publish(eventType string, payload any) {
	h.mu.RLock()
	if len(h.clients) == 0 {
		h.mu.RUnlock()
		return
	}
	h.mu.RUnlock()

	frame, ok := formatSSEFrame(eventType, payload)
	if !ok {
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.clients {
		select {
		case ch <- frame:
		default:
			// Slow consumer dropped for this frame; never block publisher.
		}
	}
}

// PublishToUser sends an SSE frame strictly to subscribers authenticated as userID.
func (h *Hub) PublishToUser(userID, eventType string, payload any) {
	if userID == "" {
		return
	}
	h.mu.RLock()
	if len(h.clients) == 0 {
		h.mu.RUnlock()
		return
	}
	h.mu.RUnlock()

	frame, ok := formatSSEFrame(eventType, payload)
	if !ok {
		return
	}

	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch, uid := range h.clients {
		if uid != userID {
			continue
		}
		select {
		case ch <- frame:
		default:
		}
	}
}

// ServeHTTP streams text/event-stream frames until the client disconnects.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.ServeHTTPForUser(w, r, "")
}

// ServeHTTPForUser streams text/event-stream frames scoped to userID until disconnect.
func (h *Hub) ServeHTTPForUser(w http.ResponseWriter, r *http.Request, userID string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	rc := http.NewResponseController(w)
	// Clear server-level write deadline; we set a per-write deadline before each flush.
	_ = rc.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	ch := make(chan []byte, 64)
	h.mu.Lock()
	h.clients[ch] = userID
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.clients, ch)
		h.mu.Unlock()
		close(ch)
	}()

	_ = rc.SetWriteDeadline(time.Now().Add(15 * time.Second))
	if _, err := fmt.Fprintf(w, "event: ready\ndata: {\"time\":%q}\n\n", time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		return
	}
	flusher.Flush()

	ticker := time.NewTicker(h.pingDur)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			_ = rc.SetWriteDeadline(time.Now().Add(15 * time.Second))
			if _, err := w.Write(msg); err != nil {
				return
			}
			flusher.Flush()
		case <-ticker.C:
			_ = rc.SetWriteDeadline(time.Now().Add(15 * time.Second))
			if _, err := w.Write([]byte(": ping\n\n")); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// ClientCount returns the number of active SSE subscribers.
func (h *Hub) ClientCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}
