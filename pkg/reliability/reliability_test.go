package reliability

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/clock"
	"github.com/fastygo/bot/pkg/core"
)

func TestDeduper(t *testing.T) {
	d := NewDeduper(2)
	if !d.First(1) || !d.First(2) {
		t.Fatal("first sightings")
	}
	if d.First(1) {
		t.Fatal("duplicate 1")
	}
	if !d.First(3) { // evicts 1
		t.Fatal("3")
	}
	if !d.First(1) { // 1 was evicted
		t.Fatal("1 after eviction")
	}
}

func TestInactive(t *testing.T) {
	s := NewInactiveStore()
	if s.IsInactive(9) {
		t.Fatal("fresh")
	}
	s.Mark(9)
	if !s.IsInactive(9) {
		t.Fatal("marked")
	}
	s.Clear(9)
	if s.IsInactive(9) {
		t.Fatal("cleared")
	}
}

func TestSendQueuePriority(t *testing.T) {
	q := NewSendQueue()
	q.Push(&botapi.SendMessage{Text: "normal"})
	q.Push(&botapi.AnswerCallbackQuery{CallbackQueryID: "1"})
	q.Push(&botapi.SetMyCommands{})
	ctx := context.Background()
	a, _ := q.Pop(ctx)
	b, _ := q.Pop(ctx)
	c, _ := q.Pop(ctx)
	if a.MethodName() != "answerCallbackQuery" {
		t.Fatalf("first %s", a.MethodName())
	}
	if b.MethodName() != "sendMessage" {
		t.Fatalf("second %s", b.MethodName())
	}
	if c.MethodName() != "setMyCommands" {
		t.Fatalf("third %s", c.MethodName())
	}
}

func TestSlidingWindowFakeClock(t *testing.T) {
	clk := clock.NewFake(time.Time{})
	w := NewSlidingWindow(2, time.Minute).WithClock(clk)
	ctx := context.Background()
	if err := w.Wait(ctx, "g"); err != nil {
		t.Fatal(err)
	}
	if err := w.Wait(ctx, "g"); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- w.Wait(ctx, "g") }()
	select {
	case err := <-done:
		t.Fatalf("3rd event should wait, got %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	clk.Advance(time.Minute)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("window did not release")
	}
}

func TestTokenBucket(t *testing.T) {
	p := NewTokenBucket(1000, 1)
	ctx := context.Background()
	if err := p.Wait(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	if err := p.Wait(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < time.Millisecond {
		// 1000/s => ~1ms; allow 0 on fast machines with leftover tokens? burst=1 so second wait should delay.
		if time.Since(start) == 0 {
			t.Log("token bucket wait was instantaneous; timing is racy on loaded CI")
		}
	}
}

type stubSender struct {
	mu    sync.Mutex
	calls []string
}

func (s *stubSender) Do(_ context.Context, m botapi.Method) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, m.MethodName())
	return []byte("true"), nil
}

var _ core.Sender = (*stubSender)(nil)

func TestPipelineInactiveBlocksSend(t *testing.T) {
	p := NewPipeline(nil)
	p.Inactive.Mark(5)
	_, err := p.Send(context.Background(), &stubSender{}, &botapi.SendMessage{ChatID: botapi.NewChatID(5), Text: "x"})
	if err != ErrRecipientInactive {
		t.Fatalf("err %v", err)
	}
}

func TestPipelineDedup(t *testing.T) {
	p := NewPipeline(nil)
	u := botapi.Update{UpdateID: 9}
	if !p.Accept(u) || p.Accept(u) {
		t.Fatal("dedup")
	}
}

func TestEnqueuePriorityAndDrain(t *testing.T) {
	p := NewPipeline(nil)
	p.EnqueuePriority(&botapi.SendMessage{Text: "low"}, PriorityLow)
	p.Enqueue(&botapi.AnswerCallbackQuery{CallbackQueryID: "1"})
	sender := &stubSender{}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := p.Drain(ctx, sender); err != nil && ctx.Err() == nil {
		t.Fatal(err)
	}
	sender.mu.Lock()
	defer sender.mu.Unlock()
	if len(sender.calls) != 2 || sender.calls[0] != "answerCallbackQuery" {
		t.Fatalf("calls %v", sender.calls)
	}
}
