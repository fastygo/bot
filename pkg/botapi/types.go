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
	MessageID int64     `json:"message_id"`
	Date      time.Time `json:"date"`
	Chat      Chat      `json:"chat"`
	From      *User     `json:"from,omitempty"`
	Text      string    `json:"text,omitempty"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message,omitempty"`
	Data    string   `json:"data,omitempty"`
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
	OutgoingAnswerCallbackKind OutgoingKind = "answer_callback_query"
	OutgoingEditMessageKind    OutgoingKind = "edit_message_text"
	OutgoingChatActionKind     OutgoingKind = "send_chat_action"
)

// ChatID keeps the Telegram-shaped target while remaining portable across adapters.
type ChatID int64

type OutgoingMessage struct {
	Kind            OutgoingKind `json:"kind,omitempty"`
	ChatID          ChatID       `json:"chat_id,omitempty"`
	MessageID       int64        `json:"message_id,omitempty"`
	Text            string       `json:"text,omitempty"`
	ReplyMarkup     *ReplyMarkup `json:"reply_markup,omitempty"`
	CallbackQueryID string       `json:"callback_query_id,omitempty"`
	ShowAlert       bool         `json:"show_alert,omitempty"`
	ChatAction      string       `json:"chat_action,omitempty"`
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
