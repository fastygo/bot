// Package telegram maps the go-telegram transport to the portable bot engine.
package telegram

import (
	"context"
	"log/slog"
	"strings"
	"time"

	coreadapter "github.com/fastygo/bot/pkg/adapter"
	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/syncgate"
	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// DefaultWorkers is the worker count used when Options.Workers is unset.
// Several workers let polling handle updates concurrently under
// WithNotAsyncHandlers, and reduce 503s if a caller uses StartWebhook.
const DefaultWorkers = 4

// Options configures polling, webhook verification, and test doubles.
type Options struct {
	// AllowedUpdates is sent to getUpdates. nil uses DefaultAllowedUpdates.
	// A non-nil empty slice omits the filter so Telegram uses its own default.
	AllowedUpdates []string
	// WebhookSecretToken is the expected X-Telegram-Bot-Api-Secret-Token value.
	// An empty token disables the check.
	WebhookSecretToken string
	// Workers is the go-telegram/bot worker count. Zero means DefaultWorkers.
	Workers int
	// SkipGetMe skips the New-time getMe call (tests and setWebhook helpers).
	SkipGetMe bool
	// ServerURL overrides the Bot API base URL (httptest servers).
	ServerURL string
	// HTTPClient overrides the Bot API HTTP client.
	HTTPClient tgbot.HttpClient
}

// DefaultAllowedUpdates are the update types this wrapper maps into botapi.
func DefaultAllowedUpdates() []string {
	return []string{
		models.AllowedUpdateMessage,
		models.AllowedUpdateCallbackQuery,
		models.AllowedUpdateInlineQuery,
		models.AllowedUpdateChosenInlineResult,
	}
}

func (o Options) workers() int {
	if o.Workers > 0 {
		return o.Workers
	}
	return DefaultWorkers
}

func (o Options) allowedUpdates() tgbot.AllowedUpdates {
	if o.AllowedUpdates == nil {
		return DefaultAllowedUpdates()
	}
	return append([]string(nil), o.AllowedUpdates...)
}

// MapUpdate converts a Telegram update without exposing transport types to the engine.
func MapUpdate(update *models.Update) botapi.Update {
	if update == nil {
		return botapi.Update{}
	}
	out := botapi.Update{UpdateID: update.ID, Message: mapMessage(update.Message)}
	if query := update.CallbackQuery; query != nil {
		out.CallbackQuery = &botapi.CallbackQuery{
			ID:              query.ID,
			From:            mapUser(query.From),
			Data:            query.Data,
			InlineMessageID: query.InlineMessageID,
			ChatInstance:    query.ChatInstance,
			Message:         mapMaybeInaccessibleMessage(query.Message),
		}
	}
	if query := update.InlineQuery; query != nil {
		out.InlineQuery = &botapi.InlineQuery{
			ID:       query.ID,
			From:     mapUserOrZero(query.From),
			Query:    query.Query,
			Offset:   query.Offset,
			ChatType: query.ChatType,
		}
	}
	if chosen := update.ChosenInlineResult; chosen != nil {
		out.ChosenInlineResult = &botapi.ChosenInlineResult{
			ResultID:        chosen.ResultID,
			From:            mapUser(chosen.From),
			InlineMessageID: chosen.InlineMessageID,
			Query:           chosen.Query,
		}
	}
	return out
}

func mapUserOrZero(user *models.User) botapi.User {
	if user == nil {
		return botapi.User{}
	}
	return mapUser(*user)
}

func mapMessage(message *models.Message) *botapi.Message {
	if message == nil {
		return nil
	}
	return &botapi.Message{
		MessageID:       int64(message.ID),
		Date:            time.Unix(int64(message.Date), 0),
		Chat:            mapChat(message.Chat),
		From:            mapUserPtr(message.From),
		Text:            message.Text,
		Caption:         message.Caption,
		Entities:        mapEntities(message.Entities),
		CaptionEntities: mapEntities(message.CaptionEntities),
		Photo:           mapPhotoSizes(message.Photo),
		Document:        mapDocument(message.Document),
		Video:           mapVideo(message.Video),
		Audio:           mapAudio(message.Audio),
		Voice:           mapVoice(message.Voice),
	}
}

func mapMaybeInaccessibleMessage(message models.MaybeInaccessibleMessage) *botapi.Message {
	if message.Message != nil {
		return mapMessage(message.Message)
	}
	if inac := message.InaccessibleMessage; inac != nil {
		return &botapi.Message{
			MessageID: int64(inac.MessageID),
			Date:      time.Unix(int64(inac.Date), 0),
			Chat:      mapChat(inac.Chat),
		}
	}
	return nil
}

func mapChat(chat models.Chat) botapi.Chat {
	return botapi.Chat{ID: chat.ID, Type: string(chat.Type), Title: chat.Title}
}

func mapUserPtr(user *models.User) *botapi.User {
	if user == nil {
		return nil
	}
	mapped := mapUser(*user)
	return &mapped
}

func mapUser(user models.User) botapi.User {
	return botapi.User{
		ID:           user.ID,
		IsBot:        user.IsBot,
		FirstName:    user.FirstName,
		LastName:     user.LastName,
		Username:     user.Username,
		LanguageCode: user.LanguageCode,
	}
}

func mapEntities(entities []models.MessageEntity) []botapi.MessageEntity {
	if len(entities) == 0 {
		return nil
	}
	out := make([]botapi.MessageEntity, len(entities))
	for i, entity := range entities {
		out[i] = botapi.MessageEntity{
			Type:          string(entity.Type),
			Offset:        entity.Offset,
			Length:        entity.Length,
			URL:           entity.URL,
			User:          mapUserPtr(entity.User),
			Language:      entity.Language,
			CustomEmojiID: entity.CustomEmojiID,
		}
	}
	return out
}

func mapPhotoSizes(photos []models.PhotoSize) []botapi.PhotoSize {
	if len(photos) == 0 {
		return nil
	}
	out := make([]botapi.PhotoSize, len(photos))
	for i, photo := range photos {
		out[i] = botapi.PhotoSize{
			FileID:       photo.FileID,
			FileUniqueID: photo.FileUniqueID,
			Width:        photo.Width,
			Height:       photo.Height,
			FileSize:     int64(photo.FileSize),
		}
	}
	return out
}

func mapDocument(doc *models.Document) *botapi.Document {
	if doc == nil {
		return nil
	}
	return &botapi.Document{
		FileID:       doc.FileID,
		FileUniqueID: doc.FileUniqueID,
		FileName:     doc.FileName,
		MimeType:     doc.MimeType,
		FileSize:     doc.FileSize,
	}
}

func mapVideo(video *models.Video) *botapi.Video {
	if video == nil {
		return nil
	}
	return &botapi.Video{
		FileID:       video.FileID,
		FileUniqueID: video.FileUniqueID,
		Width:        video.Width,
		Height:       video.Height,
		Duration:     video.Duration,
		MimeType:     video.MimeType,
		FileSize:     video.FileSize,
	}
}

func mapAudio(audio *models.Audio) *botapi.Audio {
	if audio == nil {
		return nil
	}
	return &botapi.Audio{
		FileID:       audio.FileID,
		FileUniqueID: audio.FileUniqueID,
		Duration:     audio.Duration,
		Performer:    audio.Performer,
		Title:        audio.Title,
		MimeType:     audio.MimeType,
		FileSize:     audio.FileSize,
	}
}

func mapVoice(voice *models.Voice) *botapi.Voice {
	if voice == nil {
		return nil
	}
	return &botapi.Voice{
		FileID:       voice.FileID,
		FileUniqueID: voice.FileUniqueID,
		Duration:     voice.Duration,
		MimeType:     voice.MimeType,
		FileSize:     voice.FileSize,
	}
}

// Transport applies the sync-before-session boundary before invoking the engine.
type Transport struct {
	gate    *syncgate.Gate
	engine  *engine.Bot
	adapter *coreadapter.TelegramAdapter
}

func New(gate *syncgate.Gate, engineBot *engine.Bot) *Transport {
	return &Transport{gate: gate, engine: engineBot, adapter: coreadapter.NewTelegram()}
}

func (t *Transport) Process(ctx context.Context, bot *tgbot.Bot, update *models.Update) error {
	replies, err := t.adapter.HandleUpdate(ctx, t.engine, t.gate, MapUpdate(update))
	if err != nil {
		return err
	}
	return ApplyOutgoing(ctx, bot, replies)
}

func (t *Transport) handler(ctx context.Context, bot *tgbot.Bot, update *models.Update) {
	if update == nil {
		slog.Error("telegram update", "error", "nil update")
		return
	}
	if err := t.Process(ctx, bot, update); err != nil {
		if ctx.Err() != nil {
			slog.Info("telegram update canceled", "update_id", update.ID)
			return
		}
		slog.Error("telegram update", "error", err, "update_id", update.ID)
	}
}

func newBot(token string, transport *Transport, opts Options) (*tgbot.Bot, error) {
	options := []tgbot.Option{
		tgbot.WithNotAsyncHandlers(),
		tgbot.WithWorkers(opts.workers()),
		tgbot.WithErrorsHandler(func(err error) {
			if err == nil {
				return
			}
			slog.Error("telegram library", "error", redactToken(err.Error(), token))
		}),
		tgbot.WithDefaultHandler(transport.handler),
	}
	if allowed := opts.allowedUpdates(); len(allowed) > 0 {
		options = append(options, tgbot.WithAllowedUpdates(allowed))
	}
	if opts.WebhookSecretToken != "" {
		options = append(options, tgbot.WithWebhookSecretToken(opts.WebhookSecretToken))
	}
	if opts.SkipGetMe {
		options = append(options, tgbot.WithSkipGetMe())
	}
	if opts.ServerURL != "" {
		options = append(options, tgbot.WithServerURL(opts.ServerURL))
	}
	if opts.HTTPClient != nil {
		options = append(options, tgbot.WithHTTPClient(time.Minute, opts.HTTPClient))
	}
	return tgbot.New(token, options...)
}

func redactToken(msg, token string) string {
	if token == "" || !strings.Contains(msg, token) {
		return msg
	}
	return strings.ReplaceAll(msg, token, "***")
}

// Client is a Telegram Bot API session bound to the shared engine.
type Client struct {
	bot  *tgbot.Bot
	opts Options
}

// NewClient creates a Bot API client. The bot token is not logged.
func NewClient(token string, gate *syncgate.Gate, engineBot *engine.Bot, opts Options) (*Client, error) {
	bot, err := newBot(token, New(gate, engineBot), opts)
	if err != nil {
		return nil, err
	}
	return &Client{bot: bot, opts: opts}, nil
}

// StartPolling starts Telegram long polling and returns when ctx is canceled.
// Start waits for in-flight handlers (go-telegram/bot v1.30+).
func (c *Client) StartPolling(ctx context.Context) {
	c.bot.Start(ctx)
}

// RunPolling starts Telegram long polling and returns when ctx is canceled.
func RunPolling(ctx context.Context, token string, gate *syncgate.Gate, engineBot *engine.Bot) error {
	return RunPollingWithOptions(ctx, token, gate, engineBot, Options{})
}

// RunPollingWithOptions is RunPolling with explicit transport options.
func RunPollingWithOptions(ctx context.Context, token string, gate *syncgate.Gate, engineBot *engine.Bot, opts Options) error {
	client, err := NewClient(token, gate, engineBot, opts)
	if err != nil {
		return err
	}
	client.StartPolling(ctx)
	return nil
}
