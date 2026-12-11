// Package delivery is a channel-agnostic outbound envelope: one Message is
// built once and sent through Channel implementations (Telegram, Web Push, SSE)
// with graceful degradation.
package delivery

import (
	"context"

	"github.com/fastygo/bot/pkg/botapi"
)

type Name string

const (
	Telegram Name = "telegram"
	WebPush  Name = "webpush"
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
	Markup   *botapi.ReplyMarkup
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

func ToOutgoing(msg Message, chatID int64) []botapi.OutgoingMessage {
	if chatID == 0 {
		chatID = msg.ChatID
	}
	id := botapi.ChatID(chatID)
	if msg.Photo != nil {
		return []botapi.OutgoingMessage{botapi.SendPhoto(id, *msg.Photo, msg.Markup)}
	}
	if msg.Document != nil {
		return []botapi.OutgoingMessage{botapi.SendDocument(id, *msg.Document, msg.Markup)}
	}
	if msg.Video != nil {
		return []botapi.OutgoingMessage{botapi.SendVideo(id, *msg.Video, msg.Markup)}
	}
	out := botapi.SendMessage(id, msg.Text, msg.Markup)
	if msg.HTML {
		out.ParseMode = botapi.ParseModeHTML
	}
	return []botapi.OutgoingMessage{out}
}
