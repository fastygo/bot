package reliability

import (
	"container/heap"
	"context"
	"sync"

	"github.com/fastygo/bot/pkg/botapi"
)

// Priority of an outgoing Bot API method.
type Priority int

const (
	PriorityHigh   Priority = 0 // answers, edits, chat actions
	PriorityNormal Priority = 1 // sendMessage / media
	PriorityLow    Priority = 2 // setMyCommands, webhook admin
)

// PriorityOf classifies a method for the send queue.
func PriorityOf(m botapi.Method) Priority {
	if m == nil {
		return PriorityNormal
	}
	switch m.MethodName() {
	case "answerCallbackQuery", "answerInlineQuery", "editMessageText", "editMessageReplyMarkup", "sendChatAction":
		return PriorityHigh
	case "setMyCommands", "setWebhook", "deleteWebhook", "getWebhookInfo", "getMe", "getUpdates", "setChatMenuButton", "getFile":
		return PriorityLow
	default:
		return PriorityNormal
	}
}

type item struct {
	pri Priority
	seq uint64
	m   botapi.Method
}

type pq []*item

func (p pq) Len() int { return len(p) }
func (p pq) Less(i, j int) bool {
	if p[i].pri != p[j].pri {
		return p[i].pri < p[j].pri
	}
	return p[i].seq < p[j].seq
}
func (p pq) Swap(i, j int) { p[i], p[j] = p[j], p[i] }
func (p *pq) Push(x any)   { *p = append(*p, x.(*item)) }
func (p *pq) Pop() any     { old := *p; n := len(old); x := old[n-1]; *p = old[:n-1]; return x }

// SendQueue is a priority FIFO of outgoing methods.
type SendQueue struct {
	mu     sync.Mutex
	cond   *sync.Cond
	h      pq
	seq    uint64
	closed bool
}

// NewSendQueue returns an empty queue.
func NewSendQueue() *SendQueue {
	q := &SendQueue{}
	q.cond = sync.NewCond(&q.mu)
	heap.Init(&q.h)
	return q
}

// Push enqueues m with the priority from PriorityOf.
func (q *SendQueue) Push(m botapi.Method) {
	q.PushPriority(m, PriorityOf(m))
}

// PushPriority enqueues m with an explicit priority (e.g. broadcasts as PriorityLow).
func (q *SendQueue) PushPriority(m botapi.Method, pri Priority) {
	if q == nil || m == nil {
		return
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	q.seq++
	heap.Push(&q.h, &item{pri: pri, seq: q.seq, m: m})
	q.cond.Signal()
}

// Pop blocks until an item is available, ctx is done, or the queue is closed.
func (q *SendQueue) Pop(ctx context.Context) (botapi.Method, bool) {
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-ctx.Done():
			q.cond.Broadcast()
		case <-stop:
		}
	}()

	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.h) == 0 && !q.closed && ctx.Err() == nil {
		q.cond.Wait()
	}
	if ctx.Err() != nil || (q.closed && len(q.h) == 0) {
		return nil, false
	}
	it := heap.Pop(&q.h).(*item)
	return it.m, true
}

// Close wakes all waiters; Pop then drains and returns false.
func (q *SendQueue) Close() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.closed = true
	q.cond.Broadcast()
}

// Len returns the number of queued methods.
func (q *SendQueue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.h)
}
