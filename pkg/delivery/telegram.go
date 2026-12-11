package delivery

import (
	"context"
	"errors"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/link"
)

// TelegramSender is implemented by telegram.Client.EnqueueBroadcast / ApplyOutgoing wrappers.
type TelegramSender interface {
	Send(ctx context.Context, msgs []botapi.OutgoingMessage) error
}

// TelegramChannel delivers via the Telegram Bot API.
type TelegramChannel struct {
	SendTo   TelegramSender
	Identity link.Store
	Active   func(chatID int64) bool
}

func (c *TelegramChannel) Name() Name { return Telegram }

func (c *TelegramChannel) Capabilities() Capability {
	return CapText | CapMarkup | CapMedia | CapHTML
}

func (c *TelegramChannel) Available(ctx context.Context, userID string) bool {
	chatID, ok := c.chatID(userID)
	if !ok {
		return false
	}
	if c.Active != nil && !c.Active(chatID) {
		return false
	}
	return c.SendTo != nil
}

func (c *TelegramChannel) Send(ctx context.Context, userID string, msg Message) error {
	chatID, ok := c.chatID(userID)
	if !ok {
		return errors.New("delivery: telegram identity unknown")
	}
	if c.SendTo == nil {
		return errors.New("delivery: telegram sender is nil")
	}
	return c.SendTo.Send(ctx, ToOutgoing(msg, chatID))
}

func (c *TelegramChannel) chatID(userID string) (int64, bool) {
	if c.Identity == nil {
		return 0, false
	}
	id, ok, err := c.Identity.ByInternal(userID)
	return id, err == nil && ok
}
