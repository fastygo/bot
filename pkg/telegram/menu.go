package telegram

import (
	"context"

	"github.com/fastygo/bot/pkg/botapi"
)

// SetChatMenuButton sets the chat menu button, typically MenuButtonWebApp.
func (c *Client) SetChatMenuButton(ctx context.Context, chatID int64, button botapi.MenuButton) error {
	m := &botapi.SetChatMenuButton{MenuButton: &button}
	if chatID != 0 {
		m.ChatID = botapi.NewChatID(chatID)
	}
	_, err := c.Do(ctx, m)
	return err
}
