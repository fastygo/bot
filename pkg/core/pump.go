package core

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/clock"
)

// Default backoff bounds for PumpWithOptions.
const (
	DefaultMinBackoff = 500 * time.Millisecond
	DefaultMaxBackoff = 30 * time.Second
)

// PumpOptions configures how Pump retries failed Updates calls.
// The zero value is ready to use.
type PumpOptions struct {
	// MinBackoff is the first retry delay. Zero means DefaultMinBackoff.
	MinBackoff time.Duration
	// MaxBackoff caps the delay. Zero means DefaultMaxBackoff.
	MaxBackoff time.Duration
	// MaxRetries stops after this many consecutive failures. Zero means no limit.
	MaxRetries int
	// IsFatal reports errors that must stop the pump. nil means IsFatal.
	IsFatal func(error) bool
	// OnRetry is called before each retry sleep (log or count it here).
	OnRetry func(err error, attempt int, wait time.Duration)
	// Clock is used for sleeping. nil means the wall clock.
	Clock clock.Clock
	// Rand returns a value in [0, 1) for jitter. nil means math/rand/v2.
	Rand func() float64
}

// Pump reads Updates until ctx is done and delivers each to handler,
// retrying transient Updates errors with the default PumpOptions.
func Pump(ctx context.Context, src UpdateSource, handler UpdateHandler) error {
	return PumpWithOptions(ctx, src, handler, PumpOptions{})
}

// PumpWithOptions is Pump with explicit retry settings.
//
// Transient Updates errors (network failures, 5xx, 429, 409 from a second
// poller) are retried with exponential backoff and jitter; the delay resets
// after a successful call, and 429 waits at least retry_after. Fatal errors
// (see IsFatal), MaxRetries exhaustion and handler errors stop the pump and
// are returned. When ctx is done, ctx.Err() is returned.
func PumpWithOptions(ctx context.Context, src UpdateSource, handler UpdateHandler, opts PumpOptions) error {
	opts = opts.withDefaults()
	failures := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		updates, err := src.Updates(ctx)
		if err != nil {
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			if opts.IsFatal(err) {
				return fmt.Errorf("core: updates: %w", err)
			}
			failures++
			if opts.MaxRetries > 0 && failures > opts.MaxRetries {
				return fmt.Errorf("core: updates failed %d times: %w", failures, err)
			}
			wait := opts.backoff(failures, err)
			if opts.OnRetry != nil {
				opts.OnRetry(err, failures, wait)
			}
			if err := opts.Clock.Sleep(ctx, wait); err != nil {
				return err
			}
			continue
		}
		failures = 0
		for _, u := range updates {
			if err := handler(ctx, u); err != nil {
				return err
			}
		}
	}
}

func (o PumpOptions) withDefaults() PumpOptions {
	if o.MinBackoff <= 0 {
		o.MinBackoff = DefaultMinBackoff
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = DefaultMaxBackoff
	}
	if o.MaxBackoff < o.MinBackoff {
		o.MaxBackoff = o.MinBackoff
	}
	if o.IsFatal == nil {
		o.IsFatal = IsFatal
	}
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.Rand == nil {
		o.Rand = rand.Float64
	}
	return o
}

// backoff returns the delay before retry number attempt (1-based): the
// exponential step min*2^(attempt-1), capped at max, with "equal jitter"
// (half fixed, half random) so many pollers do not retry in lockstep.
func (o PumpOptions) backoff(attempt int, err error) time.Duration {
	step := o.MinBackoff
	for i := 1; i < attempt && step < o.MaxBackoff; i++ {
		step *= 2
	}
	if step > o.MaxBackoff {
		step = o.MaxBackoff
	}
	wait := step/2 + time.Duration(o.Rand()*float64(step/2))
	var api *botapi.APIError
	if errors.As(err, &api) {
		if ra := api.RetryAfter(); ra > wait {
			wait = ra
		}
	}
	return wait
}

// Permanent marks err as fatal for Pump regardless of its type.
func Permanent(err error) error {
	if err == nil {
		return nil
	}
	return permanentError{err}
}

type permanentError struct{ err error }

func (e permanentError) Error() string { return e.err.Error() }
func (e permanentError) Unwrap() error { return e.err }

// IsFatal is the default Pump classification. Fatal: errors wrapped with
// Permanent, and Bot API errors that retrying cannot fix — 401/403/404
// (bad or revoked token), 409 caused by an active webhook (call
// deleteWebhook or switch to the webhook handler), and other 4xx except
// 429. Everything else (network errors, 5xx, 429, 409 from a concurrent
// getUpdates) is transient.
func IsFatal(err error) bool {
	if err == nil {
		return false
	}
	var p permanentError
	if errors.As(err, &p) {
		return true
	}
	var api *botapi.APIError
	if !errors.As(err, &api) {
		return false
	}
	switch {
	case api.Code == 429 || api.Code >= 500:
		return false
	case api.Code == 409:
		return strings.Contains(strings.ToLower(api.Description), "webhook")
	case api.Code >= 400:
		return true
	default:
		return false
	}
}
