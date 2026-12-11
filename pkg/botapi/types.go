// Package botapi defines Telegram-shaped bot contracts without Telegram servers.
package botapi

import "time"

// Update mirrors a Bot API update envelope for adapters.
type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message,omitempty"`
	CallbackQuery *CallbackQuery `json:"callback_query,omitempty"`
	InlineQuery   *InlineQuery   `json:"inline_query,omitempty"`
}

type Message struct {
	MessageID int64       `json:"message_id"`
	Date      time.Time   `json:"date"`
	Chat      Chat        `json:"chat"`
	From      *User       `json:"from,omitempty"`
	Text      string      `json:"text,omitempty"`
	Caption   string      `json:"caption,omitempty"`
	Photo     []PhotoSize `json:"photo,omitempty"`
	Document  *Document   `json:"document,omitempty"`
	Video     *Video      `json:"video,omitempty"`
	Audio     *Audio      `json:"audio,omitempty"`
	Voice     *Voice      `json:"voice,omitempty"`
}

// PhotoSize identifies one available size of an incoming photo.
type PhotoSize struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id,omitempty"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// Document identifies an incoming file attachment.
type Document struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id,omitempty"`
	FileName     string `json:"file_name,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// Video identifies an incoming video attachment.
type Video struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id,omitempty"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Duration     int    `json:"duration"`
	MimeType     string `json:"mime_type,omitempty"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// Audio identifies an incoming audio attachment.
type Audio struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id,omitempty"`
	Duration     int    `json:"duration"`
	Performer    string `json:"performer,omitempty"`
	Title        string `json:"title,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// Voice identifies an incoming voice-message attachment.
type Voice struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id,omitempty"`
	Duration     int    `json:"duration"`
	MimeType     string `json:"mime_type,omitempty"`
	FileSize     int64  `json:"file_size,omitempty"`
}

type CallbackQuery struct {
	ID              string   `json:"id"`
	From            User     `json:"from"`
	Message         *Message `json:"message,omitempty"`
	InlineMessageID string   `json:"inline_message_id,omitempty"`
	Data            string   `json:"data,omitempty"`
}

// InlineQuery is reserved for the portable inline-query workflow.
type InlineQuery struct {
	ID       string `json:"id"`
	From     User   `json:"from"`
	Query    string `json:"query,omitempty"`
	Offset   string `json:"offset,omitempty"`
	ChatType string `json:"chat_type,omitempty"`
}

type Chat struct {
	ID    int64  `json:"id"`
	Type  string `json:"type"` // private | group | channel
	Title string `json:"title,omitempty"`
}

type User struct {
	ID           int64  `json:"id"`
	IsBot        bool   `json:"is_bot"`
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name,omitempty"`
	Username     string `json:"username,omitempty"`
	LanguageCode string `json:"language_code,omitempty"`
}

// Outgoing reply helpers (adapter renders these).

type ReplyMarkup struct {
	InlineKeyboard [][]InlineKeyboardButton `json:"inline_keyboard,omitempty"`
	Keyboard       [][]KeyboardButton       `json:"keyboard,omitempty"`
	ResizeKeyboard bool                     `json:"resize_keyboard,omitempty"`
	OneTime        bool                     `json:"one_time_keyboard,omitempty"`
}

type InlineKeyboardButton struct {
	Text         string      `json:"text"`
	CallbackData string      `json:"callback_data,omitempty"`
	URL          string      `json:"url,omitempty"`
	WebApp       *WebAppInfo `json:"web_app,omitempty"`
}

type WebAppInfo struct {
	URL string `json:"url"`
}

type KeyboardButton struct {
	Text   string      `json:"text"`
	WebApp *WebAppInfo `json:"web_app,omitempty"`
}

type OutgoingKind string

const (
	OutgoingMessageKind        OutgoingKind = "message"
	OutgoingPhotoKind          OutgoingKind = "photo"
	OutgoingDocumentKind       OutgoingKind = "document"
	OutgoingVideoKind          OutgoingKind = "video"
	OutgoingAnswerCallbackKind OutgoingKind = "answer_callback_query"
	OutgoingEditMessageKind    OutgoingKind = "edit_message_text"
	OutgoingChatActionKind     OutgoingKind = "send_chat_action"
)

// ParseMode values accepted by Telegram send/edit methods.
const (
	ParseModeHTML       = "HTML"
	ParseModeMarkdown   = "Markdown"
	ParseModeMarkdownV2 = "MarkdownV2"
)

// ChatID keeps the Telegram-shaped target while remaining portable across adapters.
type ChatID int64

type OutgoingMessage struct {
	Kind            OutgoingKind      `json:"kind,omitempty"`
	ChatID          ChatID            `json:"chat_id,omitempty"`
	MessageID       int64             `json:"message_id,omitempty"`
	InlineMessageID string            `json:"inline_message_id,omitempty"`
	Text            string            `json:"text,omitempty"`
	ParseMode       string            `json:"parse_mode,omitempty"`
	ReplyMarkup     *ReplyMarkup      `json:"reply_markup,omitempty"`
	CallbackQueryID string            `json:"callback_query_id,omitempty"`
	ShowAlert       bool              `json:"show_alert,omitempty"`
	ChatAction      string            `json:"chat_action,omitempty"`
	Photo           *OutgoingPhoto    `json:"photo,omitempty"`
	Document        *OutgoingDocument `json:"document,omitempty"`
	Video           *OutgoingVideo    `json:"video,omitempty"`
}

// OutgoingPhoto identifies a photo to send.
// Exactly one of FileID or URL should be supplied by a caller.
type OutgoingPhoto struct {
	FileID  string `json:"file_id,omitempty"`
	URL     string `json:"url,omitempty"`
	Caption string `json:"caption,omitempty"`
}

// OutgoingDocument identifies a document to send.
// Exactly one of FileID or URL should be supplied by a caller.
type OutgoingDocument struct {
	FileID  string `json:"file_id,omitempty"`
	URL     string `json:"url,omitempty"`
	Caption string `json:"caption,omitempty"`
}

// OutgoingVideo identifies a video to send.
// Exactly one of FileID or URL should be supplied by a caller.
type OutgoingVideo struct {
	FileID  string `json:"file_id,omitempty"`
	URL     string `json:"url,omitempty"`
	Caption string `json:"caption,omitempty"`
}

func SendMessage(chatID ChatID, text string, markup *ReplyMarkup) OutgoingMessage {
	return OutgoingMessage{
		Kind:        OutgoingMessageKind,
		ChatID:      chatID,
		Text:        text,
		ReplyMarkup: markup,
	}
}

func AnswerCallbackQuery(callbackQueryID, text string, showAlert bool) OutgoingMessage {
	return OutgoingMessage{
		Kind:            OutgoingAnswerCallbackKind,
		CallbackQueryID: callbackQueryID,
		Text:            text,
		ShowAlert:       showAlert,
	}
}

func EditMessageText(chatID ChatID, messageID int64, text string, markup *ReplyMarkup) OutgoingMessage {
	return OutgoingMessage{
		Kind:        OutgoingEditMessageKind,
		ChatID:      chatID,
		MessageID:   messageID,
		Text:        text,
		ReplyMarkup: markup,
	}
}

func SendChatAction(chatID ChatID, action string) OutgoingMessage {
	return OutgoingMessage{Kind: OutgoingChatActionKind, ChatID: chatID, ChatAction: action}
}

func SendPhoto(chatID ChatID, photo OutgoingPhoto, markup *ReplyMarkup) OutgoingMessage {
	p := photo
	return OutgoingMessage{
		Kind:        OutgoingPhotoKind,
		ChatID:      chatID,
		Text:        photo.Caption,
		ReplyMarkup: markup,
		Photo:       &p,
	}
}

func SendDocument(chatID ChatID, document OutgoingDocument, markup *ReplyMarkup) OutgoingMessage {
	d := document
	return OutgoingMessage{
		Kind:        OutgoingDocumentKind,
		ChatID:      chatID,
		Text:        document.Caption,
		ReplyMarkup: markup,
		Document:    &d,
	}
}

func SendVideo(chatID ChatID, video OutgoingVideo, markup *ReplyMarkup) OutgoingMessage {
	v := video
	return OutgoingMessage{
		Kind:        OutgoingVideoKind,
		ChatID:      chatID,
		Text:        video.Caption,
		ReplyMarkup: markup,
		Video:       &v,
	}
}

// EditInlineMessageText edits a message addressed by inline_message_id
// (inline mode, or callback_query_mode=inline since Bot API 10.5).
func EditInlineMessageText(inlineMessageID, text string, markup *ReplyMarkup) OutgoingMessage {
	return OutgoingMessage{
		Kind:            OutgoingEditMessageKind,
		InlineMessageID: inlineMessageID,
		Text:            text,
		ReplyMarkup:     markup,
	}
}
