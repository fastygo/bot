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
	Update botapi.Update
	ChatID int64
	From   *botapi.User
	Text   string
	Data   string // callback data

	replies []botapi.OutgoingMessage
}

func NewContext(u botapi.Update) *Context {
	c := &Context{Update: u}
	if u.Message != nil {
		c.ChatID = u.Message.Chat.ID
		c.From = u.Message.From
		c.Text = u.Message.Text
	}
	if u.CallbackQuery != nil {
		c.From = &u.CallbackQuery.From
		c.Data = u.CallbackQuery.Data
		if u.CallbackQuery.Message != nil {
			c.ChatID = u.CallbackQuery.Message.Chat.ID
		}
	}
	return c
}

func (c *Context) Reply(text string, markup *botapi.ReplyMarkup) {
	c.replies = append(c.replies, botapi.OutgoingMessage{
		ChatID:      c.ChatID,
		Text:        text,
		ReplyMarkup: markup,
	})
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
