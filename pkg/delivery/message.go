// Package delivery is a channel-agnostic outbound envelope: one Message is
// built once and sent through Channel implementations (SSE here, Telegram in
// pkg/telegram) with graceful degradation.
//
// Web Push (VAPID, RFC 8291) is frozen: it is compiled only with the
// "webpush" build tag (go build -tags webpush) and is not wired anywhere by
// default.
package delivery

import (
	"context"

	"github.com/fastygo/bot/pkg/botapi"
)

// Name identifies a delivery channel.
type Name string

const (
	Telegram Name = "telegram"
	WebPush  Name = "webpush" // frozen; implementation needs -tags webpush
	SSE      Name = "sse"
)

// Capability flags a channel can satisfy.
type Capability int

const (
	CapText Capability = 1 << iota
	CapMarkup
	CapMedia
	CapHTML
)

// Message is the portable outbound envelope.
type Message struct {
	UserID   string
	ChatID   int64
	Text     string
	Title    string
	HTML     bool
	Markup   botapi.ReplyMarkup
	Photo    *botapi.OutgoingPhoto
	Document *botapi.OutgoingDocument
	Video    *botapi.OutgoingVideo
	Data     map[string]string
}

// Channel delivers a (possibly degraded) message to one user.
type Channel interface {
	Name() Name
	Capabilities() Capability
	Available(ctx context.Context, userID string) bool
	Send(ctx context.Context, userID string, msg Message) error
}

// Degrade drops features the destination cannot render.
func Degrade(msg Message, cap Capability) Message {
	out := msg
	if cap&CapMarkup == 0 {
		out.Markup = nil
	}
	if cap&CapMedia == 0 {
		if out.Photo != nil && out.Text == "" {
			out.Text = out.Photo.Caption
		}
		if out.Document != nil && out.Text == "" {
			out.Text = out.Document.Caption
		}
		if out.Video != nil && out.Text == "" {
			out.Text = out.Video.Caption
		}
		out.Photo, out.Document, out.Video = nil, nil, nil
	}
	if cap&CapHTML == 0 {
		out.HTML = false
	}
	if out.Text == "" && out.Title != "" {
		out.Text = out.Title
	}
	return out
}

// ToMethods maps a portable delivery envelope onto Bot API methods.
func ToMethods(msg Message, chatID int64) []botapi.Method {
	if chatID == 0 {
		chatID = msg.ChatID
	}
	id := botapi.NewChatID(chatID)
	parse := ""
	if msg.HTML {
		parse = botapi.ParseModeHTML
	}
	if msg.Photo != nil {
		caption := msg.Photo.Caption
		if caption == "" {
			caption = msg.Text
		}
		return []botapi.Method{&botapi.SendPhoto{
			ChatID:      id,
			Photo:       msg.Photo.InputFile(),
			Caption:     caption,
			ParseMode:   parse,
			ReplyMarkup: msg.Markup,
		}}
	}
	if msg.Document != nil {
		caption := msg.Document.Caption
		if caption == "" {
			caption = msg.Text
		}
		return []botapi.Method{&botapi.SendDocument{
			ChatID:      id,
			Document:    msg.Document.InputFile(),
			Caption:     caption,
			ParseMode:   parse,
			ReplyMarkup: msg.Markup,
		}}
	}
	if msg.Video != nil {
		caption := msg.Video.Caption
		if caption == "" {
			caption = msg.Text
		}
		return []botapi.Method{&botapi.SendVideo{
			ChatID:      id,
			Video:       msg.Video.InputFile(),
			Caption:     caption,
			ParseMode:   parse,
			ReplyMarkup: msg.Markup,
		}}
	}
	return []botapi.Method{&botapi.SendMessage{
		ChatID:      id,
		Text:        msg.Text,
		ParseMode:   parse,
		ReplyMarkup: msg.Markup,
	}}
}
