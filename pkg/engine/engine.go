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
	MessageID       int64
	From            *botapi.User
	Text            string
	Data            string // callback data
	InlineMessageID string
	InlineQueryID   string

	replies []botapi.OutgoingMessage
}

func NewContext(u botapi.Update) *Context {
	c := &Context{Update: u}
	if u.Message != nil {
		c.ChatID = u.Message.Chat.ID
		c.MessageID = u.Message.MessageID
		c.From = u.Message.From
		c.Text = u.Message.Text
		if c.Text == "" {
			c.Text = u.Message.Caption
		}
	}
	if u.CallbackQuery != nil {
		from := u.CallbackQuery.From
		c.From = &from
		c.Data = u.CallbackQuery.Data
		c.InlineMessageID = u.CallbackQuery.InlineMessageID
		if u.CallbackQuery.Message != nil {
			c.ChatID = u.CallbackQuery.Message.Chat.ID
			c.MessageID = u.CallbackQuery.Message.MessageID
		}
	}
	if u.InlineQuery != nil {
		from := u.InlineQuery.From
		c.From = &from
		c.Text = u.InlineQuery.Query
		c.InlineQueryID = u.InlineQuery.ID
	}
	if u.ChosenInlineResult != nil {
		from := u.ChosenInlineResult.From
		c.From = &from
		c.Text = u.ChosenInlineResult.Query
		if u.ChosenInlineResult.InlineMessageID != "" {
			c.InlineMessageID = u.ChosenInlineResult.InlineMessageID
		}
	}
	if u.MyChatMember != nil {
		c.ChatID = u.MyChatMember.Chat.ID
		from := u.MyChatMember.From
		c.From = &from
	}
	if u.ChatMember != nil {
		c.ChatID = u.ChatMember.Chat.ID
		from := u.ChatMember.From
		c.From = &from
	}
	return c
}

func (c *Context) Reply(text string, markup *botapi.ReplyMarkup) {
	c.replies = append(c.replies, botapi.SendMessage(botapi.ChatID(c.ChatID), text, markup))
}

// ReplyHTML sends a text reply with HTML parse_mode. Dynamic fragments must be
// passed through botapi.EscapeHTML first.
func (c *Context) ReplyHTML(text string, markup *botapi.ReplyMarkup) {
	msg := botapi.SendMessage(botapi.ChatID(c.ChatID), text, markup)
	msg.ParseMode = botapi.ParseModeHTML
	c.replies = append(c.replies, msg)
}

// ReplyMarkdownV2 sends a text reply with MarkdownV2 parse_mode. Dynamic
// fragments must be passed through botapi.EscapeMarkdownV2 first.
func (c *Context) ReplyMarkdownV2(text string, markup *botapi.ReplyMarkup) {
	msg := botapi.SendMessage(botapi.ChatID(c.ChatID), text, markup)
	msg.ParseMode = botapi.ParseModeMarkdownV2
	c.replies = append(c.replies, msg)
}

// EditText edits the current message. Inline callbacks with only
// inline_message_id are edited via that id; chat messages use ChatID+MessageID.
func (c *Context) EditText(text string, markup *botapi.ReplyMarkup) {
	if c.InlineMessageID != "" {
		c.replies = append(c.replies, botapi.EditInlineMessageText(c.InlineMessageID, text, markup))
		return
	}
	c.replies = append(c.replies, botapi.EditMessageText(botapi.ChatID(c.ChatID), c.MessageID, text, markup))
}

func (c *Context) AnswerCallback(text string, showAlert bool) {
	id := ""
	if c.Update.CallbackQuery != nil {
		id = c.Update.CallbackQuery.ID
	}
	c.replies = append(c.replies, botapi.AnswerCallbackQuery(id, text, showAlert))
}

func (c *Context) SendPhoto(photo botapi.OutgoingPhoto, markup *botapi.ReplyMarkup) {
	c.replies = append(c.replies, botapi.SendPhoto(botapi.ChatID(c.ChatID), photo, markup))
}

func (c *Context) AnswerInline(results []botapi.InlineQueryResult) {
	c.replies = append(c.replies, botapi.AnswerInlineQuery(c.InlineQueryID, results))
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
