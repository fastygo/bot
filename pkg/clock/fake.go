package clock

import (
	"context"
	"sync"
	"time"
)

type waiter struct {
	when time.Time
	ch   chan struct{}
}

// Fake is a controllable clock for tests. Zero value is ready at Unix 0.
type Fake struct {
	mu      sync.Mutex
	now     time.Time
	waiters []waiter
}

// NewFake starts at t (or Unix 1_700_000_000 if t is zero).
func NewFake(t time.Time) *Fake {
	if t.IsZero() {
		t = time.Unix(1_700_000_000, 0)
	}
	return &Fake{now: t}
}

// Now returns the fake time.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.now
}

// Sleep blocks until Advance or Set moves the clock past d, or ctx is done.
func (f *Fake) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if d <= 0 {
		return nil
	}
	ch := make(chan struct{})
	f.mu.Lock()
	when := f.now.Add(d)
	f.waiters = append(f.waiters, waiter{when: when, ch: ch})
	f.mu.Unlock()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-ch:
		return nil
	}
}

// Advance moves time forward and wakes waiters whose deadline has passed.
func (f *Fake) Advance(d time.Duration) {
	if d < 0 {
		d = 0
	}
	f.mu.Lock()
	f.now = f.now.Add(d)
	now := f.now
	var ready []chan struct{}
	rest := f.waiters[:0]
	for _, w := range f.waiters {
		if !w.when.After(now) {
			ready = append(ready, w.ch)
		} else {
			rest = append(rest, w)
		}
	}
	f.waiters = rest
	f.mu.Unlock()
	for _, ch := range ready {
		close(ch)
	}
}

// Set jumps to t and wakes due waiters.
func (f *Fake) Set(t time.Time) {
	f.mu.Lock()
	if t.Before(f.now) {
		f.now = t
		f.mu.Unlock()
		return
	}
	delta := t.Sub(f.now)
	f.mu.Unlock()
	f.Advance(delta)
}
