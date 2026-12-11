// Package core holds transport-agnostic interfaces. Engine and adapter
// depend on these — never on Telegram client types.
package core

import (
	"context"
	"encoding/json"

	"github.com/fastygo/bot/pkg/botapi"
)

// UpdateHandler consumes one Bot API update.
type UpdateHandler func(ctx context.Context, u botapi.Update) error

// UpdateSource yields Bot API updates. Implementations may block (long poll).
// Webhook / in-process transports can also push via HandlerSource.
type UpdateSource interface {
	Updates(ctx context.Context) ([]botapi.Update, error)
}

// HandlerSource is an optional push-style source. Adapters that already
// receive HTTP webhooks register the engine handler instead of polling.
type HandlerSource interface {
	SetHandler(h UpdateHandler)
}

// Sender executes a Bot API method and returns the envelope result payload
// (the JSON value of "result"), or an error (*botapi.APIError on ok=false).
type Sender interface {
	Do(ctx context.Context, m botapi.Method) (json.RawMessage, error)
}

// DoDecode calls Sender.Do and unmarshals the result into T.
func DoDecode[T any](ctx context.Context, s Sender, m botapi.Method) (T, error) {
	var zero T
	raw, err := s.Do(ctx, m)
	if err != nil {
		return zero, err
	}
	if len(raw) == 0 || string(raw) == "null" {
		return zero, nil
	}
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		return zero, err
	}
	return v, nil
}

// Pump reads Updates until ctx is done and delivers each to handler.
func Pump(ctx context.Context, src UpdateSource, handler UpdateHandler) error {
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		updates, err := src.Updates(ctx)
		if err != nil {
			return err
		}
		for _, u := range updates {
			if err := handler(ctx, u); err != nil {
				return err
			}
		}
	}
}
