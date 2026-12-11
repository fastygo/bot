package messenger

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

// Event is a realtime event for a person's clients (SSE). Data is JSON.
type Event struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

// Hub is the in-memory realtime layer: client event fan-out, bot wake-ups for long polling, and the short-lived
// waits for callback and inline query answers. Nothing here needs to survive a restart.
type Hub struct {
	mu      sync.Mutex
	subs    map[int64]map[chan Event]struct{}
	wakers  map[int64]chan struct{}
	answers map[string]chan json.RawMessage
	inline  map[string]inlineEntry
}

type inlineEntry struct {
	BotID   int64
	UserID  int64
	Results json.RawMessage
	Expires time.Time
}

// NewHub returns an empty hub.
func NewHub() *Hub {
	return &Hub{
		subs:    map[int64]map[chan Event]struct{}{},
		wakers:  map[int64]chan struct{}{},
		answers: map[string]chan json.RawMessage{},
		inline:  map[string]inlineEntry{},
	}
}

// Subscribe returns a channel of the user's events and a cancel function.
func (h *Hub) Subscribe(userID int64) (<-chan Event, func()) {
	ch := make(chan Event, 64)
	h.mu.Lock()
	if h.subs[userID] == nil {
		h.subs[userID] = map[chan Event]struct{}{}
	}
	h.subs[userID][ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		delete(h.subs[userID], ch)
		h.mu.Unlock()
	}
}

// Publish sends ev to every subscription of every user (slow clients drop events; they re-sync on reconnect).
func (h *Hub) Publish(userIDs []int64, ev Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, id := range userIDs {
		for ch := range h.subs[id] {
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

// Wake tells a long-polling bot that it has updates.
func (h *Hub) Wake(botID int64) {
	h.mu.Lock()
	ch := h.wakers[botID]
	if ch != nil {
		close(ch)
		delete(h.wakers, botID)
	}
	h.mu.Unlock()
}

// WakeChan returns a channel closed on the bot's next Wake.
func (h *Hub) WakeChan(botID int64) <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	ch := h.wakers[botID]
	if ch == nil {
		ch = make(chan struct{})
		h.wakers[botID] = ch
	}
	return ch
}

// Expect registers a wait for an answer to id (callback query or inline query). Register before the update is sent.
// The returned channel is what Await reads, so an answer that comes before Await (a system bot answers synchronously,
// a fast bot within microseconds) is not lost.
func (h *Hub) Expect(id string) <-chan json.RawMessage {
	ch := make(chan json.RawMessage, 1)
	h.mu.Lock()
	h.answers[id] = ch
	h.mu.Unlock()
	return ch
}

// Answer delivers an answer; false when nobody waits for id (unknown or expired query).
func (h *Hub) Answer(id string, v json.RawMessage) bool {
	h.mu.Lock()
	ch, ok := h.answers[id]
	if ok {
		delete(h.answers, id)
	}
	h.mu.Unlock()
	if ok {
		ch <- v
	}
	return ok
}

// Await waits on ch (from Expect(id)) until timeout or ctx ends.
func (h *Hub) Await(ctx context.Context, id string, ch <-chan json.RawMessage, timeout time.Duration) (json.RawMessage, bool) {
	t := time.NewTimer(timeout)
	defer t.Stop()
	select {
	case v := <-ch:
		return v, true
	case <-t.C:
	case <-ctx.Done():
	}
	h.mu.Lock()
	delete(h.answers, id)
	h.mu.Unlock()
	// The answer may have raced the timeout.
	select {
	case v := <-ch:
		return v, true
	default:
		return nil, false
	}
}

// KeepInline remembers inline results so the user can pick one.
func (h *Hub) KeepInline(id string, e inlineEntry) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := time.Now()
	for k, v := range h.inline {
		if now.After(v.Expires) {
			delete(h.inline, k)
		}
	}
	h.inline[id] = e
}

func (h *Hub) inlineResults(id string) (inlineEntry, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	e, ok := h.inline[id]
	if !ok || time.Now().After(e.Expires) {
		return inlineEntry{}, false
	}
	return e, true
}
