// Package telegram maps the go-telegram transport to the portable bot engine.
package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	coreadapter "github.com/fastygo/bot/pkg/adapter"
	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/syncgate"
	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// MapUpdate converts a Telegram update without exposing transport types to the engine.
func MapUpdate(update *models.Update) botapi.Update {
	if update == nil {
		return botapi.Update{}
	}
	out := botapi.Update{UpdateID: update.ID, Message: mapMessage(update.Message)}
	if query := update.CallbackQuery; query != nil {
		out.CallbackQuery = &botapi.CallbackQuery{
			ID:      query.ID,
			From:    mapUser(query.From),
			Data:    query.Data,
			Message: mapMaybeInaccessibleMessage(query.Message),
		}
	}
	if query := update.InlineQuery; query != nil {
		out.InlineQuery = &botapi.InlineQuery{
			ID:       query.ID,
			From:     mapUserOrZero(query.From),
			Query:    query.Query,
			Offset:   query.Offset,
			ChatType: query.ChatType,
		}
	}
	return out
}

func mapUserOrZero(user *models.User) botapi.User {
	if user == nil {
		return botapi.User{}
	}
	return mapUser(*user)
}

func mapMessage(message *models.Message) *botapi.Message {
	if message == nil {
		return nil
	}
	return &botapi.Message{
		MessageID: int64(message.ID),
		Date:      time.Unix(int64(message.Date), 0),
		Chat:      mapChat(message.Chat),
		From:      mapUserPtr(message.From),
		Text:      message.Text,
	}
}

func mapMaybeInaccessibleMessage(message models.MaybeInaccessibleMessage) *botapi.Message {
	if message.Message == nil {
		return nil
	}
	return mapMessage(message.Message)
}

func mapChat(chat models.Chat) botapi.Chat {
	return botapi.Chat{ID: chat.ID, Type: string(chat.Type), Title: chat.Title}
}

func mapUserPtr(user *models.User) *botapi.User {
	if user == nil {
		return nil
	}
	mapped := mapUser(*user)
	return &mapped
}

func mapUser(user models.User) botapi.User {
	return botapi.User{
		ID:           user.ID,
		IsBot:        user.IsBot,
		FirstName:    user.FirstName,
		LastName:     user.LastName,
		Username:     user.Username,
		LanguageCode: user.LanguageCode,
	}
}

// ApplyOutgoing performs the corresponding Telegram API calls for portable replies.
func ApplyOutgoing(ctx context.Context, bot *tgbot.Bot, outgoing []botapi.OutgoingMessage) error {
	for _, out := range outgoing {
		kind := out.Kind
		if kind == "" {
			kind = botapi.OutgoingMessageKind
		}
		switch kind {
		case botapi.OutgoingMessageKind:
			if _, err := bot.SendMessage(ctx, &tgbot.SendMessageParams{
				ChatID:      int64(out.ChatID),
				Text:        out.Text,
				ReplyMarkup: mapReplyMarkup(out.ReplyMarkup),
			}); err != nil {
				return err
			}
		case botapi.OutgoingAnswerCallbackKind:
			if _, err := bot.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{
				CallbackQueryID: out.CallbackQueryID,
				Text:            out.Text,
				ShowAlert:       out.ShowAlert,
			}); err != nil {
				return err
			}
		case botapi.OutgoingEditMessageKind:
			if _, err := bot.EditMessageText(ctx, &tgbot.EditMessageTextParams{
				ChatID:      int64(out.ChatID),
				MessageID:   int(out.MessageID),
				Text:        out.Text,
				ReplyMarkup: mapReplyMarkup(out.ReplyMarkup),
			}); err != nil {
				return err
			}
		case botapi.OutgoingChatActionKind:
			if _, err := bot.SendChatAction(ctx, &tgbot.SendChatActionParams{
				ChatID: int64(out.ChatID),
				Action: models.ChatAction(out.ChatAction),
			}); err != nil {
				return err
			}
		default:
			return fmt.Errorf("telegram: unsupported outgoing kind %q", kind)
		}
	}
	return nil
}

func mapReplyMarkup(markup *botapi.ReplyMarkup) models.ReplyMarkup {
	if markup == nil {
		return nil
	}
	if len(markup.InlineKeyboard) > 0 {
		rows := make([][]models.InlineKeyboardButton, len(markup.InlineKeyboard))
		for i, row := range markup.InlineKeyboard {
			rows[i] = make([]models.InlineKeyboardButton, len(row))
			for j, button := range row {
				rows[i][j] = models.InlineKeyboardButton{
					Text:         button.Text,
					CallbackData: button.CallbackData,
					URL:          button.URL,
				}
				if button.WebApp != nil {
					rows[i][j].WebApp = &models.WebAppInfo{URL: button.WebApp.URL}
				}
			}
		}
		return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
	}
	if len(markup.Keyboard) > 0 {
		rows := make([][]models.KeyboardButton, len(markup.Keyboard))
		for i, row := range markup.Keyboard {
			rows[i] = make([]models.KeyboardButton, len(row))
			for j, button := range row {
				rows[i][j] = models.KeyboardButton{Text: button.Text}
				if button.WebApp != nil {
					rows[i][j].WebApp = &models.WebAppInfo{URL: button.WebApp.URL}
				}
			}
		}
		return &models.ReplyKeyboardMarkup{
			Keyboard:        rows,
			ResizeKeyboard:  markup.ResizeKeyboard,
			OneTimeKeyboard: markup.OneTime,
		}
	}
	return nil
}

// Transport applies the sync-before-session boundary before invoking the engine.
type Transport struct {
	gate    *syncgate.Gate
	engine  *engine.Bot
	adapter *coreadapter.TelegramAdapter
}

func New(gate *syncgate.Gate, engineBot *engine.Bot) *Transport {
	return &Transport{gate: gate, engine: engineBot, adapter: coreadapter.NewTelegram()}
}

func (t *Transport) Process(ctx context.Context, bot *tgbot.Bot, update *models.Update) error {
	replies, err := t.adapter.HandleUpdate(ctx, t.engine, t.gate, MapUpdate(update))
	if err != nil {
		return err
	}
	return ApplyOutgoing(ctx, bot, replies)
}

func (t *Transport) handler(ctx context.Context, bot *tgbot.Bot, update *models.Update) {
	if err := t.Process(ctx, bot, update); err != nil {
		slog.Error("telegram update", "error", err, "update_id", update.ID)
	}
}

func newBot(token string, transport *Transport) (*tgbot.Bot, error) {
	return tgbot.New(token,
		tgbot.WithNotAsyncHandlers(),
		tgbot.WithDefaultHandler(transport.handler),
	)
}

// RunPolling starts Telegram long polling and returns when ctx is canceled.
func RunPolling(ctx context.Context, token string, gate *syncgate.Gate, engineBot *engine.Bot) error {
	transport := New(gate, engineBot)
	bot, err := newBot(token, transport)
	if err != nil {
		return err
	}
	bot.Start(ctx)
	return nil
}

// WebhookHandler creates a Telegram webhook handler backed by the shared engine.
func WebhookHandler(token string, gate *syncgate.Gate, engineBot *engine.Bot) (http.Handler, error) {
	bot, err := newBot(token, New(gate, engineBot))
	if err != nil {
		return nil, err
	}
	return bot.WebhookHandler(), nil
}
