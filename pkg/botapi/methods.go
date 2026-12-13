package botapi

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Method is an outgoing Bot API method. MethodName is the path segment
// (sendMessage, getUpdates, …). The struct itself marshals to the JSON
// body with exact Bot API field names.
type Method interface {
	MethodName() string
}

// GetUpdates https://core.telegram.org/bots/api#getupdates
type GetUpdates struct {
	Offset         int64    `json:"offset,omitempty"`
	Limit          int      `json:"limit,omitempty"`
	Timeout        int      `json:"timeout,omitempty"`
	AllowedUpdates []string `json:"allowed_updates,omitempty"`
}

// MethodName implements Method.
func (*GetUpdates) MethodName() string { return "getUpdates" }

// SetWebhook https://core.telegram.org/bots/api#setwebhook
type SetWebhook struct {
	URL                string   `json:"url"`
	IPAddress          string   `json:"ip_address,omitempty"`
	MaxConnections     int      `json:"max_connections,omitempty"`
	AllowedUpdates     []string `json:"allowed_updates,omitempty"`
	DropPendingUpdates bool     `json:"drop_pending_updates,omitempty"`
	SecretToken        string   `json:"secret_token,omitempty"`
}

// MethodName implements Method.
func (*SetWebhook) MethodName() string { return "setWebhook" }

// DeleteWebhook https://core.telegram.org/bots/api#deletewebhook
type DeleteWebhook struct {
	DropPendingUpdates bool `json:"drop_pending_updates,omitempty"`
}

// MethodName implements Method.
func (*DeleteWebhook) MethodName() string { return "deleteWebhook" }

// GetWebhookInfo https://core.telegram.org/bots/api#getwebhookinfo
type GetWebhookInfo struct{}

// MethodName implements Method.
func (*GetWebhookInfo) MethodName() string { return "getWebhookInfo" }

// GetMe https://core.telegram.org/bots/api#getme
type GetMe struct{}

// MethodName implements Method.
func (*GetMe) MethodName() string { return "getMe" }

// SendMessage https://core.telegram.org/bots/api#sendmessage
type SendMessage struct {
	BusinessConnectionID string              `json:"business_connection_id,omitempty"`
	ChatID               ChatID              `json:"chat_id"`
	MessageThreadID      int64               `json:"message_thread_id,omitempty"`
	Text                 string              `json:"text"`
	ParseMode            string              `json:"parse_mode,omitempty"`
	Entities             []MessageEntity     `json:"entities,omitempty"`
	LinkPreviewOptions   *LinkPreviewOptions `json:"link_preview_options,omitempty"`
	DisableNotification  bool                `json:"disable_notification,omitempty"`
	ProtectContent       bool                `json:"protect_content,omitempty"`
	MessageEffectID      string              `json:"message_effect_id,omitempty"`
	ReplyParameters      *ReplyParameters    `json:"reply_parameters,omitempty"`
	ReplyMarkup          ReplyMarkup         `json:"reply_markup,omitempty"`
}

// MethodName implements Method.
func (*SendMessage) MethodName() string { return "sendMessage" }

// UnmarshalJSON implements json.Unmarshaler.
func (s *SendMessage) UnmarshalJSON(data []byte) error {
	aux := struct {
		BusinessConnectionID string              `json:"business_connection_id"`
		ChatID               ChatID              `json:"chat_id"`
		MessageThreadID      int64               `json:"message_thread_id"`
		Text                 string              `json:"text"`
		ParseMode            string              `json:"parse_mode"`
		Entities             []MessageEntity     `json:"entities"`
		LinkPreviewOptions   *LinkPreviewOptions `json:"link_preview_options"`
		DisableNotification  bool                `json:"disable_notification"`
		ProtectContent       bool                `json:"protect_content"`
		MessageEffectID      string              `json:"message_effect_id"`
		ReplyParameters      *ReplyParameters    `json:"reply_parameters"`
		ReplyMarkup          json.RawMessage     `json:"reply_markup"`
	}{}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	s.BusinessConnectionID = aux.BusinessConnectionID
	s.ChatID = aux.ChatID
	s.MessageThreadID = aux.MessageThreadID
	s.Text = aux.Text
	s.ParseMode = aux.ParseMode
	s.Entities = aux.Entities
	s.LinkPreviewOptions = aux.LinkPreviewOptions
	s.DisableNotification = aux.DisableNotification
	s.ProtectContent = aux.ProtectContent
	s.MessageEffectID = aux.MessageEffectID
	s.ReplyParameters = aux.ReplyParameters
	m, err := unmarshalMarkupField(aux.ReplyMarkup)
	s.ReplyMarkup = m
	return err
}

// EditMessageText https://core.telegram.org/bots/api#editmessagetext
type EditMessageText struct {
	BusinessConnectionID string              `json:"business_connection_id,omitempty"`
	ChatID               ChatID              `json:"chat_id,omitzero"`
	MessageID            int64               `json:"message_id,omitempty"`
	InlineMessageID      string              `json:"inline_message_id,omitempty"`
	Text                 string              `json:"text"`
	ParseMode            string              `json:"parse_mode,omitempty"`
	Entities             []MessageEntity     `json:"entities,omitempty"`
	LinkPreviewOptions   *LinkPreviewOptions `json:"link_preview_options,omitempty"`
	ReplyMarkup          ReplyMarkup         `json:"reply_markup,omitempty"`
}

// MethodName implements Method.
func (*EditMessageText) MethodName() string { return "editMessageText" }

// UnmarshalJSON implements json.Unmarshaler.
func (s *EditMessageText) UnmarshalJSON(data []byte) error {
	aux := struct {
		BusinessConnectionID string              `json:"business_connection_id"`
		ChatID               ChatID              `json:"chat_id"`
		MessageID            int64               `json:"message_id"`
		InlineMessageID      string              `json:"inline_message_id"`
		Text                 string              `json:"text"`
		ParseMode            string              `json:"parse_mode"`
		Entities             []MessageEntity     `json:"entities"`
		LinkPreviewOptions   *LinkPreviewOptions `json:"link_preview_options"`
		ReplyMarkup          json.RawMessage     `json:"reply_markup"`
	}{}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	s.BusinessConnectionID = aux.BusinessConnectionID
	s.ChatID = aux.ChatID
	s.MessageID = aux.MessageID
	s.InlineMessageID = aux.InlineMessageID
	s.Text = aux.Text
	s.ParseMode = aux.ParseMode
	s.Entities = aux.Entities
	s.LinkPreviewOptions = aux.LinkPreviewOptions
	m, err := unmarshalMarkupField(aux.ReplyMarkup)
	s.ReplyMarkup = m
	return err
}

// EditMessageReplyMarkup https://core.telegram.org/bots/api#editmessagereplymarkup
type EditMessageReplyMarkup struct {
	BusinessConnectionID string      `json:"business_connection_id,omitempty"`
	ChatID               ChatID      `json:"chat_id,omitzero"`
	MessageID            int64       `json:"message_id,omitempty"`
	InlineMessageID      string      `json:"inline_message_id,omitempty"`
	ReplyMarkup          ReplyMarkup `json:"reply_markup,omitempty"`
}

// MethodName implements Method.
func (*EditMessageReplyMarkup) MethodName() string { return "editMessageReplyMarkup" }

// UnmarshalJSON implements json.Unmarshaler.
func (s *EditMessageReplyMarkup) UnmarshalJSON(data []byte) error {
	aux := struct {
		BusinessConnectionID string          `json:"business_connection_id"`
		ChatID               ChatID          `json:"chat_id"`
		MessageID            int64           `json:"message_id"`
		InlineMessageID      string          `json:"inline_message_id"`
		ReplyMarkup          json.RawMessage `json:"reply_markup"`
	}{}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	s.BusinessConnectionID = aux.BusinessConnectionID
	s.ChatID = aux.ChatID
	s.MessageID = aux.MessageID
	s.InlineMessageID = aux.InlineMessageID
	m, err := unmarshalMarkupField(aux.ReplyMarkup)
	s.ReplyMarkup = m
	return err
}

// AnswerCallbackQuery https://core.telegram.org/bots/api#answercallbackquery
type AnswerCallbackQuery struct {
	CallbackQueryID string `json:"callback_query_id"`
	Text            string `json:"text,omitempty"`
	ShowAlert       bool   `json:"show_alert,omitempty"`
	URL             string `json:"url,omitempty"`
	CacheTime       int    `json:"cache_time,omitempty"`
}

// MethodName implements Method.
func (*AnswerCallbackQuery) MethodName() string { return "answerCallbackQuery" }

// AnswerInlineQuery https://core.telegram.org/bots/api#answerinlinequery
type AnswerInlineQuery struct {
	InlineQueryID string                    `json:"inline_query_id"`
	Results       json.RawMessage           `json:"results"`
	CacheTime     int                       `json:"cache_time,omitempty"`
	IsPersonal    bool                      `json:"is_personal,omitempty"`
	NextOffset    string                    `json:"next_offset,omitempty"`
	Button        *InlineQueryResultsButton `json:"button,omitempty"`
}

// MarshalInlineResults encodes InlineQueryResult values as a Bot API results array.
func MarshalInlineResults(results ...InlineQueryResult) (json.RawMessage, error) {
	return json.Marshal(results)
}

// MethodName implements Method.
func (*AnswerInlineQuery) MethodName() string { return "answerInlineQuery" }

// InlineQueryResult is a Bot API InlineQueryResult* object.
type InlineQueryResult interface {
	inlineQueryResult()
}

// InlineQueryResultArticle https://core.telegram.org/bots/api#inlinequeryresultarticle
type InlineQueryResultArticle struct {
	Type                string                  `json:"type"`
	ID                  string                  `json:"id"`
	Title               string                  `json:"title"`
	InputMessageContent InputTextMessageContent `json:"input_message_content"`
	ReplyMarkup         *InlineKeyboardMarkup   `json:"reply_markup,omitempty"`
	URL                 string                  `json:"url,omitempty"`
	Description         string                  `json:"description,omitempty"`
	ThumbnailURL        string                  `json:"thumbnail_url,omitempty"`
}

func (InlineQueryResultArticle) inlineQueryResult() {}

// InputTextMessageContent https://core.telegram.org/bots/api#inputtextmessagecontent
type InputTextMessageContent struct {
	MessageText        string              `json:"message_text"`
	ParseMode          string              `json:"parse_mode,omitempty"`
	Entities           []MessageEntity     `json:"entities,omitempty"`
	LinkPreviewOptions *LinkPreviewOptions `json:"link_preview_options,omitempty"`
}

// InlineQueryResultsButton https://core.telegram.org/bots/api#inlinequeryresultsbutton
type InlineQueryResultsButton struct {
	Text           string      `json:"text"`
	WebApp         *WebAppInfo `json:"web_app,omitempty"`
	StartParameter string      `json:"start_parameter,omitempty"`
}

// SendPhoto https://core.telegram.org/bots/api#sendphoto
type SendPhoto struct {
	ChatID              ChatID           `json:"chat_id"`
	Photo               InputFile        `json:"photo"`
	Caption             string           `json:"caption,omitempty"`
	ParseMode           string           `json:"parse_mode,omitempty"`
	CaptionEntities     []MessageEntity  `json:"caption_entities,omitempty"`
	DisableNotification bool             `json:"disable_notification,omitempty"`
	ProtectContent      bool             `json:"protect_content,omitempty"`
	ReplyParameters     *ReplyParameters `json:"reply_parameters,omitempty"`
	ReplyMarkup         ReplyMarkup      `json:"reply_markup,omitempty"`
}

// MethodName implements Method.
func (*SendPhoto) MethodName() string { return "sendPhoto" }

// UnmarshalJSON implements json.Unmarshaler.
func (s *SendPhoto) UnmarshalJSON(data []byte) error {
	aux := struct {
		ChatID              ChatID           `json:"chat_id"`
		Photo               InputFile        `json:"photo"`
		Caption             string           `json:"caption"`
		ParseMode           string           `json:"parse_mode"`
		CaptionEntities     []MessageEntity  `json:"caption_entities"`
		DisableNotification bool             `json:"disable_notification"`
		ProtectContent      bool             `json:"protect_content"`
		ReplyParameters     *ReplyParameters `json:"reply_parameters"`
		ReplyMarkup         json.RawMessage  `json:"reply_markup"`
	}{}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	s.ChatID = aux.ChatID
	s.Photo = aux.Photo
	s.Caption = aux.Caption
	s.ParseMode = aux.ParseMode
	s.CaptionEntities = aux.CaptionEntities
	s.DisableNotification = aux.DisableNotification
	s.ProtectContent = aux.ProtectContent
	s.ReplyParameters = aux.ReplyParameters
	m, err := unmarshalMarkupField(aux.ReplyMarkup)
	s.ReplyMarkup = m
	return err
}

// SendDocument https://core.telegram.org/bots/api#senddocument
type SendDocument struct {
	ChatID              ChatID           `json:"chat_id"`
	Document            InputFile        `json:"document"`
	Caption             string           `json:"caption,omitempty"`
	ParseMode           string           `json:"parse_mode,omitempty"`
	CaptionEntities     []MessageEntity  `json:"caption_entities,omitempty"`
	DisableNotification bool             `json:"disable_notification,omitempty"`
	ProtectContent      bool             `json:"protect_content,omitempty"`
	ReplyParameters     *ReplyParameters `json:"reply_parameters,omitempty"`
	ReplyMarkup         ReplyMarkup      `json:"reply_markup,omitempty"`
}

// MethodName implements Method.
func (*SendDocument) MethodName() string { return "sendDocument" }

// UnmarshalJSON implements json.Unmarshaler.
func (s *SendDocument) UnmarshalJSON(data []byte) error {
	aux := struct {
		ChatID              ChatID           `json:"chat_id"`
		Document            InputFile        `json:"document"`
		Caption             string           `json:"caption"`
		ParseMode           string           `json:"parse_mode"`
		CaptionEntities     []MessageEntity  `json:"caption_entities"`
		DisableNotification bool             `json:"disable_notification"`
		ProtectContent      bool             `json:"protect_content"`
		ReplyParameters     *ReplyParameters `json:"reply_parameters"`
		ReplyMarkup         json.RawMessage  `json:"reply_markup"`
	}{}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	s.ChatID = aux.ChatID
	s.Document = aux.Document
	s.Caption = aux.Caption
	s.ParseMode = aux.ParseMode
	s.CaptionEntities = aux.CaptionEntities
	s.DisableNotification = aux.DisableNotification
	s.ProtectContent = aux.ProtectContent
	s.ReplyParameters = aux.ReplyParameters
	m, err := unmarshalMarkupField(aux.ReplyMarkup)
	s.ReplyMarkup = m
	return err
}

// SendVideo https://core.telegram.org/bots/api#sendvideo
type SendVideo struct {
	ChatID              ChatID           `json:"chat_id"`
	Video               InputFile        `json:"video"`
	Duration            int              `json:"duration,omitempty"`
	Width               int              `json:"width,omitempty"`
	Height              int              `json:"height,omitempty"`
	Caption             string           `json:"caption,omitempty"`
	ParseMode           string           `json:"parse_mode,omitempty"`
	CaptionEntities     []MessageEntity  `json:"caption_entities,omitempty"`
	DisableNotification bool             `json:"disable_notification,omitempty"`
	ProtectContent      bool             `json:"protect_content,omitempty"`
	ReplyParameters     *ReplyParameters `json:"reply_parameters,omitempty"`
	ReplyMarkup         ReplyMarkup      `json:"reply_markup,omitempty"`
}

// MethodName implements Method.
func (*SendVideo) MethodName() string { return "sendVideo" }

// UnmarshalJSON implements json.Unmarshaler.
func (s *SendVideo) UnmarshalJSON(data []byte) error {
	aux := struct {
		ChatID              ChatID           `json:"chat_id"`
		Video               InputFile        `json:"video"`
		Duration            int              `json:"duration"`
		Width               int              `json:"width"`
		Height              int              `json:"height"`
		Caption             string           `json:"caption"`
		ParseMode           string           `json:"parse_mode"`
		CaptionEntities     []MessageEntity  `json:"caption_entities"`
		DisableNotification bool             `json:"disable_notification"`
		ProtectContent      bool             `json:"protect_content"`
		ReplyParameters     *ReplyParameters `json:"reply_parameters"`
		ReplyMarkup         json.RawMessage  `json:"reply_markup"`
	}{}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	s.ChatID = aux.ChatID
	s.Video = aux.Video
	s.Duration = aux.Duration
	s.Width = aux.Width
	s.Height = aux.Height
	s.Caption = aux.Caption
	s.ParseMode = aux.ParseMode
	s.CaptionEntities = aux.CaptionEntities
	s.DisableNotification = aux.DisableNotification
	s.ProtectContent = aux.ProtectContent
	s.ReplyParameters = aux.ReplyParameters
	m, err := unmarshalMarkupField(aux.ReplyMarkup)
	s.ReplyMarkup = m
	return err
}

// SendAudio https://core.telegram.org/bots/api#sendaudio
type SendAudio struct {
	ChatID              ChatID           `json:"chat_id"`
	Audio               InputFile        `json:"audio"`
	Caption             string           `json:"caption,omitempty"`
	ParseMode           string           `json:"parse_mode,omitempty"`
	CaptionEntities     []MessageEntity  `json:"caption_entities,omitempty"`
	Duration            int              `json:"duration,omitempty"`
	Performer           string           `json:"performer,omitempty"`
	Title               string           `json:"title,omitempty"`
	DisableNotification bool             `json:"disable_notification,omitempty"`
	ProtectContent      bool             `json:"protect_content,omitempty"`
	ReplyParameters     *ReplyParameters `json:"reply_parameters,omitempty"`
	ReplyMarkup         ReplyMarkup      `json:"reply_markup,omitempty"`
}

// MethodName implements Method.
func (*SendAudio) MethodName() string { return "sendAudio" }

// UnmarshalJSON implements json.Unmarshaler.
func (s *SendAudio) UnmarshalJSON(data []byte) error {
	aux := struct {
		ChatID              ChatID           `json:"chat_id"`
		Audio               InputFile        `json:"audio"`
		Caption             string           `json:"caption"`
		ParseMode           string           `json:"parse_mode"`
		CaptionEntities     []MessageEntity  `json:"caption_entities"`
		Duration            int              `json:"duration"`
		Performer           string           `json:"performer"`
		Title               string           `json:"title"`
		DisableNotification bool             `json:"disable_notification"`
		ProtectContent      bool             `json:"protect_content"`
		ReplyParameters     *ReplyParameters `json:"reply_parameters"`
		ReplyMarkup         json.RawMessage  `json:"reply_markup"`
	}{}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	s.ChatID = aux.ChatID
	s.Audio = aux.Audio
	s.Caption = aux.Caption
	s.ParseMode = aux.ParseMode
	s.CaptionEntities = aux.CaptionEntities
	s.Duration = aux.Duration
	s.Performer = aux.Performer
	s.Title = aux.Title
	s.DisableNotification = aux.DisableNotification
	s.ProtectContent = aux.ProtectContent
	s.ReplyParameters = aux.ReplyParameters
	m, err := unmarshalMarkupField(aux.ReplyMarkup)
	s.ReplyMarkup = m
	return err
}

// SendVoice https://core.telegram.org/bots/api#sendvoice
type SendVoice struct {
	ChatID              ChatID           `json:"chat_id"`
	Voice               InputFile        `json:"voice"`
	Caption             string           `json:"caption,omitempty"`
	ParseMode           string           `json:"parse_mode,omitempty"`
	CaptionEntities     []MessageEntity  `json:"caption_entities,omitempty"`
	Duration            int              `json:"duration,omitempty"`
	DisableNotification bool             `json:"disable_notification,omitempty"`
	ProtectContent      bool             `json:"protect_content,omitempty"`
	ReplyParameters     *ReplyParameters `json:"reply_parameters,omitempty"`
	ReplyMarkup         ReplyMarkup      `json:"reply_markup,omitempty"`
}

// MethodName implements Method.
func (*SendVoice) MethodName() string { return "sendVoice" }

// UnmarshalJSON implements json.Unmarshaler.
func (s *SendVoice) UnmarshalJSON(data []byte) error {
	aux := struct {
		ChatID              ChatID           `json:"chat_id"`
		Voice               InputFile        `json:"voice"`
		Caption             string           `json:"caption"`
		ParseMode           string           `json:"parse_mode"`
		CaptionEntities     []MessageEntity  `json:"caption_entities"`
		Duration            int              `json:"duration"`
		DisableNotification bool             `json:"disable_notification"`
		ProtectContent      bool             `json:"protect_content"`
		ReplyParameters     *ReplyParameters `json:"reply_parameters"`
		ReplyMarkup         json.RawMessage  `json:"reply_markup"`
	}{}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	s.ChatID = aux.ChatID
	s.Voice = aux.Voice
	s.Caption = aux.Caption
	s.ParseMode = aux.ParseMode
	s.CaptionEntities = aux.CaptionEntities
	s.Duration = aux.Duration
	s.DisableNotification = aux.DisableNotification
	s.ProtectContent = aux.ProtectContent
	s.ReplyParameters = aux.ReplyParameters
	m, err := unmarshalMarkupField(aux.ReplyMarkup)
	s.ReplyMarkup = m
	return err
}

// SendAnimation https://core.telegram.org/bots/api#sendanimation
type SendAnimation struct {
	ChatID              ChatID           `json:"chat_id"`
	Animation           InputFile        `json:"animation"`
	Duration            int              `json:"duration,omitempty"`
	Width               int              `json:"width,omitempty"`
	Height              int              `json:"height,omitempty"`
	Caption             string           `json:"caption,omitempty"`
	ParseMode           string           `json:"parse_mode,omitempty"`
	CaptionEntities     []MessageEntity  `json:"caption_entities,omitempty"`
	DisableNotification bool             `json:"disable_notification,omitempty"`
	ProtectContent      bool             `json:"protect_content,omitempty"`
	ReplyParameters     *ReplyParameters `json:"reply_parameters,omitempty"`
	ReplyMarkup         ReplyMarkup      `json:"reply_markup,omitempty"`
}

// MethodName implements Method.
func (*SendAnimation) MethodName() string { return "sendAnimation" }

// UnmarshalJSON implements json.Unmarshaler.
func (s *SendAnimation) UnmarshalJSON(data []byte) error {
	aux := struct {
		ChatID              ChatID           `json:"chat_id"`
		Animation           InputFile        `json:"animation"`
		Duration            int              `json:"duration"`
		Width               int              `json:"width"`
		Height              int              `json:"height"`
		Caption             string           `json:"caption"`
		ParseMode           string           `json:"parse_mode"`
		CaptionEntities     []MessageEntity  `json:"caption_entities"`
		DisableNotification bool             `json:"disable_notification"`
		ProtectContent      bool             `json:"protect_content"`
		ReplyParameters     *ReplyParameters `json:"reply_parameters"`
		ReplyMarkup         json.RawMessage  `json:"reply_markup"`
	}{}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	s.ChatID = aux.ChatID
	s.Animation = aux.Animation
	s.Duration = aux.Duration
	s.Width = aux.Width
	s.Height = aux.Height
	s.Caption = aux.Caption
	s.ParseMode = aux.ParseMode
	s.CaptionEntities = aux.CaptionEntities
	s.DisableNotification = aux.DisableNotification
	s.ProtectContent = aux.ProtectContent
	s.ReplyParameters = aux.ReplyParameters
	m, err := unmarshalMarkupField(aux.ReplyMarkup)
	s.ReplyMarkup = m
	return err
}

// GetFile https://core.telegram.org/bots/api#getfile
type GetFile struct {
	FileID string `json:"file_id"`
}

// MethodName implements Method.
func (*GetFile) MethodName() string { return "getFile" }

// SendChatAction https://core.telegram.org/bots/api#sendchataction
type SendChatAction struct {
	ChatID          ChatID `json:"chat_id"`
	Action          string `json:"action"`
	MessageThreadID int64  `json:"message_thread_id,omitempty"`
}

// MethodName implements Method.
func (*SendChatAction) MethodName() string { return "sendChatAction" }

// DeleteMessage https://core.telegram.org/bots/api#deletemessage
type DeleteMessage struct {
	ChatID    ChatID `json:"chat_id"`
	MessageID int64  `json:"message_id"`
}

// MethodName implements Method.
func (*DeleteMessage) MethodName() string { return "deleteMessage" }

// SetMyCommands https://core.telegram.org/bots/api#setmycommands
type SetMyCommands struct {
	Commands     []BotCommand `json:"commands"`
	LanguageCode string       `json:"language_code,omitempty"`
}

// MethodName implements Method.
func (*SetMyCommands) MethodName() string { return "setMyCommands" }

// GetMyCommands https://core.telegram.org/bots/api#getmycommands
type GetMyCommands struct {
	Scope        json.RawMessage `json:"scope,omitempty"`
	LanguageCode string          `json:"language_code,omitempty"`
}

// MethodName implements Method.
func (*GetMyCommands) MethodName() string { return "getMyCommands" }

// DeleteMyCommands https://core.telegram.org/bots/api#deletemycommands
type DeleteMyCommands struct {
	Scope        json.RawMessage `json:"scope,omitempty"`
	LanguageCode string          `json:"language_code,omitempty"`
}

// MethodName implements Method.
func (*DeleteMyCommands) MethodName() string { return "deleteMyCommands" }

// SetChatMenuButton https://core.telegram.org/bots/api#setchatmenubutton
type SetChatMenuButton struct {
	ChatID     ChatID      `json:"chat_id,omitempty"`
	MenuButton *MenuButton `json:"menu_button,omitempty"`
}

// MethodName implements Method.
func (*SetChatMenuButton) MethodName() string { return "setChatMenuButton" }

// MarshalJSON implements json.Marshaler.
func (s SetChatMenuButton) MarshalJSON() ([]byte, error) {
	aux := struct {
		ChatID     json.RawMessage `json:"chat_id,omitempty"`
		MenuButton *MenuButton     `json:"menu_button,omitempty"`
	}{MenuButton: s.MenuButton}
	if !s.ChatID.IsZero() {
		raw, err := json.Marshal(s.ChatID)
		if err != nil {
			return nil, err
		}
		aux.ChatID = raw
	}
	return json.Marshal(aux)
}

// DecodeMethod unmarshals JSON params into the Method named by methodName.
// CanonicalMethod returns the spelling of method found in names, matching case-insensitively as Telegram does
// (go-telegram/bot calls "logout" for logOut), or method unchanged.
func CanonicalMethod(method string, names []string) string {
	for _, n := range names {
		if strings.EqualFold(n, method) {
			return n
		}
	}
	return method
}

// decodable are the methods DecodeMethod knows.
var decodable = []string{"getUpdates", "setWebhook", "deleteWebhook", "getWebhookInfo", "getMe", "sendMessage", "editMessageText",
	"editMessageReplyMarkup", "answerCallbackQuery", "answerInlineQuery", "sendPhoto", "sendDocument", "sendVideo", "sendAudio",
	"sendVoice", "sendAnimation", "getFile", "sendChatAction", "deleteMessage", "setMyCommands", "getMyCommands",
	"deleteMyCommands", "setChatMenuButton"}

func DecodeMethod(methodName string, params json.RawMessage) (Method, error) {
	methodName = CanonicalMethod(methodName, decodable)
	if len(params) == 0 || string(params) == "null" {
		params = []byte("{}")
	}
	var m Method
	switch methodName {
	case "getUpdates":
		m = &GetUpdates{}
	case "setWebhook":
		m = &SetWebhook{}
	case "deleteWebhook":
		m = &DeleteWebhook{}
	case "getWebhookInfo":
		m = &GetWebhookInfo{}
	case "getMe":
		m = &GetMe{}
	case "sendMessage":
		m = &SendMessage{}
	case "editMessageText":
		m = &EditMessageText{}
	case "editMessageReplyMarkup":
		m = &EditMessageReplyMarkup{}
	case "answerCallbackQuery":
		m = &AnswerCallbackQuery{}
	case "answerInlineQuery":
		m = &AnswerInlineQuery{}
	case "sendPhoto":
		m = &SendPhoto{}
	case "sendDocument":
		m = &SendDocument{}
	case "sendVideo":
		m = &SendVideo{}
	case "sendAudio":
		m = &SendAudio{}
	case "sendVoice":
		m = &SendVoice{}
	case "sendAnimation":
		m = &SendAnimation{}
	case "getFile":
		m = &GetFile{}
	case "sendChatAction":
		m = &SendChatAction{}
	case "deleteMessage":
		m = &DeleteMessage{}
	case "setMyCommands":
		m = &SetMyCommands{}
	case "getMyCommands":
		m = &GetMyCommands{}
	case "deleteMyCommands":
		m = &DeleteMyCommands{}
	case "setChatMenuButton":
		m = &SetChatMenuButton{}
	default:
		return nil, fmt.Errorf("botapi: unknown method %q", methodName)
	}
	if err := json.Unmarshal(params, m); err != nil {
		return nil, fmt.Errorf("botapi: decode %s: %w", methodName, err)
	}
	return m, nil
}

// MethodChatID extracts a numeric chat_id from a method, or 0 if none/username.
func MethodChatID(m Method) int64 {
	switch v := m.(type) {
	case *SendMessage:
		return v.ChatID.Int64()
	case *EditMessageText:
		return v.ChatID.Int64()
	case *EditMessageReplyMarkup:
		return v.ChatID.Int64()
	case *SendPhoto:
		return v.ChatID.Int64()
	case *SendDocument:
		return v.ChatID.Int64()
	case *SendVideo:
		return v.ChatID.Int64()
	case *SendAudio:
		return v.ChatID.Int64()
	case *SendVoice:
		return v.ChatID.Int64()
	case *SendAnimation:
		return v.ChatID.Int64()
	case *SendChatAction:
		return v.ChatID.Int64()
	case *DeleteMessage:
		return v.ChatID.Int64()
	case *SetChatMenuButton:
		return v.ChatID.Int64()
	default:
		return 0
	}
}
