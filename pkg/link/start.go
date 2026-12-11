package link

import (
	"context"
	"time"

	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/events"
)

// OnStart is engine middleware that consumes /start <token> and links the
// Telegram user to the internal id encoded in the token.
func OnStart(tokens *Tokens, store Store, em events.Emitter) engine.Middleware {
	return func(next engine.Handler) engine.Handler {
		return func(ctx context.Context, c *engine.Context) error {
			payload, isStart := StartPayload(c.Text)
			if !isStart || payload == "" || tokens == nil || c.From == nil {
				return next(ctx, c)
			}
			internal, err := tokens.Consume(payload, time.Now())
			if err != nil {
				return next(ctx, c)
			}
			if store != nil {
				if err := store.Link(internal, c.From.ID); err != nil {
					return err
				}
			}
			events.Emit(em, ctx, events.Event{
				Type:     events.TypeAccountLinked,
				At:       time.Now(),
				UserID:   internal,
				ChatID:   c.ChatID,
				Channel:  "telegram",
				UpdateID: c.Update.UpdateID,
			})
			c.Reply("Account linked.", nil)
			return nil
		}
	}
}
