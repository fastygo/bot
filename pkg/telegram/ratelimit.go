package telegram

import (
	"context"
	"sync"
	"time"

	"github.com/fastygo/bot/pkg/clock"
	"github.com/fastygo/bot/pkg/metrics"
)

// Telegram Bot FAQ approximate limits:
// https://core.telegram.org/bots/faq
const (
	PerChatInterval  = time.Second // ~1 msg/s per chat
	GroupWindow      = time.Minute // 20 msg/min per group/supergroup
	GroupWindowN     = 20
	GlobalRatePerSec = 30 // ~30 msg/s globally
	globalBurst      = 30
)

// ChatKind selects the per-destination limit.
type ChatKind int

const (
	ChatPrivate ChatKind = iota
	ChatGroup            // group or supergroup
	ChatChannel
)

// Limiter enforces Telegram send pacing. Zero value is not usable; use NewLimiter.
type Limiter struct {
	clk     clock.Clock
	metrics *metrics.Registry

	mu     sync.Mutex
	last   map[int64]time.Time // per-chat last send
	group  map[int64][]time.Time
	tokens float64
	refill time.Time
}

func NewLimiter(clk clock.Clock, m *metrics.Registry) *Limiter {
	if clk == nil {
		clk = clock.Real()
	}
	now := clk.Now()
	return &Limiter{
		clk:     clk,
		metrics: m,
		last:    make(map[int64]time.Time),
		group:   make(map[int64][]time.Time),
		tokens:  globalBurst,
		refill:  now,
	}
}

// Wait blocks until sending to chatID is within Telegram limits.
func (l *Limiter) Wait(ctx context.Context, chatID int64, kind ChatKind) error {
	if l == nil {
		return ctx.Err()
	}
	for {
		wait := l.reserve(chatID, kind)
		if wait <= 0 {
			return nil
		}
		if l.metrics != nil {
			l.metrics.Inc("bot_rate_limit_waits_total")
		}
		if err := l.clk.Sleep(ctx, wait); err != nil {
			return err
		}
	}
}

func (l *Limiter) reserve(chatID int64, kind ChatKind) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clk.Now()
	var wait time.Duration

	// Global token bucket ~30/s.
	elapsed := now.Sub(l.refill).Seconds()
	if elapsed > 0 {
		l.tokens += elapsed * GlobalRatePerSec
		if l.tokens > globalBurst {
			l.tokens = globalBurst
		}
		l.refill = now
	}
	if l.tokens < 1 {
		need := time.Duration((1 - l.tokens) / GlobalRatePerSec * float64(time.Second))
		if need > wait {
			wait = need
		}
	}

	if prev, ok := l.last[chatID]; ok {
		next := prev.Add(PerChatInterval)
		if now.Before(next) {
			d := next.Sub(now)
			if d > wait {
				wait = d
			}
		}
	}

	if kind == ChatGroup || kind == ChatChannel {
		times := l.group[chatID]
		cut := now.Add(-GroupWindow)
		kept := times[:0]
		for _, t := range times {
			if t.After(cut) {
				kept = append(kept, t)
			}
		}
		l.group[chatID] = kept
		if len(kept) >= GroupWindowN {
			d := kept[0].Add(GroupWindow).Sub(now)
			if d > wait {
				wait = d
			}
		}
	}

	if wait > 0 {
		return wait
	}

	l.tokens--
	l.last[chatID] = now
	if kind == ChatGroup || kind == ChatChannel {
		l.group[chatID] = append(l.group[chatID], now)
	}
	return 0
}
