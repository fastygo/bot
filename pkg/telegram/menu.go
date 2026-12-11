package telegram

import (
	"context"

	"github.com/fastygo/bot/pkg/botapi"
	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// SetChatMenuButton sets the chat menu button, typically MenuButtonWebApp.
func (c *Client) SetChatMenuButton(ctx context.Context, chatID int64, button botapi.MenuButton) error {
	return setChatMenuButton(ctx, c.bot, chatID, button)
}

func setChatMenuButton(ctx context.Context, bot *tgbot.Bot, chatID int64, button botapi.MenuButton) error {
	params := &tgbot.SetChatMenuButtonParams{MenuButton: mapMenuButton(button)}
	if chatID != 0 {
		params.ChatID = chatID
	}
	return callAPI(ctx, func() error {
		_, err := bot.SetChatMenuButton(ctx, params)
		return err
	})
}

func mapMenuButton(button botapi.MenuButton) models.InputMenuButton {
	switch button.Type {
	case botapi.MenuButtonWebApp:
		url := ""
		if button.WebApp != nil {
			url = button.WebApp.URL
		}
		return &models.MenuButtonWebApp{
			Type:   models.MenuButtonTypeWebApp,
			Text:   button.Text,
			WebApp: models.WebAppInfo{URL: url},
		}
	case botapi.MenuButtonCommands:
		return &models.MenuButtonCommands{Type: models.MenuButtonTypeCommands}
	default:
		return &models.MenuButtonDefault{Type: models.MenuButtonTypeDefault}
	}
}
