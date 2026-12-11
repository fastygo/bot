package telegram

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/events"
	"github.com/fastygo/bot/pkg/identity"
	"github.com/fastygo/bot/pkg/link"
)

// OnStartLink is engine middleware that redeems /start <token> (see
// link.Tokens) and binds the sender's Telegram user id to the internal user
// in the token. It replies "Account linked." and emits account.linked on em
// (may be nil). Other updates, bare /start and invalid, expired or reused
// tokens go to the next handler.
func OnStartLink(tokens *link.Tokens, em events.Emitter) engine.Middleware {
	return func(next engine.Handler) engine.Handler {
		return func(ctx context.Context, c *engine.Context) error {
			payload, isStart := engine.StartPayload(c.Text)
			if !isStart || payload == "" || tokens == nil || c.From == nil {
				return next(ctx, c)
			}
			internal, err := tokens.Redeem(payload, identity.ProviderTelegram, strconv.FormatInt(c.From.ID, 10), time.Now())
			if errors.Is(err, link.ErrToken) || errors.Is(err, link.ErrUsed) {
				return next(ctx, c)
			}
			if err != nil {
				return err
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
