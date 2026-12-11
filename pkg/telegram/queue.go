package telegram

import (
	"context"
	"errors"
	"sync"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/clock"
	"github.com/fastygo/bot/pkg/metrics"
)

// Priority prefers interactive replies over broadcasts.
type Priority int

const (
	PriorityBroadcast   Priority = 0
	PriorityInteractive Priority = 1
)

var (
	ErrQueueClosed  = errors.New("telegram: send queue closed")
	ErrQueueTimeout = errors.New("telegram: send queue full")
)

// SendJob is one outbound batch.
type SendJob struct {
	Priority Priority
	ChatID   int64
	Kind     ChatKind
	Messages []botapi.OutgoingMessage
	done     chan error
}

type senderFunc func(ctx context.Context, msgs []botapi.OutgoingMessage) error

// SendQueue rate-limits and prioritizes outbound Telegram calls.
type SendQueue struct {
	interactive chan SendJob
	broadcast   chan SendJob
	limiter     *Limiter
	recipients  RecipientStore
	send        senderFunc
	metrics     *metrics.Registry
	clk         clock.Clock
	workers     int

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
	once   sync.Once
}

type QueueConfig struct {
	Size    int // per-priority buffer; 0 → 128
	Workers int // 0 → 2
}

func NewSendQueue(cfg QueueConfig, limiter *Limiter, recipients RecipientStore, send senderFunc, m *metrics.Registry, clk clock.Clock) *SendQueue {
	size := cfg.Size
	if size <= 0 {
		size = 128
	}
	workers := cfg.Workers
	if workers <= 0 {
		workers = 2
	}
	if clk == nil {
		clk = clock.Real()
	}
	ctx, cancel := context.WithCancel(context.Background())
	q := &SendQueue{
		interactive: make(chan SendJob, size),
		broadcast:   make(chan SendJob, size),
		limiter:     limiter,
		recipients:  recipients,
		send:        send,
		metrics:     m,
		clk:         clk,
		workers:     workers,
		ctx:         ctx,
		cancel:      cancel,
	}
	for i := 0; i < workers; i++ {
		q.wg.Add(1)
		go q.loop()
	}
	return q
}

func (q *SendQueue) Depth() int {
	if q == nil {
		return 0
	}
	return len(q.interactive) + len(q.broadcast)
}

func (q *SendQueue) reportDepth() {
	if q.metrics == nil {
		return
	}
	q.metrics.Set("bot_queue_depth", int64(q.Depth()))
}

// Submit enqueues msgs and waits for the send result or ctx cancel.
func (q *SendQueue) Submit(ctx context.Context, prio Priority, chatID int64, kind ChatKind, msgs []botapi.OutgoingMessage) error {
	if q == nil {
		return q.sendDirect(ctx, chatID, msgs)
	}
	if len(msgs) == 0 {
		return nil
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	job := SendJob{Priority: prio, ChatID: chatID, Kind: kind, Messages: msgs, done: make(chan error, 1)}
	ch := q.broadcast
	if prio >= PriorityInteractive {
		ch = q.interactive
	}
	select {
	case <-q.ctx.Done():
		return ErrQueueClosed
	case <-ctx.Done():
		return ctx.Err()
	case ch <- job:
		q.reportDepth()
	}
	select {
	case err := <-job.done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-q.ctx.Done():
		select {
		case err := <-job.done:
			return err
		default:
			return ErrQueueClosed
		}
	}
}

func (q *SendQueue) sendDirect(ctx context.Context, chatID int64, msgs []botapi.OutgoingMessage) error {
	if q != nil && q.recipients != nil {
		if r, ok := q.recipients.Get(chatID); ok && r.Status == RecipientInactive {
			return nil
		}
	}
	if q == nil || q.send == nil {
		return nil
	}
	return q.send(ctx, msgs)
}

func (q *SendQueue) loop() {
	defer q.wg.Done()
	for {
		job, ok := q.take()
		if !ok {
			return
		}
		err := q.exec(q.ctx, job)
		if job.done != nil {
			job.done <- err
		}
		q.reportDepth()
	}
}

func (q *SendQueue) take() (SendJob, bool) {
	for {
		select {
		case job := <-q.interactive:
			return job, true
		default:
		}
		select {
		case job := <-q.interactive:
			return job, true
		case job := <-q.broadcast:
			return job, true
		case <-q.ctx.Done():
			select {
			case job := <-q.interactive:
				return job, true
			case job := <-q.broadcast:
				return job, true
			default:
				return SendJob{}, false
			}
		}
	}
}

func (q *SendQueue) exec(ctx context.Context, job SendJob) error {
	if ctx.Err() != nil {
		ctx = context.Background()
	}
	if q.recipients != nil {
		if r, ok := q.recipients.Get(job.ChatID); ok && r.Status == RecipientInactive {
			if q.metrics != nil {
				q.metrics.Inc("bot_sends_skipped_total", "reason", "inactive")
			}
			return nil
		}
	}
	if q.limiter != nil {
		if err := q.limiter.Wait(ctx, job.ChatID, job.Kind); err != nil {
			return err
		}
	}
	if q.send == nil {
		return nil
	}
	start := q.clk.Now()
	err := q.send(ctx, job.Messages)
	if q.metrics != nil {
		q.metrics.Observe("bot_send_latency_seconds", q.clk.Now().Sub(start), "channel", "telegram")
		if err != nil {
			q.metrics.Inc("bot_sends_total", "channel", "telegram", "result", "failed")
		} else {
			q.metrics.Inc("bot_sends_total", "channel", "telegram", "result", "ok")
		}
	}
	return err
}

// Shutdown stops accepting jobs and waits for workers to drain, or ctx.
func (q *SendQueue) Shutdown(ctx context.Context) error {
	if q == nil {
		return nil
	}
	q.once.Do(func() { q.cancel() })
	done := make(chan struct{})
	go func() {
		q.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func chatIDOf(msgs []botapi.OutgoingMessage) int64 {
	for _, m := range msgs {
		if m.ChatID != 0 {
			return int64(m.ChatID)
		}
	}
	return 0
}
