package reliability

import (
	"context"
	"sync"
	"time"

	"github.com/fastygo/bot/pkg/clock"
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

// Wait blocks until the policy allows a send to key. A nil Limiter never waits.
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
	Clock clock.Clock
	mu    sync.Mutex
	keys  map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

// NewTokenBucket returns a per-key token bucket with rate tokens/s and burst capacity.
func NewTokenBucket(rate, burst float64) *TokenBucket {
	if rate <= 0 {
		rate = 1
	}
	if burst <= 0 {
		burst = 1
	}
	return &TokenBucket{Rate: rate, Burst: burst, keys: make(map[string]*bucket)}
}

// WithClock sets the clock and returns p.
func (p *TokenBucket) WithClock(clk clock.Clock) *TokenBucket {
	if p != nil {
		p.Clock = clk
	}
	return p
}

func (p *TokenBucket) now() time.Time {
	if p != nil && p.Clock != nil {
		return p.Clock.Now()
	}
	return time.Now()
}

func (p *TokenBucket) sleep(ctx context.Context, d time.Duration) error {
	if p != nil && p.Clock != nil {
		return p.Clock.Sleep(ctx, d)
	}
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Wait implements Policy.
func (p *TokenBucket) Wait(ctx context.Context, key string) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		wait := p.take(key)
		if wait <= 0 {
			return nil
		}
		if err := p.sleep(ctx, wait); err != nil {
			return err
		}
	}
}

func (p *TokenBucket) take(key string) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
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

// SlidingWindow allows N events per key in any Window (Telegram group 20/min).
type SlidingWindow struct {
	N      int
	Window time.Duration
	Clock  clock.Clock
	mu     sync.Mutex
	keys   map[string][]time.Time
}

// NewSlidingWindow allows n sends per key within window.
func NewSlidingWindow(n int, window time.Duration) *SlidingWindow {
	if n <= 0 {
		n = 1
	}
	if window <= 0 {
		window = time.Minute
	}
	return &SlidingWindow{N: n, Window: window, keys: make(map[string][]time.Time)}
}

// WithClock sets the clock and returns w.
func (w *SlidingWindow) WithClock(clk clock.Clock) *SlidingWindow {
	if w != nil {
		w.Clock = clk
	}
	return w
}

func (w *SlidingWindow) now() time.Time {
	if w != nil && w.Clock != nil {
		return w.Clock.Now()
	}
	return time.Now()
}

func (w *SlidingWindow) sleep(ctx context.Context, d time.Duration) error {
	if w != nil && w.Clock != nil {
		return w.Clock.Sleep(ctx, d)
	}
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// Wait implements Policy.
func (w *SlidingWindow) Wait(ctx context.Context, key string) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		wait := w.reserve(key)
		if wait <= 0 {
			return nil
		}
		if err := w.sleep(ctx, wait); err != nil {
			return err
		}
	}
}

func (w *SlidingWindow) reserve(key string) time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	cut := now.Add(-w.Window)
	times := w.keys[key]
	n := 0
	for _, t := range times {
		if t.After(cut) {
			times[n] = t
			n++
		}
	}
	times = times[:n]
	if len(times) < w.N {
		w.keys[key] = append(times, now)
		return 0
	}
	w.keys[key] = times
	return times[0].Add(w.Window).Sub(now)
}

// MultiPolicy waits on every inner policy in order (e.g. global then per-chat).
type MultiPolicy struct {
	Inner []Policy
}

// Wait implements Policy.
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

// Wait implements Policy.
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
