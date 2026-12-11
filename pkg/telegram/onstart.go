package telegram

import (
	"context"
	"strconv"
	"time"

	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/events"
	"github.com/fastygo/bot/pkg/identity"
	"github.com/fastygo/bot/pkg/link"
)

// OnStartLink is engine middleware that consumes /start <token> and binds
// the Telegram user id to the internal id encoded in the token.
func OnStartLink(tokens *link.Tokens, store link.Store, em events.Emitter) engine.Middleware {
	return func(next engine.Handler) engine.Handler {
		return func(ctx context.Context, c *engine.Context) error {
			payload, isStart := link.StartPayload(c.Text)
			if !isStart || payload == "" || tokens == nil || c.From == nil {
				return next(ctx, c)
			}
			internal, err := tokens.Consume(payload, time.Now())
			if err != nil {
				return next(ctx, c)
			}
			if store != nil {
				if err := store.Link(internal, identity.ProviderTelegram, strconv.FormatInt(c.From.ID, 10)); err != nil {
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
