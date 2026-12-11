// Package telegram is the Telegram Bot API transport: HTTP JSON via API,
// plus Client which binds the shared engine, reliability pipeline, and
// webhook/polling loop. github.com/go-telegram/bot is not used for send or
// long poll; NewGoTelegramBot remains for callers that talk to pkg/local.
package telegram

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	coreadapter "github.com/fastygo/bot/pkg/adapter"
	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/clock"
	"github.com/fastygo/bot/pkg/core"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/events"
	"github.com/fastygo/bot/pkg/metrics"
	"github.com/fastygo/bot/pkg/reliability"
	"github.com/fastygo/bot/pkg/runtime"
	"github.com/fastygo/bot/pkg/syncgate"
)

// DefaultWorkers is the async-webhook worker count when Options.Workers is unset.
const DefaultWorkers = 4

// Options configures polling, webhook verification, and the reliability pipeline.
// A nil Pipeline uses reliability.NewPipeline(NewPolicy()). Async webhook and
// the outbound Method queue remain opt-in.
type Options struct {
	// AllowedUpdates is sent to getUpdates / setWebhook. nil uses DefaultAllowedUpdates.
	// A non-nil empty slice omits the filter so Telegram uses its own default.
	AllowedUpdates []string
	// WebhookSecretToken is the expected X-Telegram-Bot-Api-Secret-Token value.
	// An empty token disables the check.
	WebhookSecretToken string
	// Workers is the async webhook pool size. Zero means DefaultWorkers.
	Workers int
	// ServerURL overrides the Bot API base URL (httptest servers, pkg/local).
	ServerURL string
	// HTTPClient overrides the Bot API HTTP client.
	HTTPClient *http.Client
	// PollTimeout is getUpdates long-poll timeout in seconds. Zero means 25.
	PollTimeout int
	// Pipeline is the shared reliability layer. nil builds NewPipeline(NewPolicy()).
	Pipeline *reliability.Pipeline
	// AsyncQueue enqueues engine replies instead of sending inline. Client starts
	// Pipeline.RunQueue and drains it on Shutdown.
	AsyncQueue bool
	// AsyncWebhook acks HTTP 200 first and processes via a bounded worker pool.
	AsyncWebhook bool
	// WebhookQueueSize is the async webhook job buffer (backpressure). 0 → 64.
	WebhookQueueSize int
	// Clock overrides wall time (tests).
	Clock clock.Clock
	// Metrics is an optional registry for queue/send/dedup series.
	Metrics *metrics.Registry
	// Events is an optional outbound event emitter.
	Events events.Emitter
	// ShutdownTimeout is used after polling stops to drain the send queue.
	ShutdownTimeout time.Duration
	// OnError is called when handling or sending fails. Must not log secrets.
	OnError func(error)
	// Poll tunes long-polling retries (backoff bounds, MaxRetries, OnRetry).
	// Transient getUpdates failures are retried; 401/404 and an active
	// webhook (409) stop polling. Retries are logged and counted in
	// bot_poll_retries_total.
	Poll core.PumpOptions
}

// DefaultAllowedUpdates are the update types this wrapper maps into botapi.
func DefaultAllowedUpdates() []string {
	return []string{
		"message",
		"callback_query",
		"inline_query",
		"chosen_inline_result",
		"my_chat_member",
		"chat_member",
	}
}

func (o Options) workers() int {
	if o.Workers > 0 {
		return o.Workers
	}
	return DefaultWorkers
}

func (o Options) allowedUpdates() []string {
	if o.AllowedUpdates == nil {
		return DefaultAllowedUpdates()
	}
	return append([]string(nil), o.AllowedUpdates...)
}

// Client is a Telegram Bot API session bound to the shared engine, reliability
// pipeline, and runtime. Long poll and send use telegram.API (Bot API JSON).
type Client struct {
	api     *API
	token   string
	opts    Options
	pipe    *reliability.Pipeline
	rt      *runtime.Runtime
	sender  core.Sender
	pool    *workerPool
	events  events.Emitter
	metrics *metrics.Registry
	clk     clock.Clock
	cancel  context.CancelFunc
	runCtx  context.Context
	queueWG sync.WaitGroup
}

// NewClient creates a Bot API client. The bot token is not logged.
func NewClient(token string, gate *syncgate.Gate, engineBot *engine.Bot, opts Options) (*Client, error) {
	var apiOpts []APIOption
	if opts.ServerURL != "" {
		apiOpts = append(apiOpts, WithServerURL(opts.ServerURL))
	}
	if opts.HTTPClient != nil {
		apiOpts = append(apiOpts, WithHTTPClient(opts.HTTPClient))
	}
	if opts.PollTimeout > 0 {
		apiOpts = append(apiOpts, WithPollTimeout(opts.PollTimeout))
	}
	if allowed := opts.allowedUpdates(); len(allowed) > 0 {
		apiOpts = append(apiOpts, WithAllowedUpdates(allowed...))
	}
	api, err := NewAPI(token, apiOpts...)
	if err != nil {
		return nil, err
	}
	clk := opts.Clock
	if clk == nil {
		clk = clock.Real()
	}
	pipe := opts.Pipeline
	if pipe == nil {
		pipe = reliability.NewPipeline(NewPolicy())
	}
	if pipe.Limiter != nil && pipe.Limiter.Policy != nil && opts.Metrics != nil {
		pipe.Limiter.Policy = waitMetricsPolicy{inner: pipe.Limiter.Policy, metrics: opts.Metrics}
	}
	runCtx, cancel := context.WithCancel(context.Background())
	c := &Client{
		api:     api,
		token:   token,
		opts:    opts,
		pipe:    pipe,
		events:  opts.Events,
		metrics: opts.Metrics,
		clk:     clk,
		cancel:  cancel,
		runCtx:  runCtx,
	}
	c.sender = &sessionSender{
		inner:    api,
		inactive: pipe.Inactive,
		metrics:  opts.Metrics,
		events:   opts.Events,
		clk:      clk,
	}
	c.rt = runtime.New(runtime.Config{
		Bot:        engineBot,
		Source:     api,
		Sender:     c.sender,
		Pipeline:   pipe,
		Gate:       gate,
		Adapter:    coreadapter.NewTelegram(),
		AsyncQueue: opts.AsyncQueue,
		OnError:    opts.OnError,
		OnUpdate: func(u botapi.Update) {
			MapMyChatMember(pipe.Inactive, u)
			c.noteMemberEvents(u)
			if u.Message != nil {
				events.Emit(opts.Events, context.Background(), events.Event{
					Type:     events.TypeMessageReceived,
					At:       clk.Now(),
					ChatID:   u.Message.Chat.ID,
					UpdateID: u.UpdateID,
					Channel:  "telegram",
				})
			}
		},
		OnDedup: func(botapi.Update) {
			if opts.Metrics != nil {
				opts.Metrics.Inc("bot_dedup_hits_total")
			}
		},
	})
	if opts.AsyncWebhook {
		c.pool = newWorkerPool(runCtx, opts.WebhookQueueSize, opts.workers(), func(ctx context.Context, u botapi.Update) {
			c.handleUpdate(ctx, u)
		})
	}
	if opts.AsyncQueue {
		c.queueWG.Add(1)
		go func() {
			defer c.queueWG.Done()
			_ = pipe.RunQueue(runCtx, c.sender)
		}()
	}
	return c, nil
}

func (c *Client) noteMemberEvents(u botapi.Update) {
	m := u.MyChatMember
	if m == nil {
		return
	}
	inactive := false
	switch m.NewChatMember.Status {
	case botapi.ChatMemberStatusKicked, botapi.ChatMemberStatusLeft:
		inactive = true
	}
	typ := events.TypeRecipientActive
	if inactive {
		typ = events.TypeRecipientBlocked
	}
	events.Emit(c.events, context.Background(), events.Event{
		Type:     typ,
		At:       c.clk.Now(),
		ChatID:   m.Chat.ID,
		UpdateID: u.UpdateID,
		Channel:  "telegram",
		Error:    m.NewChatMember.Status,
	})
}

func (c *Client) handleUpdate(ctx context.Context, u botapi.Update) {
	if err := c.rt.Handle(ctx, u); err != nil {
		if ctx.Err() != nil {
			slog.Info("telegram update canceled", "update_id", u.UpdateID)
			return
		}
		slog.Error("telegram update", "error", Redact(err.Error(), c.token), "update_id", u.UpdateID)
		if c.opts.OnError != nil {
			c.opts.OnError(err)
		}
	}
	if c.metrics != nil && c.pipe != nil && c.pipe.Queue != nil {
		c.metrics.Set("bot_queue_depth", int64(c.pipe.Queue.Len()))
	}
}

// StartPolling runs Poll and logs a fatal polling error instead of
// returning it. See Poll.
func (c *Client) StartPolling(ctx context.Context) {
	if err := c.Poll(ctx); err != nil && ctx.Err() == nil {
		slog.Error("telegram polling stopped", "error", Redact(err.Error(), c.token))
		if c.opts.OnError != nil {
			c.opts.OnError(errors.New(Redact(err.Error(), c.token)))
		}
	}
}

// Poll long-polls getUpdates until ctx is canceled or a fatal error occurs,
// retrying transient failures with backoff (Options.Poll). The send queue is
// then drained with ShutdownTimeout (default 30s). It returns nil when ctx
// was canceled, else the fatal error.
func (c *Client) Poll(ctx context.Context) error {
	opts := c.opts.Poll
	if opts.Clock == nil {
		opts.Clock = c.clk
	}
	userRetry := opts.OnRetry
	opts.OnRetry = func(err error, attempt int, wait time.Duration) {
		slog.Warn("telegram polling retry", "attempt", attempt, "wait", wait, "error", Redact(err.Error(), c.token))
		if c.metrics != nil {
			c.metrics.Inc("bot_poll_retries_total")
		}
		if userRetry != nil {
			userRetry(err, attempt, wait)
		}
	}
	err := core.PumpWithOptions(ctx, c.api, func(ctx context.Context, u botapi.Update) error {
		c.handleUpdate(ctx, u)
		return nil
	}, opts)
	if ctx.Err() != nil {
		err = nil
	}
	timeout := c.opts.ShutdownTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	drain, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_ = c.Shutdown(drain)
	if err != nil {
		return redactedError{err: err, token: c.token}
	}
	return nil
}

// redactedError hides the bot token in Error() but keeps errors.Is/As.
type redactedError struct {
	err   error
	token string
}

func (e redactedError) Error() string { return Redact(e.err.Error(), e.token) }
func (e redactedError) Unwrap() error { return e.err }

// Shutdown cancels webhook workers and drains the send queue.
func (c *Client) Shutdown(ctx context.Context) error {
	if c.cancel != nil {
		c.cancel()
	}
	var first error
	if c.pool != nil {
		if err := c.pool.shutdown(ctx); err != nil && first == nil {
			first = err
		}
	}
	done := make(chan struct{})
	go func() {
		c.queueWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		if first == nil {
			first = ctx.Err()
		}
		return first
	}
	if err := c.pipe.Drain(ctx, c.sender); err != nil && first == nil {
		first = err
	}
	return first
}

// EnqueueBroadcast submits outbound methods at low (broadcast) priority.
func (c *Client) EnqueueBroadcast(ctx context.Context, methods []botapi.Method) error {
	if c.opts.AsyncQueue && c.pipe != nil {
		for _, m := range methods {
			c.pipe.EnqueuePriority(m, reliability.PriorityLow)
		}
		if c.metrics != nil && c.pipe.Queue != nil {
			c.metrics.Set("bot_queue_depth", int64(c.pipe.Queue.Len()))
		}
		return nil
	}
	return c.Send(ctx, methods)
}

// Send delivers methods through the reliability pipeline (interactive / PriorityOf).
func (c *Client) Send(ctx context.Context, methods []botapi.Method) error {
	for _, m := range methods {
		if m == nil {
			continue
		}
		if _, err := c.pipe.Send(ctx, c.sender, m); err != nil && !errors.Is(err, reliability.ErrRecipientInactive) {
			return err
		}
	}
	return nil
}

// Pipeline exposes the reliability pipeline (inactive store, queue, limiter).
func (c *Client) Pipeline() *reliability.Pipeline { return c.pipe }

// APITransport returns the HTTP Bot API client.
func (c *Client) APITransport() *API { return c.api }

// Do implements core.Sender using the HTTP Bot API client (retries, no pipeline).
func (c *Client) Do(ctx context.Context, m botapi.Method) (json.RawMessage, error) {
	if c == nil || c.api == nil {
		return nil, fmt.Errorf("telegram: client has no API transport")
	}
	return c.api.Do(ctx, m)
}

// Updates implements core.UpdateSource using getUpdates.
func (c *Client) Updates(ctx context.Context) ([]botapi.Update, error) {
	if c == nil || c.api == nil {
		return nil, fmt.Errorf("telegram: client has no API transport")
	}
	return c.api.Updates(ctx)
}

var (
	_ core.UpdateSource = (*Client)(nil)
	_ core.Sender       = (*Client)(nil)
)

// RunPolling long-polls until ctx is canceled (nil) or a fatal error occurs.
func RunPolling(ctx context.Context, token string, gate *syncgate.Gate, engineBot *engine.Bot) error {
	return RunPollingWithOptions(ctx, token, gate, engineBot, Options{})
}

// RunPollingWithOptions is RunPolling with explicit transport options.
func RunPollingWithOptions(ctx context.Context, token string, gate *syncgate.Gate, engineBot *engine.Bot, opts Options) error {
	client, err := NewClient(token, gate, engineBot, opts)
	if err != nil {
		return err
	}
	return client.Poll(ctx)
}

type sessionSender struct {
	inner    core.Sender
	inactive *reliability.InactiveStore
	metrics  *metrics.Registry
	events   events.Emitter
	clk      clock.Clock
}

func (s *sessionSender) Do(ctx context.Context, m botapi.Method) (json.RawMessage, error) {
	if s == nil || s.inner == nil {
		return nil, fmt.Errorf("telegram: nil sender")
	}
	start := s.clk.Now()
	raw, err := s.inner.Do(ctx, m)
	chatID := botapi.MethodChatID(m)
	MapAPIError(s.inactive, err, chatID)
	if s.metrics != nil {
		s.metrics.Observe("bot_send_latency_seconds", s.clk.Now().Sub(start), "channel", "telegram")
		if err != nil {
			s.metrics.Inc("bot_sends_total", "channel", "telegram", "result", "failed")
		} else {
			s.metrics.Inc("bot_sends_total", "channel", "telegram", "result", "ok")
		}
	}
	if err != nil {
		desc := Redact(err.Error())
		var api *botapi.APIError
		if errors.As(err, &api) && api.Code == 403 {
			events.Emit(s.events, ctx, events.Event{
				Type:    events.TypeRecipientBlocked,
				At:      s.clk.Now(),
				ChatID:  chatID,
				Channel: "telegram",
				Error:   "forbidden",
			})
		}
		events.Emit(s.events, ctx, events.Event{
			Type:    events.TypeDeliveryFailed,
			At:      s.clk.Now(),
			ChatID:  chatID,
			Channel: "telegram",
			Error:   desc,
		})
	}
	return raw, err
}

type waitMetricsPolicy struct {
	inner   reliability.Policy
	metrics *metrics.Registry
}

func (p waitMetricsPolicy) Wait(ctx context.Context, key string) error {
	start := time.Now()
	err := p.inner.Wait(ctx, key)
	if p.metrics != nil && time.Since(start) > time.Millisecond {
		p.metrics.Inc("bot_rate_limit_waits_total")
	}
	return err
}
