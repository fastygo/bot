// Package clock abstracts time for production code and deterministic tests.
package clock

import (
	"context"
	"time"
)

// Clock is a source of time and cancellable sleeps.
type Clock interface {
	Now() time.Time
	// Sleep blocks until d has elapsed, ctx is canceled, or the clock is advanced
	// far enough (fake clocks). d <= 0 returns ctx.Err() immediately.
	Sleep(ctx context.Context, d time.Duration) error
}

type realClock struct{}

// Real is the wall clock.
func Real() Clock { return realClock{} }

func (realClock) Now() time.Time { return time.Now() }

func (realClock) Sleep(ctx context.Context, d time.Duration) error {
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
