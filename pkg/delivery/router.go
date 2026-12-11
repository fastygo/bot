package delivery

import (
	"context"
	"errors"
	"fmt"
)

// ErrNoChannel is returned when no channel can reach the user.
var ErrNoChannel = errors.New("delivery: no available channel")

// Presence chooses a fallback order per user.
type Presence interface {
	Connected(name Name, userID string) bool
	Prefer(userID string) []Name
}

// Router delivers through the first available channel in order.
type Router struct {
	Order    []Name
	Channels map[Name]Channel
	Presence Presence
}

// NewRouter returns a Router that tries channels in the given order.
func NewRouter(ch ...Channel) *Router {
	r := &Router{Channels: make(map[Name]Channel, len(ch))}
	for _, c := range ch {
		r.Channels[c.Name()] = c
		r.Order = append(r.Order, c.Name())
	}
	return r
}

// Deliver sends msg to userID through the first available channel, degrading content to the channel capabilities.
func (r *Router) Deliver(ctx context.Context, userID string, msg Message) error {
	order := r.orderFor(userID)
	var last error
	for _, name := range order {
		ch := r.Channels[name]
		if ch == nil {
			continue
		}
		if !ch.Available(ctx, userID) {
			continue
		}
		payload := Degrade(msg, ch.Capabilities())
		if err := ch.Send(ctx, userID, payload); err != nil {
			last = err
			continue
		}
		return nil
	}
	if last != nil {
		return last
	}
	return fmt.Errorf("%w", ErrNoChannel)
}

func (r *Router) orderFor(userID string) []Name {
	if r.Presence != nil {
		if pref := r.Presence.Prefer(userID); len(pref) > 0 {
			return pref
		}
		// Default: SSE if connected, then remaining Order.
		if r.Presence.Connected(SSE, userID) {
			out := []Name{SSE}
			for _, n := range r.Order {
				if n != SSE {
					out = append(out, n)
				}
			}
			return out
		}
	}
	return r.Order
}

// StaticPresence is a test/demo Presence.
type StaticPresence struct {
	SSE map[string]bool
}

// Connected reports whether userID is listed for channel name.
func (s StaticPresence) Connected(name Name, userID string) bool {
	return name == SSE && s.SSE[userID]
}

// Prefer returns no preference, keeping the router order.
func (s StaticPresence) Prefer(string) []Name { return nil }
