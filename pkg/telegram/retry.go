package telegram

import (
	"context"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
)

const (
	maxAttempts   = 4
	maxRetryAfter = 60 * time.Second
	baseBackoff   = 150 * time.Millisecond
	maxBackoff    = 2 * time.Second
)

// retryAfterUnit is the RetryAfter scale. Tests shrink it so 429 retries stay fast.
var retryAfterUnit = time.Second

func callAPI(ctx context.Context, fn func() error) error {
	var last error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			if last != nil {
				return errors.Join(err, last)
			}
			return err
		}
		err := fn()
		if err == nil {
			return nil
		}
		last = err
		if !shouldRetry(err) || attempt == maxAttempts-1 {
			return err
		}
		if !sleepBackoff(ctx, err, attempt) {
			if ctx.Err() != nil {
				return errors.Join(ctx.Err(), err)
			}
			return err
		}
	}
	return last
}

func shouldRetry(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var api *botapi.APIError
	if errors.As(err, &api) {
		return api.Code == 429 || api.Code >= 500
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, part := range []string{"timeout", "connection reset", "temporary failure", "eof", "broken pipe"} {
		if strings.Contains(msg, part) {
			return true
		}
	}
	return false
}

func sleepBackoff(ctx context.Context, err error, attempt int) bool {
	wait := backoffFor(err, attempt)
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func backoffFor(err error, attempt int) time.Duration {
	var api *botapi.APIError
	if errors.As(err, &api) && api.Code == 429 {
		n := 0
		if api.Parameters != nil {
			n = api.Parameters.RetryAfter
		}
		wait := time.Duration(n) * retryAfterUnit
		if wait <= 0 {
			wait = time.Second
		}
		if wait > maxRetryAfter {
			wait = maxRetryAfter
		}
		return wait
	}
	wait := baseBackoff << attempt
	if wait > maxBackoff {
		wait = maxBackoff
	}
	return wait
}
