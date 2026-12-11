package delivery

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"
)

const sseBuf = 32

type sseEvent struct {
	ID   int64
	Name string
	Data []byte
}

type sseConn struct {
	user string
	ch   chan sseEvent
}

type userBuf struct {
	next   int64
	events []sseEvent
}

// SSEHub is a per-user Server-Sent Events fanout with a small resume buffer.
type SSEHub struct {
	mu      sync.Mutex
	conns   map[string]map[*sseConn]struct{}
	bufs    map[string]*userBuf
	bufSize int
}

func NewSSEHub() *SSEHub {
	return &SSEHub{
		conns:   make(map[string]map[*sseConn]struct{}),
		bufs:    make(map[string]*userBuf),
		bufSize: sseBuf,
	}
}

func (h *SSEHub) Name() Name { return SSE }

func (h *SSEHub) Capabilities() Capability { return CapText | CapMarkup | CapMedia | CapHTML }

func (h *SSEHub) Available(_ context.Context, userID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.conns[userID]) > 0
}

func (h *SSEHub) Connected(userID string) bool {
	return h.Available(context.Background(), userID)
}

func (h *SSEHub) Send(_ context.Context, userID string, msg Message) error {
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	h.mu.Lock()
	buf := h.bufs[userID]
	if buf == nil {
		buf = &userBuf{}
		h.bufs[userID] = buf
	}
	buf.next++
	ev := sseEvent{ID: buf.next, Name: "message", Data: body}
	buf.events = append(buf.events, ev)
	if len(buf.events) > h.bufSize {
		buf.events = buf.events[len(buf.events)-h.bufSize:]
	}
	conns := h.conns[userID]
	h.mu.Unlock()
	for c := range conns {
		select {
		case c.ch <- ev:
		default:
			// slow consumer: event remains in the resume buffer
		}
	}
	return nil
}

func (h *SSEHub) subscribe(userID string) *sseConn {
	c := &sseConn{user: userID, ch: make(chan sseEvent, 8)}
	h.mu.Lock()
	if h.conns[userID] == nil {
		h.conns[userID] = make(map[*sseConn]struct{})
	}
	h.conns[userID][c] = struct{}{}
	h.mu.Unlock()
	return c
}

func (h *SSEHub) unsubscribe(c *sseConn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if m := h.conns[c.user]; m != nil {
		delete(m, c)
		if len(m) == 0 {
			delete(h.conns, c.user)
		}
	}
}

func (h *SSEHub) replay(userID string, lastID int64) []sseEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	buf := h.bufs[userID]
	if buf == nil {
		return nil
	}
	var out []sseEvent
	for _, ev := range buf.events {
		if ev.ID > lastID {
			out = append(out, ev)
		}
	}
	return out
}

// ServeHTTP streams events for ?user= or X-User-ID. Heartbeats are comments.
func (h *SSEHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	userID := r.URL.Query().Get("user")
	if userID == "" {
		userID = r.Header.Get("X-User-ID")
	}
	if userID == "" {
		http.Error(w, "user required", http.StatusBadRequest)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "stream unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	lastID := int64(0)
	if s := r.Header.Get("Last-Event-ID"); s != "" {
		lastID, _ = strconv.ParseInt(s, 10, 64)
	}
	for _, ev := range h.replay(userID, lastID) {
		writeSSE(w, ev)
	}
	flusher.Flush()

	c := h.subscribe(userID)
	defer h.unsubscribe(c)

	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	ctx := r.Context()
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-c.ch:
			writeSSE(w, ev)
			flusher.Flush()
		case <-tick.C:
			_, _ = fmt.Fprintf(w, ": heartbeat\n\n")
			flusher.Flush()
		}
	}
}

func writeSSE(w http.ResponseWriter, ev sseEvent) {
	_, _ = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", ev.ID, ev.Name, ev.Data)
}
