package botapi

import (
	"encoding/json"
	"fmt"
)

// OutgoingKind is the deprecated portable-reply discriminator.
// New code should use Method types (SendMessage, EditMessageText, …).
type OutgoingKind string

const (
	OutgoingMessageKind        OutgoingKind = "message"
	OutgoingPhotoKind          OutgoingKind = "photo"
	OutgoingDocumentKind       OutgoingKind = "document"
	OutgoingVideoKind          OutgoingKind = "video"
	OutgoingAnswerCallbackKind OutgoingKind = "answer_callback_query"
	OutgoingEditMessageKind    OutgoingKind = "edit_message_text"
	OutgoingChatActionKind     OutgoingKind = "send_chat_action"
	OutgoingAnswerInlineKind   OutgoingKind = "answer_inline_query"
	OutgoingDeleteKind         OutgoingKind = "delete_message"
)

// OutgoingMessage is a compatibility shim for pre-Bot-API-method callers.
// Prefer Method values. Convert with ToMethod / OutgoingFromMethod.
type OutgoingMessage struct {
	Kind            OutgoingKind      `json:"kind,omitempty"`
	ChatID          int64             `json:"chat_id,omitempty"`
	MessageID       int64             `json:"message_id,omitempty"`
	InlineMessageID string            `json:"inline_message_id,omitempty"`
	Text            string            `json:"text,omitempty"`
	ParseMode       string            `json:"parse_mode,omitempty"`
	Entities        []MessageEntity   `json:"entities,omitempty"`
	CaptionEntities []MessageEntity   `json:"caption_entities,omitempty"`
	ReplyMarkup     *LegacyMarkup     `json:"reply_markup,omitempty"`
	CallbackQueryID string            `json:"callback_query_id,omitempty"`
	ShowAlert       bool              `json:"show_alert,omitempty"`
	ChatAction      string            `json:"chat_action,omitempty"`
	Photo           *OutgoingPhoto    `json:"photo,omitempty"`
	Document        *OutgoingDocument `json:"document,omitempty"`
	Video           *OutgoingVideo    `json:"video,omitempty"`
	InlineQueryID   string            `json:"inline_query_id,omitempty"`
	InlineResults   []InlineResult    `json:"inline_results,omitempty"`
	CacheTime       int               `json:"cache_time,omitempty"`
	DisableCache    bool              `json:"disable_cache,omitempty"`
	IsPersonal      bool              `json:"is_personal,omitempty"`
	NextOffset      string            `json:"next_offset,omitempty"`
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

func (LegacyMarkup) replyMarkup() {}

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
			Selective:       m.Selective,
		}
	}
	return nil
}

// LegacyFromMarkup flattens a typed ReplyMarkup into the shim struct.
func LegacyFromMarkup(m ReplyMarkup) *LegacyMarkup {
	if m == nil {
		return nil
	}
	switch v := m.(type) {
	case *LegacyMarkup:
		return v
	case LegacyMarkup:
		cp := v
		return &cp
	case *InlineKeyboardMarkup:
		return &LegacyMarkup{InlineKeyboard: v.InlineKeyboard}
	case InlineKeyboardMarkup:
		return &LegacyMarkup{InlineKeyboard: v.InlineKeyboard}
	case *ReplyKeyboardMarkup:
		return &LegacyMarkup{
			Keyboard:       v.Keyboard,
			ResizeKeyboard: v.ResizeKeyboard,
			OneTime:        v.OneTimeKeyboard,
			Selective:      v.Selective,
		}
	case ReplyKeyboardMarkup:
		return &LegacyMarkup{
			Keyboard:       v.Keyboard,
			ResizeKeyboard: v.ResizeKeyboard,
			OneTime:        v.OneTimeKeyboard,
			Selective:      v.Selective,
		}
	case *ReplyKeyboardRemove:
		return &LegacyMarkup{RemoveKeyboard: true, Selective: v.Selective}
	case ReplyKeyboardRemove:
		return &LegacyMarkup{RemoveKeyboard: true, Selective: v.Selective}
	case *ForceReply:
		return &LegacyMarkup{ForceReply: true, Selective: v.Selective}
	case ForceReply:
		return &LegacyMarkup{ForceReply: true, Selective: v.Selective}
	default:
		return nil
	}
}

// OutgoingPhoto identifies a photo prepared for a transport mapping.
type OutgoingPhoto struct {
	FileID   string `json:"file_id,omitempty"`
	URL      string `json:"url,omitempty"`
	Filename string `json:"filename,omitempty"`
	Data     []byte `json:"-"`
	Caption  string `json:"caption,omitempty"`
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

// OutgoingDocument identifies a document prepared for transport mapping.
type OutgoingDocument struct {
	FileID   string `json:"file_id,omitempty"`
	URL      string `json:"url,omitempty"`
	Filename string `json:"filename,omitempty"`
	Data     []byte `json:"-"`
	Caption  string `json:"caption,omitempty"`
}

// OutgoingVideo identifies a video prepared for transport mapping.
type OutgoingVideo struct {
	FileID   string `json:"file_id,omitempty"`
	URL      string `json:"url,omitempty"`
	Filename string `json:"filename,omitempty"`
	Data     []byte `json:"-"`
	Caption  string `json:"caption,omitempty"`
}

// InlineResult is the pre-10.5 portable inline result used by OutgoingMessage.
// New code should construct InlineQueryResultArticle (and siblings).
type InlineResult struct {
	Type         string        `json:"type"`
	ID           string        `json:"id"`
	Title        string        `json:"title,omitempty"`
	Description  string        `json:"description,omitempty"`
	URL          string        `json:"url,omitempty"`
	ThumbnailURL string        `json:"thumbnail_url,omitempty"`
	PhotoURL     string        `json:"photo_url,omitempty"`
	VideoURL     string        `json:"video_url,omitempty"`
	DocumentURL  string        `json:"document_url,omitempty"`
	MimeType     string        `json:"mime_type,omitempty"`
	FileID       string        `json:"file_id,omitempty"`
	Caption      string        `json:"caption,omitempty"`
	ParseMode    string        `json:"parse_mode,omitempty"`
	MessageText  string        `json:"message_text,omitempty"`
	ReplyMarkup  *LegacyMarkup `json:"reply_markup,omitempty"`
}

func (InlineResult) inlineQueryResult() {}

// InlineArticle builds a common article inline result.
func InlineArticle(id, title, messageText string) InlineResult {
	return InlineResult{Type: "article", ID: id, Title: title, MessageText: messageText}
}

// InlinePhotoURL builds a photo inline result from an HTTP URL.
func InlinePhotoURL(id, photoURL, thumbnailURL string) InlineResult {
	return InlineResult{Type: "photo", ID: id, PhotoURL: photoURL, ThumbnailURL: thumbnailURL}
}

// InlineCachedPhoto builds a photo inline result from a Telegram file_id.
func InlineCachedPhoto(id, fileID string) InlineResult {
	return InlineResult{Type: "photo", ID: id, FileID: fileID}
}

// OutgoingText is the shim constructor formerly named SendMessage.
func OutgoingText(chatID int64, text string, markup *LegacyMarkup) OutgoingMessage {
	return OutgoingMessage{Kind: OutgoingMessageKind, ChatID: chatID, Text: text, ReplyMarkup: markup}
}

// OutgoingCallback is the shim constructor formerly named AnswerCallbackQuery.
func OutgoingCallback(callbackQueryID, text string, showAlert bool) OutgoingMessage {
	return OutgoingMessage{Kind: OutgoingAnswerCallbackKind, CallbackQueryID: callbackQueryID, Text: text, ShowAlert: showAlert}
}

// OutgoingEdit is the shim constructor formerly named EditMessageText.
func OutgoingEdit(chatID int64, messageID int64, text string, markup *LegacyMarkup) OutgoingMessage {
	return OutgoingMessage{Kind: OutgoingEditMessageKind, ChatID: chatID, MessageID: messageID, Text: text, ReplyMarkup: markup}
}

// OutgoingEditInline is the shim constructor formerly named EditInlineMessageText.
func OutgoingEditInline(inlineMessageID, text string, markup *LegacyMarkup) OutgoingMessage {
	return OutgoingMessage{Kind: OutgoingEditMessageKind, InlineMessageID: inlineMessageID, Text: text, ReplyMarkup: markup}
}

// OutgoingAction is the shim constructor formerly named SendChatAction.
func OutgoingAction(chatID int64, action string) OutgoingMessage {
	return OutgoingMessage{Kind: OutgoingChatActionKind, ChatID: chatID, ChatAction: action}
}

// OutgoingSendPhoto is the shim constructor formerly named SendPhoto.
func OutgoingSendPhoto(chatID int64, photo OutgoingPhoto, markup *LegacyMarkup) OutgoingMessage {
	p := photo
	return OutgoingMessage{Kind: OutgoingPhotoKind, ChatID: chatID, ReplyMarkup: markup, Photo: &p, Text: photo.Caption}
}

// OutgoingSendDocument is the shim constructor formerly named SendDocument.
func OutgoingSendDocument(chatID int64, document OutgoingDocument, markup *LegacyMarkup) OutgoingMessage {
	d := document
	return OutgoingMessage{Kind: OutgoingDocumentKind, ChatID: chatID, ReplyMarkup: markup, Document: &d, Text: document.Caption}
}

// OutgoingSendVideo is the shim constructor formerly named SendVideo.
func OutgoingSendVideo(chatID int64, video OutgoingVideo, markup *LegacyMarkup) OutgoingMessage {
	v := video
	return OutgoingMessage{Kind: OutgoingVideoKind, ChatID: chatID, ReplyMarkup: markup, Video: &v, Text: video.Caption}
}

// OutgoingInline is the shim constructor formerly named AnswerInlineQuery.
func OutgoingInline(inlineQueryID string, results []InlineResult) OutgoingMessage {
	return OutgoingMessage{Kind: OutgoingAnswerInlineKind, InlineQueryID: inlineQueryID, InlineResults: results}
}

func documentRef(d *OutgoingDocument) string {
	if d == nil {
		return ""
	}
	if d.FileID != "" {
		return d.FileID
	}
	return d.URL
}

func videoRef(v *OutgoingVideo) string {
	if v == nil {
		return ""
	}
	if v.FileID != "" {
		return v.FileID
	}
	return v.URL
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
			ParseMode:   o.ParseMode,
			Entities:    o.Entities,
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
			ChatID:          NewChatID(o.ChatID),
			Photo:           photo,
			Caption:         caption,
			ParseMode:       o.ParseMode,
			CaptionEntities: o.CaptionEntities,
			ReplyMarkup:     markup,
		}, nil
	case OutgoingDocumentKind:
		caption := o.Text
		ref := ""
		if o.Document != nil {
			ref = documentRef(o.Document)
			if o.Document.Caption != "" {
				caption = o.Document.Caption
			}
		}
		return &SendDocument{
			ChatID:          NewChatID(o.ChatID),
			Document:        ref,
			Caption:         caption,
			ParseMode:       o.ParseMode,
			CaptionEntities: o.CaptionEntities,
			ReplyMarkup:     markup,
		}, nil
	case OutgoingVideoKind:
		caption := o.Text
		ref := ""
		if o.Video != nil {
			ref = videoRef(o.Video)
			if o.Video.Caption != "" {
				caption = o.Video.Caption
			}
		}
		return &SendVideo{
			ChatID:          NewChatID(o.ChatID),
			Video:           ref,
			Caption:         caption,
			ParseMode:       o.ParseMode,
			CaptionEntities: o.CaptionEntities,
			ReplyMarkup:     markup,
		}, nil
	case OutgoingAnswerCallbackKind:
		return &AnswerCallbackQuery{
			CallbackQueryID: o.CallbackQueryID,
			Text:            o.Text,
			ShowAlert:       o.ShowAlert,
		}, nil
	case OutgoingEditMessageKind:
		return &EditMessageText{
			ChatID:          NewChatID(o.ChatID),
			MessageID:       o.MessageID,
			InlineMessageID: o.InlineMessageID,
			Text:            o.Text,
			ParseMode:       o.ParseMode,
			Entities:        o.Entities,
			ReplyMarkup:     markup,
		}, nil
	case OutgoingChatActionKind:
		return &SendChatAction{
			ChatID: NewChatID(o.ChatID),
			Action: o.ChatAction,
		}, nil
	case OutgoingAnswerInlineKind:
		raw, err := json.Marshal(o.InlineResults)
		if err != nil {
			return nil, err
		}
		return &AnswerInlineQuery{
			InlineQueryID: o.InlineQueryID,
			Results:       raw,
			CacheTime:     o.CacheTime,
			IsPersonal:    o.IsPersonal,
			NextOffset:    o.NextOffset,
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

// OutgoingFromMethod maps a Bot API Method onto the compatibility shim.
func OutgoingFromMethod(m Method) (OutgoingMessage, error) {
	if m == nil {
		return OutgoingMessage{}, fmt.Errorf("botapi: nil method")
	}
	switch v := m.(type) {
	case *SendMessage:
		return OutgoingMessage{
			Kind:        OutgoingMessageKind,
			ChatID:      v.ChatID.Int64(),
			Text:        v.Text,
			ParseMode:   v.ParseMode,
			Entities:    v.Entities,
			ReplyMarkup: LegacyFromMarkup(v.ReplyMarkup),
		}, nil
	case *SendPhoto:
		return OutgoingMessage{
			Kind:            OutgoingPhotoKind,
			ChatID:          v.ChatID.Int64(),
			Text:            v.Caption,
			ParseMode:       v.ParseMode,
			CaptionEntities: v.CaptionEntities,
			ReplyMarkup:     LegacyFromMarkup(v.ReplyMarkup),
			Photo:           &OutgoingPhoto{FileID: v.Photo, Caption: v.Caption},
		}, nil
	case *SendDocument:
		return OutgoingMessage{
			Kind:            OutgoingDocumentKind,
			ChatID:          v.ChatID.Int64(),
			Text:            v.Caption,
			ParseMode:       v.ParseMode,
			CaptionEntities: v.CaptionEntities,
			ReplyMarkup:     LegacyFromMarkup(v.ReplyMarkup),
			Document:        &OutgoingDocument{FileID: v.Document, Caption: v.Caption},
		}, nil
	case *SendVideo:
		return OutgoingMessage{
			Kind:            OutgoingVideoKind,
			ChatID:          v.ChatID.Int64(),
			Text:            v.Caption,
			ParseMode:       v.ParseMode,
			CaptionEntities: v.CaptionEntities,
			ReplyMarkup:     LegacyFromMarkup(v.ReplyMarkup),
			Video:           &OutgoingVideo{FileID: v.Video, Caption: v.Caption},
		}, nil
	case *AnswerCallbackQuery:
		return OutgoingMessage{
			Kind:            OutgoingAnswerCallbackKind,
			CallbackQueryID: v.CallbackQueryID,
			Text:            v.Text,
			ShowAlert:       v.ShowAlert,
		}, nil
	case *EditMessageText:
		return OutgoingMessage{
			Kind:            OutgoingEditMessageKind,
			ChatID:          v.ChatID.Int64(),
			MessageID:       v.MessageID,
			InlineMessageID: v.InlineMessageID,
			Text:            v.Text,
			ParseMode:       v.ParseMode,
			Entities:        v.Entities,
			ReplyMarkup:     LegacyFromMarkup(v.ReplyMarkup),
		}, nil
	case *SendChatAction:
		return OutgoingMessage{
			Kind:       OutgoingChatActionKind,
			ChatID:     v.ChatID.Int64(),
			ChatAction: v.Action,
		}, nil
	case *AnswerInlineQuery:
		var results []InlineResult
		if len(v.Results) > 0 {
			_ = json.Unmarshal(v.Results, &results)
		}
		return OutgoingMessage{
			Kind:          OutgoingAnswerInlineKind,
			InlineQueryID: v.InlineQueryID,
			InlineResults: results,
			CacheTime:     v.CacheTime,
			IsPersonal:    v.IsPersonal,
			NextOffset:    v.NextOffset,
		}, nil
	case *DeleteMessage:
		return OutgoingMessage{
			Kind:      OutgoingDeleteKind,
			ChatID:    v.ChatID.Int64(),
			MessageID: v.MessageID,
		}, nil
	default:
		return OutgoingMessage{}, fmt.Errorf("botapi: unsupported method %q", m.MethodName())
	}
}

// OutgoingFromMethods converts a slice of Bot API methods to the shim type.
func OutgoingFromMethods(methods []Method) ([]OutgoingMessage, error) {
	out := make([]OutgoingMessage, 0, len(methods))
	for i, m := range methods {
		o, err := OutgoingFromMethod(m)
		if err != nil {
			return nil, fmt.Errorf("botapi: method[%d]: %w", i, err)
		}
		out = append(out, o)
	}
	return out, nil
}
