package core

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/clock"
)

// scripted returns the scripted results in order, then blocks until ctx is done.
type scripted struct {
	steps []step
	calls int
}

type step struct {
	updates []botapi.Update
	err     error
}

func (s *scripted) Updates(ctx context.Context) ([]botapi.Update, error) {
	if s.calls < len(s.steps) {
		st := s.steps[s.calls]
		s.calls++
		return st.updates, st.err
	}
	s.calls++
	<-ctx.Done()
	return nil, ctx.Err()
}

// instantClock records sleeps without waiting.
type instantClock struct{ slept []time.Duration }

func (c *instantClock) Now() time.Time { return time.Unix(0, 0) }
func (c *instantClock) Sleep(ctx context.Context, d time.Duration) error {
	c.slept = append(c.slept, d)
	return ctx.Err()
}

var _ clock.Clock = (*instantClock)(nil)

func apiErr(code int, desc string) error {
	return &botapi.APIError{Code: code, Description: desc, Method: "getUpdates"}
}

func TestPumpRetriesTransientThenDelivers(t *testing.T) {
	src := &scripted{steps: []step{
		{err: errors.New("dial tcp: connection reset by peer")},
		{err: apiErr(502, "Bad Gateway")},
		{err: apiErr(409, "Conflict: terminated by other getUpdates request")},
		{updates: []botapi.Update{{UpdateID: 7}}},
	}}
	clk := &instantClock{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var retries []int
	var got []int64
	err := PumpWithOptions(ctx, src, func(_ context.Context, u botapi.Update) error {
		got = append(got, u.UpdateID)
		cancel()
		return nil
	}, PumpOptions{
		MinBackoff: 100 * time.Millisecond,
		MaxBackoff: time.Second,
		Clock:      clk,
		Rand:       func() float64 { return 0.999 },
		OnRetry:    func(_ error, attempt int, _ time.Duration) { retries = append(retries, attempt) },
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if len(got) != 1 || got[0] != 7 {
		t.Fatalf("updates = %v", got)
	}
	if len(retries) != 3 || retries[2] != 3 {
		t.Fatalf("retries = %v", retries)
	}
	// Exponential: ~100ms, ~200ms, ~400ms (upper end of the jitter range).
	want := []time.Duration{100, 200, 400}
	for i, d := range clk.slept {
		w := want[i] * time.Millisecond
		if d < w/2 || d > w {
			t.Fatalf("sleep %d = %v, want in [%v, %v]", i, d, w/2, w)
		}
	}
}

func TestPumpBackoffCapsAndResets(t *testing.T) {
	o := PumpOptions{MinBackoff: time.Second, MaxBackoff: 4 * time.Second, Rand: func() float64 { return 0 }}.withDefaults()
	for attempt, want := range map[int]time.Duration{1: 500 * time.Millisecond, 2: time.Second, 3: 2 * time.Second, 10: 2 * time.Second} {
		if got := o.backoff(attempt, errors.New("x")); got != want {
			t.Fatalf("attempt %d: %v, want %v", attempt, got, want)
		}
	}
	ra := &botapi.APIError{Code: 429, Parameters: &botapi.ResponseParameters{RetryAfter: 9}}
	if got := o.backoff(1, ra); got != 9*time.Second {
		t.Fatalf("retry_after: %v", got)
	}
}

func TestPumpStopsOnFatal(t *testing.T) {
	for _, err := range []error{
		apiErr(401, "Unauthorized"),
		apiErr(404, "Not Found"),
		apiErr(409, "Conflict: can't use getUpdates method while webhook is active; use deleteWebhook to delete the webhook first"),
		Permanent(errors.New("misconfigured")),
	} {
		src := &scripted{steps: []step{{err: err}}}
		clk := &instantClock{}
		got := PumpWithOptions(context.Background(), src, func(context.Context, botapi.Update) error { return nil }, PumpOptions{Clock: clk})
		if got == nil || !errors.Is(got, err) {
			t.Fatalf("%v: got %v", err, got)
		}
		if len(clk.slept) != 0 {
			t.Fatalf("%v: slept %v", err, clk.slept)
		}
	}
}

func TestPumpMaxRetries(t *testing.T) {
	boom := errors.New("network down")
	src := &scripted{steps: []step{{err: boom}, {err: boom}, {err: boom}}}
	err := PumpWithOptions(context.Background(), src, func(context.Context, botapi.Update) error { return nil },
		PumpOptions{MaxRetries: 2, Clock: &instantClock{}})
	if !errors.Is(err, boom) || src.calls != 3 {
		t.Fatalf("err=%v calls=%d", err, src.calls)
	}
}

func TestPumpRespectsContextDuringBackoff(t *testing.T) {
	src := &scripted{steps: []step{{err: errors.New("timeout")}}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := PumpWithOptions(ctx, src, func(context.Context, botapi.Update) error { return nil }, PumpOptions{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	// Real clock: a canceled ctx must not block on the backoff sleep.
	ctx2, cancel2 := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel2()
	src2 := &scripted{steps: []step{{err: errors.New("timeout")}}}
	start := time.Now()
	err = PumpWithOptions(ctx2, src2, func(context.Context, botapi.Update) error { return nil }, PumpOptions{MinBackoff: time.Minute})
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Fatalf("err=%v after %v", err, time.Since(start))
	}
}

func TestPumpReturnsHandlerError(t *testing.T) {
	src := &scripted{steps: []step{{updates: []botapi.Update{{UpdateID: 1}}}}}
	stop := errors.New("stop")
	if err := Pump(context.Background(), src, func(context.Context, botapi.Update) error { return stop }); !errors.Is(err, stop) {
		t.Fatalf("err = %v", err)
	}
}
