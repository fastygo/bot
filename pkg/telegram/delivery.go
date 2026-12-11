package telegram

import (
	"context"
	"errors"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/delivery"
	"github.com/fastygo/bot/pkg/link"
)

// SenderFunc sends Bot API methods (implemented by Client.Send).
type SenderFunc func(ctx context.Context, methods []botapi.Method) error

// DeliveryChannel delivers via the Telegram Bot API.
type DeliveryChannel struct {
	SendTo   func(ctx context.Context, methods []botapi.Method) error
	Identity link.Store
	Active   func(chatID int64) bool
}

// Name implements delivery.Channel.
func (c *DeliveryChannel) Name() delivery.Name { return delivery.Telegram }

// Capabilities implements delivery.Channel.
func (c *DeliveryChannel) Capabilities() delivery.Capability {
	return delivery.CapText | delivery.CapMarkup | delivery.CapMedia | delivery.CapHTML
}

// Available reports whether userID has a linked, active Telegram chat.
func (c *DeliveryChannel) Available(ctx context.Context, userID string) bool {
	chatID, ok := c.chatID(userID)
	if !ok {
		return false
	}
	if c.Active != nil && !c.Active(chatID) {
		return false
	}
	return c.SendTo != nil
}

// Send delivers msg to the linked Telegram chat of userID.
func (c *DeliveryChannel) Send(ctx context.Context, userID string, msg delivery.Message) error {
	chatID, ok := c.chatID(userID)
	if !ok {
		return errors.New("telegram: identity unknown")
	}
	if c.SendTo == nil {
		return errors.New("telegram: sender is nil")
	}
	return c.SendTo(ctx, delivery.ToMethods(msg, chatID))
}

func (c *DeliveryChannel) chatID(userID string) (int64, bool) {
	if c.Identity == nil {
		return 0, false
	}
	id, ok, err := c.Identity.ByInternal(userID)
	return id, err == nil && ok
}

// ClientSend adapts Client.Send to DeliveryChannel.SendTo.
func ClientSend(c *Client) func(ctx context.Context, methods []botapi.Method) error {
	if c == nil {
		return nil
	}
	return c.Send
}

// InactiveActive reports whether a chat is still deliverable according to the
// reliability inactive store.
func InactiveActive(store interface{ IsInactive(int64) bool }) func(int64) bool {
	if store == nil {
		return func(int64) bool { return true }
	}
	return func(id int64) bool { return !store.IsInactive(id) }
}
