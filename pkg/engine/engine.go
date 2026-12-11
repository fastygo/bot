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
	Query           string // inline query text
	InlineMessageID string
	InlineQueryID   string

	out []botapi.Method
}

// NewContext returns a handler context for u.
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
	if u.EditedMessage != nil && c.ChatID == 0 {
		c.ChatID = u.EditedMessage.Chat.ID
		c.MessageID = u.EditedMessage.MessageID
		c.From = u.EditedMessage.From
		c.Text = u.EditedMessage.Text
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
		c.Query = u.InlineQuery.Query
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

// Reply queues a sendMessage. markup may be nil.
func (c *Context) Reply(text string, markup botapi.ReplyMarkup) {
	c.out = append(c.out, &botapi.SendMessage{
		ChatID:      botapi.NewChatID(c.ChatID),
		Text:        text,
		ReplyMarkup: markup,
	})
}

// ReplyHTML sends a text reply with HTML parse_mode. Dynamic fragments must be
// passed through botapi.EscapeHTML first.
func (c *Context) ReplyHTML(text string, markup botapi.ReplyMarkup) {
	c.out = append(c.out, &botapi.SendMessage{
		ChatID:      botapi.NewChatID(c.ChatID),
		Text:        text,
		ParseMode:   botapi.ParseModeHTML,
		ReplyMarkup: markup,
	})
}

// ReplyMarkdownV2 sends a text reply with MarkdownV2 parse_mode. Dynamic
// fragments must be passed through botapi.EscapeMarkdownV2 first.
func (c *Context) ReplyMarkdownV2(text string, markup botapi.ReplyMarkup) {
	c.out = append(c.out, &botapi.SendMessage{
		ChatID:      botapi.NewChatID(c.ChatID),
		Text:        text,
		ParseMode:   botapi.ParseModeMarkdownV2,
		ReplyMarkup: markup,
	})
}

// EditText edits the current message. Inline callbacks with only
// inline_message_id are edited via that id; chat messages use ChatID+MessageID.
func (c *Context) EditText(text string, markup botapi.ReplyMarkup) {
	c.out = append(c.out, &botapi.EditMessageText{
		ChatID:          botapi.NewChatID(c.ChatID),
		MessageID:       c.MessageID,
		InlineMessageID: c.InlineMessageID,
		Text:            text,
		ReplyMarkup:     markup,
	})
}

// AnswerCallback queues answerCallbackQuery.
func (c *Context) AnswerCallback(text string, showAlert bool) {
	id := ""
	if c.Update.CallbackQuery != nil {
		id = c.Update.CallbackQuery.ID
	}
	if id == "" {
		return
	}
	c.out = append(c.out, &botapi.AnswerCallbackQuery{
		CallbackQueryID: id,
		Text:            text,
		ShowAlert:       showAlert,
	})
}

// EditMessage queues editMessageText against the callback message or last known id.
func (c *Context) EditMessage(text string, markup botapi.ReplyMarkup) {
	messageID := c.MessageID
	if messageID == 0 {
		if c.Update.CallbackQuery != nil && c.Update.CallbackQuery.Message != nil {
			messageID = c.Update.CallbackQuery.Message.MessageID
		} else if c.Update.Message != nil {
			messageID = c.Update.Message.MessageID
		} else if c.UpdatedEdited() {
			messageID = c.Update.EditedMessage.MessageID
		}
	}
	c.out = append(c.out, &botapi.EditMessageText{
		ChatID:          botapi.NewChatID(c.ChatID),
		MessageID:       messageID,
		InlineMessageID: c.InlineMessageID,
		Text:            text,
		ReplyMarkup:     markup,
	})
}

// UpdatedEdited reports whether the update is an edited_message.
func (c *Context) UpdatedEdited() bool { return c.Update.EditedMessage != nil }

// SendChatAction queues sendChatAction.
func (c *Context) SendChatAction(action string) {
	c.out = append(c.out, &botapi.SendChatAction{
		ChatID: botapi.NewChatID(c.ChatID),
		Action: action,
	})
}

// SendPhoto queues sendPhoto (file_id, URL, or raw bytes on photo).
func (c *Context) SendPhoto(photo botapi.OutgoingPhoto, markup botapi.ReplyMarkup) {
	c.out = append(c.out, &botapi.SendPhoto{
		ChatID:      botapi.NewChatID(c.ChatID),
		Photo:       photo.InputFile(),
		Caption:     photo.Caption,
		ReplyMarkup: markup,
	})
}

// AnswerInline queues answerInlineQuery.
func (c *Context) AnswerInline(results []botapi.InlineQueryResult) {
	raw, err := botapi.MarshalInlineResults(results...)
	if err != nil {
		return
	}
	c.out = append(c.out, &botapi.AnswerInlineQuery{
		InlineQueryID: c.InlineQueryID,
		Results:       raw,
	})
}

// Do queues an arbitrary Bot API method.
func (c *Context) Do(m botapi.Method) {
	if m != nil {
		c.out = append(c.out, m)
	}
}

// Methods returns a copy of queued Bot API methods.
func (c *Context) Methods() []botapi.Method {
	out := make([]botapi.Method, len(c.out))
	copy(out, c.out)
	return out
}

// Bot is a small middleware stack over handlers.
type Bot struct {
	middlewares []Middleware
	handler     Handler
}

// New returns a Bot that runs handler behind the middlewares mw.
func New(handler Handler, mw ...Middleware) *Bot {
	return &Bot{handler: handler, middlewares: mw}
}

// Handle runs u through the middleware stack and returns the queued methods.
func (b *Bot) Handle(ctx context.Context, u botapi.Update) ([]botapi.Method, error) {
	c := NewContext(u)
	h := b.handler
	if h == nil {
		h = func(context.Context, *Context) error { return nil }
	}
	for i := len(b.middlewares) - 1; i >= 0; i-- {
		h = b.middlewares[i](h)
	}
	if err := h(ctx, c); err != nil {
		return nil, err
	}
	return c.Methods(), nil
}
