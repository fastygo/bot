package botapi

import "fmt"

// OutgoingKind is the deprecated portable-reply discriminator.
// New code should use Method types (SendMessage, EditMessageText, …).
type OutgoingKind string

const (
	OutgoingMessageKind        OutgoingKind = "message"
	OutgoingPhotoKind          OutgoingKind = "photo"
	OutgoingAnswerCallbackKind OutgoingKind = "answer_callback_query"
	OutgoingEditMessageKind    OutgoingKind = "edit_message_text"
	OutgoingChatActionKind     OutgoingKind = "send_chat_action"
	OutgoingDocumentKind       OutgoingKind = "document"
	OutgoingVideoKind          OutgoingKind = "video"
	OutgoingDeleteKind         OutgoingKind = "delete_message"
)

// OutgoingMessage is a compatibility shim for pre-Bot-API-method callers.
// Prefer Method values. Convert with ToMethod.
//
// The mixed ReplyMarkup fields (InlineKeyboard + Keyboard on one struct) are
// preserved only so existing JSON/config can still be decoded; ToMethod
// picks inline keyboard if present, otherwise a reply keyboard.
type OutgoingMessage struct {
	Kind            OutgoingKind   `json:"kind,omitempty"`
	ChatID          int64          `json:"chat_id,omitempty"`
	MessageID       int64          `json:"message_id,omitempty"`
	Text            string         `json:"text,omitempty"`
	ReplyMarkup     *LegacyMarkup  `json:"reply_markup,omitempty"`
	CallbackQueryID string         `json:"callback_query_id,omitempty"`
	ShowAlert       bool           `json:"show_alert,omitempty"`
	ChatAction      string         `json:"chat_action,omitempty"`
	Photo           *OutgoingPhoto `json:"photo,omitempty"`
	Document        string         `json:"document,omitempty"`
	Video           string         `json:"video,omitempty"`
}

// LegacyMarkup is the old mixed inline/reply keyboard object.
// Do not use in new code; construct InlineKeyboardMarkup or ReplyKeyboardMarkup.
type LegacyMarkup struct {
	InlineKeyboard [][]InlineKeyboardButton `json:"inline_keyboard,omitempty"`
	Keyboard       [][]KeyboardButton       `json:"keyboard,omitempty"`
	ResizeKeyboard bool                     `json:"resize_keyboard,omitempty"`
	OneTime        bool                     `json:"one_time_keyboard,omitempty"`
	RemoveKeyboard bool                     `json:"remove_keyboard,omitempty"`
	ForceReply     bool                     `json:"force_reply,omitempty"`
	Selective      bool                     `json:"selective,omitempty"`
}

// AsReplyMarkup converts mixed legacy markup into a Bot API ReplyMarkup.
func (m *LegacyMarkup) AsReplyMarkup() ReplyMarkup {
	if m == nil {
		return nil
	}
	if m.RemoveKeyboard {
		return &ReplyKeyboardRemove{RemoveKeyboard: true, Selective: m.Selective}
	}
	if m.ForceReply {
		return &ForceReply{ForceReply: true, Selective: m.Selective}
	}
	if len(m.InlineKeyboard) > 0 {
		return &InlineKeyboardMarkup{InlineKeyboard: m.InlineKeyboard}
	}
	if len(m.Keyboard) > 0 {
		return &ReplyKeyboardMarkup{
			Keyboard:        m.Keyboard,
			ResizeKeyboard:  m.ResizeKeyboard,
			OneTimeKeyboard: m.OneTime,
		}
	}
	return nil
}

// OutgoingPhoto identifies a photo prepared for a transport mapping.
type OutgoingPhoto struct {
	FileID  string `json:"file_id,omitempty"`
	URL     string `json:"url,omitempty"`
	Caption string `json:"caption,omitempty"`
}

func (p *OutgoingPhoto) fileRef() string {
	if p == nil {
		return ""
	}
	if p.FileID != "" {
		return p.FileID
	}
	return p.URL
}

// ToMethod maps a deprecated OutgoingMessage onto a Bot API Method.
func (o OutgoingMessage) ToMethod() (Method, error) {
	kind := o.Kind
	if kind == "" {
		kind = OutgoingMessageKind
	}
	markup := o.ReplyMarkup.AsReplyMarkup()
	switch kind {
	case OutgoingMessageKind:
		return &SendMessage{
			ChatID:      NewChatID(o.ChatID),
			Text:        o.Text,
			ReplyMarkup: markup,
		}, nil
	case OutgoingPhotoKind:
		caption := o.Text
		photo := ""
		if o.Photo != nil {
			photo = o.Photo.fileRef()
			if o.Photo.Caption != "" {
				caption = o.Photo.Caption
			}
		}
		return &SendPhoto{
			ChatID:      NewChatID(o.ChatID),
			Photo:       photo,
			Caption:     caption,
			ReplyMarkup: markup,
		}, nil
	case OutgoingDocumentKind:
		return &SendDocument{
			ChatID:      NewChatID(o.ChatID),
			Document:    o.Document,
			Caption:     o.Text,
			ReplyMarkup: markup,
		}, nil
	case OutgoingVideoKind:
		return &SendVideo{
			ChatID:      NewChatID(o.ChatID),
			Video:       o.Video,
			Caption:     o.Text,
			ReplyMarkup: markup,
		}, nil
	case OutgoingAnswerCallbackKind:
		return &AnswerCallbackQuery{
			CallbackQueryID: o.CallbackQueryID,
			Text:            o.Text,
			ShowAlert:       o.ShowAlert,
		}, nil
	case OutgoingEditMessageKind:
		return &EditMessageText{
			ChatID:      NewChatID(o.ChatID),
			MessageID:   o.MessageID,
			Text:        o.Text,
			ReplyMarkup: markup,
		}, nil
	case OutgoingChatActionKind:
		return &SendChatAction{
			ChatID: NewChatID(o.ChatID),
			Action: o.ChatAction,
		}, nil
	case OutgoingDeleteKind:
		return &DeleteMessage{
			ChatID:    NewChatID(o.ChatID),
			MessageID: o.MessageID,
		}, nil
	default:
		return nil, fmt.Errorf("botapi: unsupported outgoing kind %q", kind)
	}
}

// MethodsFromOutgoing converts a slice of compatibility replies.
func MethodsFromOutgoing(outgoing []OutgoingMessage) ([]Method, error) {
	out := make([]Method, 0, len(outgoing))
	for i, o := range outgoing {
		m, err := o.ToMethod()
		if err != nil {
			return nil, fmt.Errorf("botapi: outgoing[%d]: %w", i, err)
		}
		out = append(out, m)
	}
	return out, nil
}
