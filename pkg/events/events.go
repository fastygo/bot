// Package events defines outbound application events and a signed webhook dispatcher.
package events

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/fastygo/bot/pkg/clock"
	"github.com/fastygo/bot/pkg/httpsig"
	"github.com/fastygo/bot/pkg/metrics"
)

const (
	TypeMessageReceived  = "message.received"
	TypeAccountLinked    = "account.linked"
	TypeRecipientBlocked = "recipient.blocked"
	TypeRecipientActive  = "recipient.active"
	TypeDeliveryFailed   = "delivery.failed"
	TypeWebhookError     = "telegram.webhook_error"
	TypePendingUpdates   = "telegram.pending_updates"
)

// Event is a channel-agnostic notification for integrators.
type Event struct {
	Type     string          `json:"type"`
	At       time.Time       `json:"at"`
	UserID   string          `json:"user_id,omitempty"`
	ChatID   int64           `json:"chat_id,omitempty"`
	UpdateID int64           `json:"update_id,omitempty"`
	Channel  string          `json:"channel,omitempty"`
	Error    string          `json:"error,omitempty"`
	Payload  json.RawMessage `json:"payload,omitempty"`
}

// Emitter is optional; nil is a no-op.
type Emitter interface {
	Emit(ctx context.Context, e Event)
}

// LogEmitter writes events via slog without secrets.
type LogEmitter struct{}

// Emit logs e.
func (LogEmitter) Emit(_ context.Context, e Event) {
	slog.Info("event", "type", e.Type, "chat_id", e.ChatID, "update_id", e.UpdateID, "channel", e.Channel)
}

// WebhookConfig is opt-in outbound delivery.
type WebhookConfig struct {
	URL     string
	Secret  []byte
	Client  *http.Client
	Retries int
	Window  time.Duration
}

// Dispatcher POSTs JSON events with HMAC headers. Secret is never logged.
type Dispatcher struct {
	cfg     WebhookConfig
	clk     clock.Clock
	metrics *metrics.Registry
}

// NewDispatcher returns an Emitter that posts signed events to cfg.URL. clk and m may be nil.
func NewDispatcher(cfg WebhookConfig, clk clock.Clock, m *metrics.Registry) *Dispatcher {
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 10 * time.Second}
	}
	if cfg.Retries <= 0 {
		cfg.Retries = 3
	}
	if clk == nil {
		clk = clock.Real()
	}
	return &Dispatcher{cfg: cfg, clk: clk, metrics: m}
}

// Emit POSTs e to the webhook with retries and backoff. Failures are logged, not returned.
func (d *Dispatcher) Emit(ctx context.Context, e Event) {
	if d == nil || d.cfg.URL == "" {
		return
	}
	if e.At.IsZero() {
		e.At = d.clk.Now()
	}
	body, err := json.Marshal(e)
	if err != nil {
		slog.Error("events marshal", "error", err)
		return
	}
	var last error
	backoff := 100 * time.Millisecond
	for attempt := 0; attempt < d.cfg.Retries; attempt++ {
		if err := ctx.Err(); err != nil {
			return
		}
		last = d.post(ctx, body)
		if last == nil {
			if d.metrics != nil {
				d.metrics.Inc("bot_event_webhooks_total", "result", "ok")
			}
			return
		}
		if err := d.clk.Sleep(ctx, backoff); err != nil {
			return
		}
		backoff *= 2
		if backoff > 5*time.Second {
			backoff = 5 * time.Second
		}
	}
	if d.metrics != nil {
		d.metrics.Inc("bot_event_webhooks_total", "result", "failed")
	}
	slog.Error("events webhook", "error", last)
}

func (d *Dispatcher) post(ctx context.Context, body []byte) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.cfg.URL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if err := httpsig.SetHeaders(req.Header, d.cfg.Secret, d.clk.Now(), body); err != nil {
		return err
	}
	resp, err := d.cfg.Client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 || resp.StatusCode == http.StatusTooManyRequests {
		return errors.New(resp.Status)
	}
	if resp.StatusCode >= 400 {
		return errors.New(resp.Status)
	}
	return nil
}

// Multi fans out to several emitters.
type Multi []Emitter

// Emit forwards e to every non-nil emitter.
func (m Multi) Emit(ctx context.Context, e Event) {
	for _, em := range m {
		if em != nil {
			em.Emit(ctx, e)
		}
	}
}

// Emit calls em.Emit when em is not nil.
func Emit(em Emitter, ctx context.Context, e Event) {
	if em != nil {
		em.Emit(ctx, e)
	}
}
