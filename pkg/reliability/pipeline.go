// Package reliability holds transport-neutral update_id dedup, a priority
// send queue, recipient-inactive tracking, and a pluggable rate limiter.
// Telegram-specific 403 / my_chat_member mapping and Telegram rate numbers
// live in pkg/telegram.
package reliability

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/core"
)

// Pipeline is the shared send/receive reliability layer.
type Pipeline struct {
	Dedup    *Deduper
	Inactive *InactiveStore
	Limiter  *Limiter
	Queue    *SendQueue
}

// NewPipeline returns a Pipeline with in-memory dedup, inactive store, send queue and a limiter using policy (nil means no limit).
func NewPipeline(policy Policy) *Pipeline {
	return &Pipeline{
		Dedup:    NewDeduper(4096),
		Inactive: NewInactiveStore(),
		Limiter:  &Limiter{Policy: policy},
		Queue:    NewSendQueue(),
	}
}

// Accept reports whether this update should be handled (not a duplicate).
func (p *Pipeline) Accept(u botapi.Update) bool {
	if p == nil || p.Dedup == nil {
		return true
	}
	return p.Dedup.First(u.UpdateID)
}

// Send applies inactive + rate-limit then calls sender.Do.
func (p *Pipeline) Send(ctx context.Context, sender core.Sender, m botapi.Method) (json.RawMessage, error) {
	if sender == nil {
		return nil, fmt.Errorf("reliability: nil sender")
	}
	if m == nil {
		return nil, fmt.Errorf("reliability: nil method")
	}
	chatID := botapi.MethodChatID(m)
	if p != nil && p.Inactive != nil && chatID != 0 && p.Inactive.IsInactive(chatID) {
		return nil, ErrRecipientInactive
	}
	if p != nil && p.Limiter != nil {
		key := "_"
		if chatID != 0 {
			key = fmt.Sprintf("chat:%d", chatID)
		}
		if err := p.Limiter.Wait(ctx, key); err != nil {
			return nil, err
		}
	}
	return sender.Do(ctx, m)
}

// Enqueue pushes a method onto the priority queue.
func (p *Pipeline) Enqueue(m botapi.Method) {
	p.EnqueuePriority(m, PriorityOf(m))
}

// EnqueuePriority pushes a method at an explicit priority.
func (p *Pipeline) EnqueuePriority(m botapi.Method, pri Priority) {
	if p == nil || p.Queue == nil {
		return
	}
	p.Queue.PushPriority(m, pri)
}

// Drain closes the queue and sends remaining methods until empty or ctx is done.
func (p *Pipeline) Drain(ctx context.Context, sender core.Sender) error {
	if p == nil || p.Queue == nil {
		return nil
	}
	p.Queue.Close()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		m, ok := p.Queue.Pop(ctx)
		if !ok {
			return ctx.Err()
		}
		if _, err := p.Send(ctx, sender, m); err != nil && err != ErrRecipientInactive {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			_ = err
		}
	}
}

// RunQueue pops the send queue and delivers through Send until ctx is done.
func (p *Pipeline) RunQueue(ctx context.Context, sender core.Sender) error {
	if p == nil || p.Queue == nil {
		return nil
	}
	for {
		m, ok := p.Queue.Pop(ctx)
		if !ok {
			return ctx.Err()
		}
		if _, err := p.Send(ctx, sender, m); err != nil && err != ErrRecipientInactive {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			// Keep draining; callers that need strict fail-fast use Send directly.
			_ = err
		}
	}
}
