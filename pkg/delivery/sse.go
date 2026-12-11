package delivery

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/identity"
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
// Subscribers must present a session cookie or Bearer token; query parameters
// such as ?user= are never trusted.
type SSEHub struct {
	Auth    *identity.Authenticator
	mu      sync.Mutex
	conns   map[string]map[*sseConn]struct{}
	bufs    map[string]*userBuf
	bufSize int
}

// NewSSEHub returns an empty SSE fan-out hub.
func NewSSEHub() *SSEHub {
	return &SSEHub{
		conns:   make(map[string]map[*sseConn]struct{}),
		bufs:    make(map[string]*userBuf),
		bufSize: sseBuf,
	}
}

// WithAuth sets the authenticator used to identify SSE subscribers.
func (h *SSEHub) WithAuth(a *identity.Authenticator) *SSEHub {
	h.Auth = a
	return h
}

// Name implements Channel.
func (h *SSEHub) Name() Name { return SSE }

// Capabilities implements Channel.
func (h *SSEHub) Capabilities() Capability { return CapText | CapMarkup | CapMedia | CapHTML }

// Available reports whether userID has a live stream.
func (h *SSEHub) Available(_ context.Context, userID string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.conns[userID]) > 0
}

// Connected reports whether userID has a live stream.
func (h *SSEHub) Connected(userID string) bool {
	return h.Available(context.Background(), userID)
}

// Send pushes msg to every live stream of userID.
func (h *SSEHub) Send(_ context.Context, userID string, msg Message) error {
	payload := toBotAPIMessage(userID, msg)
	body, err := json.Marshal(payload)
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

// ServeHTTP streams Bot API Message JSON for the authenticated subscriber.
func (h *SSEHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if h.Auth == nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	sess, err := h.Auth.SessionFromRequest(r)
	if err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	userID := string(sess.UserID)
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

func toBotAPIMessage(userID string, msg Message) botapi.Message {
	chatID := msg.ChatID
	m := botapi.Message{
		Date: time.Now().Unix(),
		Chat: botapi.Chat{ID: chatID, Type: botapi.ChatTypePrivate},
		Text: msg.Text,
		From: &botapi.User{ID: chatID, FirstName: userID, IsBot: true},
	}
	if msg.Photo != nil {
		m.Caption = msg.Photo.Caption
		if m.Text == "" {
			m.Text = msg.Photo.Caption
		}
	}
	if ik, ok := msg.Markup.(*botapi.InlineKeyboardMarkup); ok {
		m.ReplyMarkup = ik
	}
	return m
}
