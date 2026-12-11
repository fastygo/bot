// Package botapi defines Telegram-shaped bot contracts without Telegram servers.
package botapi

import "time"

// Update mirrors a Bot API update envelope for adapters.
type Update struct {
	UpdateID           int64               `json:"update_id"`
	Message            *Message            `json:"message,omitempty"`
	CallbackQuery      *CallbackQuery      `json:"callback_query,omitempty"`
	InlineQuery        *InlineQuery        `json:"inline_query,omitempty"`
	ChosenInlineResult *ChosenInlineResult `json:"chosen_inline_result,omitempty"`
	MyChatMember       *ChatMemberUpdated  `json:"my_chat_member,omitempty"`
	ChatMember         *ChatMemberUpdated  `json:"chat_member,omitempty"`
}

// ChatMemberUpdated is a portable my_chat_member / chat_member payload.
type ChatMemberUpdated struct {
	Chat      Chat      `json:"chat"`
	From      User      `json:"from"`
	Date      time.Time `json:"date"`
	OldStatus string    `json:"old_status"`
	NewStatus string    `json:"new_status"`
	User      *User     `json:"user,omitempty"`
}

type Message struct {
	MessageID       int64           `json:"message_id"`
	Date            time.Time       `json:"date"`
	Chat            Chat            `json:"chat"`
	From            *User           `json:"from,omitempty"`
	Text            string          `json:"text,omitempty"`
	Caption         string          `json:"caption,omitempty"`
	Entities        []MessageEntity `json:"entities,omitempty"`
	CaptionEntities []MessageEntity `json:"caption_entities,omitempty"`
	Photo           []PhotoSize     `json:"photo,omitempty"`
	Document        *Document       `json:"document,omitempty"`
	Video           *Video          `json:"video,omitempty"`
	Audio           *Audio          `json:"audio,omitempty"`
	Voice           *Voice          `json:"voice,omitempty"`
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
	ChatInstance    string   `json:"chat_instance,omitempty"`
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

// ChosenInlineResult is sent when a user selects an inline query result.
type ChosenInlineResult struct {
	ResultID        string `json:"result_id"`
	From            User   `json:"from"`
	InlineMessageID string `json:"inline_message_id,omitempty"`
	Query           string `json:"query,omitempty"`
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

// MessageEntity is a Bot API message entity (UTF-16 offsets).
type MessageEntity struct {
	Type          string `json:"type"`
	Offset        int    `json:"offset"`
	Length        int    `json:"length"`
	URL           string `json:"url,omitempty"`
	User          *User  `json:"user,omitempty"`
	Language      string `json:"language,omitempty"`
	CustomEmojiID string `json:"custom_emoji_id,omitempty"`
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

const (
	MenuButtonCommands = "commands"
	MenuButtonWebApp   = "web_app"
	MenuButtonDefault  = "default"
)

// MenuButton is a portable setChatMenuButton payload.
type MenuButton struct {
	Type   string      `json:"type"`
	Text   string      `json:"text,omitempty"`
	WebApp *WebAppInfo `json:"web_app,omitempty"`
}

// WebAppInlineButton is an inline keyboard button that opens a Mini App.
func WebAppInlineButton(text, url string) InlineKeyboardButton {
	return InlineKeyboardButton{Text: text, WebApp: &WebAppInfo{URL: url}}
}

// WebAppKeyboardButton is a reply-keyboard button that opens a Mini App.
func WebAppKeyboardButton(text, url string) KeyboardButton {
	return KeyboardButton{Text: text, WebApp: &WebAppInfo{URL: url}}
}

// MenuButtonWebAppValue builds a MenuButtonWebApp for setChatMenuButton.
func MenuButtonWebAppValue(text, url string) MenuButton {
	return MenuButton{Type: MenuButtonWebApp, Text: text, WebApp: &WebAppInfo{URL: url}}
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
	OutgoingAnswerInlineKind   OutgoingKind = "answer_inline_query"
)

// ChatID keeps the Telegram-shaped target while remaining portable across adapters.
type ChatID int64

type OutgoingMessage struct {
	Kind            OutgoingKind        `json:"kind,omitempty"`
	ChatID          ChatID              `json:"chat_id,omitempty"`
	MessageID       int64               `json:"message_id,omitempty"`
	InlineMessageID string              `json:"inline_message_id,omitempty"`
	Text            string              `json:"text,omitempty"`
	ParseMode       string              `json:"parse_mode,omitempty"`
	Entities        []MessageEntity     `json:"entities,omitempty"`
	CaptionEntities []MessageEntity     `json:"caption_entities,omitempty"`
	ReplyMarkup     *ReplyMarkup        `json:"reply_markup,omitempty"`
	CallbackQueryID string              `json:"callback_query_id,omitempty"`
	ShowAlert       bool                `json:"show_alert,omitempty"`
	ChatAction      string              `json:"chat_action,omitempty"`
	Photo           *OutgoingPhoto      `json:"photo,omitempty"`
	Document        *OutgoingDocument   `json:"document,omitempty"`
	Video           *OutgoingVideo      `json:"video,omitempty"`
	InlineQueryID   string              `json:"inline_query_id,omitempty"`
	InlineResults   []InlineQueryResult `json:"inline_results,omitempty"`
	CacheTime       int                 `json:"cache_time,omitempty"`
	DisableCache    bool                `json:"disable_cache,omitempty"`
	IsPersonal      bool                `json:"is_personal,omitempty"`
	NextOffset      string              `json:"next_offset,omitempty"`
}

// OutgoingPhoto identifies a photo prepared for transport mapping.
// Exactly one of FileID, URL, or Data should be supplied by a caller.
type OutgoingPhoto struct {
	FileID   string `json:"file_id,omitempty"`
	URL      string `json:"url,omitempty"`
	Filename string `json:"filename,omitempty"`
	Data     []byte `json:"-"`
	Caption  string `json:"caption,omitempty"`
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

// InlineQueryResult is a portable inline result. Type is a Bot API result type
// such as article, photo, video, document, or the cached_* variants.
type InlineQueryResult struct {
	Type         string       `json:"type"`
	ID           string       `json:"id"`
	Title        string       `json:"title,omitempty"`
	Description  string       `json:"description,omitempty"`
	URL          string       `json:"url,omitempty"`
	ThumbnailURL string       `json:"thumbnail_url,omitempty"`
	PhotoURL     string       `json:"photo_url,omitempty"`
	VideoURL     string       `json:"video_url,omitempty"`
	DocumentURL  string       `json:"document_url,omitempty"`
	MimeType     string       `json:"mime_type,omitempty"`
	FileID       string       `json:"file_id,omitempty"`
	Caption      string       `json:"caption,omitempty"`
	ParseMode    string       `json:"parse_mode,omitempty"`
	MessageText  string       `json:"message_text,omitempty"`
	ReplyMarkup  *ReplyMarkup `json:"reply_markup,omitempty"`
}

// WebhookConfig is sent to setWebhook.
type WebhookConfig struct {
	URL                string   `json:"url"`
	SecretToken        string   `json:"secret_token,omitempty"`
	AllowedUpdates     []string `json:"allowed_updates,omitempty"`
	DropPendingUpdates bool     `json:"drop_pending_updates,omitempty"`
	MaxConnections     int      `json:"max_connections,omitempty"`
	IPAddress          string   `json:"ip_address,omitempty"`
}

// WebhookInfo is the portable getWebhookInfo result.
type WebhookInfo struct {
	URL                  string   `json:"url"`
	HasCustomCertificate bool     `json:"has_custom_certificate"`
	PendingUpdateCount   int      `json:"pending_update_count"`
	IPAddress            string   `json:"ip_address,omitempty"`
	LastErrorDate        int      `json:"last_error_date,omitempty"`
	LastErrorMessage     string   `json:"last_error_message,omitempty"`
	MaxConnections       int      `json:"max_connections,omitempty"`
	AllowedUpdates       []string `json:"allowed_updates,omitempty"`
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

// EditInlineMessageText edits a message addressed by inline_message_id.
func EditInlineMessageText(inlineMessageID, text string, markup *ReplyMarkup) OutgoingMessage {
	return OutgoingMessage{
		Kind:            OutgoingEditMessageKind,
		InlineMessageID: inlineMessageID,
		Text:            text,
		ReplyMarkup:     markup,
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
		ReplyMarkup: markup,
		Photo:       &p,
		Text:        photo.Caption,
	}
}

func SendDocument(chatID ChatID, document OutgoingDocument, markup *ReplyMarkup) OutgoingMessage {
	d := document
	return OutgoingMessage{
		Kind:        OutgoingDocumentKind,
		ChatID:      chatID,
		ReplyMarkup: markup,
		Document:    &d,
		Text:        document.Caption,
	}
}

func SendVideo(chatID ChatID, video OutgoingVideo, markup *ReplyMarkup) OutgoingMessage {
	v := video
	return OutgoingMessage{
		Kind:        OutgoingVideoKind,
		ChatID:      chatID,
		ReplyMarkup: markup,
		Video:       &v,
		Text:        video.Caption,
	}
}

func AnswerInlineQuery(inlineQueryID string, results []InlineQueryResult) OutgoingMessage {
	return OutgoingMessage{
		Kind:          OutgoingAnswerInlineKind,
		InlineQueryID: inlineQueryID,
		InlineResults: results,
	}
}

// InlineArticle builds a common article inline result.
func InlineArticle(id, title, messageText string) InlineQueryResult {
	return InlineQueryResult{
		Type:        "article",
		ID:          id,
		Title:       title,
		MessageText: messageText,
	}
}

// InlinePhotoURL builds a photo inline result from an HTTP URL.
func InlinePhotoURL(id, photoURL, thumbnailURL string) InlineQueryResult {
	return InlineQueryResult{
		Type:         "photo",
		ID:           id,
		PhotoURL:     photoURL,
		ThumbnailURL: thumbnailURL,
	}
}

// InlineCachedPhoto builds a photo inline result from a Telegram file_id.
func InlineCachedPhoto(id, fileID string) InlineQueryResult {
	return InlineQueryResult{
		Type:   "photo",
		ID:     id,
		FileID: fileID,
	}
}
