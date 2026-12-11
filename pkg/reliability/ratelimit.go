package reliability

import (
	"context"
	"sync"
	"time"
)

// Policy decides how long a sender must wait before sending to key.
// Telegram and local transports plug in different policies.
type Policy interface {
	Wait(ctx context.Context, key string) error
}

// Limiter is a generic rate limiter with a pluggable policy.
type Limiter struct {
	Policy Policy
}

func (l *Limiter) Wait(ctx context.Context, key string) error {
	if l == nil || l.Policy == nil {
		return nil
	}
	return l.Policy.Wait(ctx, key)
}

// TokenBucket is a per-key token bucket policy.
type TokenBucket struct {
	Rate  float64 // tokens per second
	Burst float64 // max tokens
	mu    sync.Mutex
	keys  map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func NewTokenBucket(rate, burst float64) *TokenBucket {
	if rate <= 0 {
		rate = 1
	}
	if burst <= 0 {
		burst = 1
	}
	return &TokenBucket{Rate: rate, Burst: burst, keys: make(map[string]*bucket)}
}

func (p *TokenBucket) Wait(ctx context.Context, key string) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		wait := p.take(key)
		if wait <= 0 {
			return nil
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (p *TokenBucket) take(key string) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	b := p.keys[key]
	if b == nil {
		b = &bucket{tokens: p.Burst, last: now}
		p.keys[key] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	b.tokens += elapsed * p.Rate
	if b.tokens > p.Burst {
		b.tokens = p.Burst
	}
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		return 0
	}
	need := 1 - b.tokens
	return time.Duration(need / p.Rate * float64(time.Second))
}

// MultiPolicy waits on every inner policy in order (e.g. global then per-chat).
type MultiPolicy struct {
	Inner []Policy
}

func (p MultiPolicy) Wait(ctx context.Context, key string) error {
	for _, inner := range p.Inner {
		if inner == nil {
			continue
		}
		if err := inner.Wait(ctx, key); err != nil {
			return err
		}
	}
	return nil
}

// GlobalThenKey applies Global with a fixed key and then PerKey with the
// caller key. Used by Telegram: 30/s global + 1/s per chat.
type GlobalThenKey struct {
	Global Policy
	PerKey Policy
}

func (p GlobalThenKey) Wait(ctx context.Context, key string) error {
	if p.Global != nil {
		if err := p.Global.Wait(ctx, "_"); err != nil {
			return err
		}
	}
	if p.PerKey != nil {
		return p.PerKey.Wait(ctx, key)
	}
	return nil
}
