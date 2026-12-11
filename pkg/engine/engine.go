package engine

import (
	"context"

	"github.com/fastygo/bot/pkg/botapi"
)

// Handler processes one update.
type Handler func(ctx context.Context, c *Context) error

// Middleware wraps handlers.
type Middleware func(next Handler) Handler

// Context is the per-update bot context (grammY / telegraf shaped).
type Context struct {
	Update          botapi.Update
	ChatID          int64
	From            *botapi.User
	Text            string
	Data            string // callback data
	InlineMessageID string // set when the callback targets an inline message

	replies []botapi.OutgoingMessage
}

func NewContext(u botapi.Update) *Context {
	c := &Context{Update: u}
	if u.Message != nil {
		c.ChatID = u.Message.Chat.ID
		c.From = u.Message.From
		c.Text = u.Message.Text
		if c.Text == "" {
			c.Text = u.Message.Caption
		}
	}
	if u.CallbackQuery != nil {
		c.From = &u.CallbackQuery.From
		c.Data = u.CallbackQuery.Data
		c.InlineMessageID = u.CallbackQuery.InlineMessageID
		if u.CallbackQuery.Message != nil {
			c.ChatID = u.CallbackQuery.Message.Chat.ID
		}
	}
	return c
}

func (c *Context) Reply(text string, markup *botapi.ReplyMarkup) {
	c.replies = append(c.replies, botapi.SendMessage(botapi.ChatID(c.ChatID), text, markup))
}

// AnswerCallback queues answerCallbackQuery for the current callback, if any.
func (c *Context) AnswerCallback(text string, showAlert bool) {
	if c == nil || c.Update.CallbackQuery == nil {
		return
	}
	c.replies = append(c.replies, botapi.AnswerCallbackQuery(c.Update.CallbackQuery.ID, text, showAlert))
}

// EditMessage queues editMessageText for the callback's chat message or, when
// only inline_message_id is present (Bot API 10.5 callback_query_mode=inline),
// edits that inline message.
func (c *Context) EditMessage(text string, markup *botapi.ReplyMarkup) {
	if c == nil {
		return
	}
	if c.InlineMessageID != "" && (c.Update.CallbackQuery == nil || c.Update.CallbackQuery.Message == nil) {
		c.replies = append(c.replies, botapi.EditInlineMessageText(c.InlineMessageID, text, markup))
		return
	}
	var messageID int64
	if c.Update.CallbackQuery != nil && c.Update.CallbackQuery.Message != nil {
		messageID = c.Update.CallbackQuery.Message.MessageID
	} else if c.Update.Message != nil {
		messageID = c.Update.Message.MessageID
	}
	c.replies = append(c.replies, botapi.EditMessageText(botapi.ChatID(c.ChatID), messageID, text, markup))
}

func (c *Context) Replies() []botapi.OutgoingMessage {
	out := make([]botapi.OutgoingMessage, len(c.replies))
	copy(out, c.replies)
	return out
}

// Bot is a small middleware stack over handlers.
type Bot struct {
	middlewares []Middleware
	handler     Handler
}

func New(handler Handler, mw ...Middleware) *Bot {
	return &Bot{handler: handler, middlewares: mw}
}

func (b *Bot) Handle(ctx context.Context, u botapi.Update) ([]botapi.OutgoingMessage, error) {
	c := NewContext(u)
	h := b.handler
	for i := len(b.middlewares) - 1; i >= 0; i-- {
		h = b.middlewares[i](h)
	}
	if err := h(ctx, c); err != nil {
		return nil, err
	}
	return c.Replies(), nil
}
