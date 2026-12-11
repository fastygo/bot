// Package telegram maps the go-telegram transport to the portable bot engine.
package telegram

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	coreadapter "github.com/fastygo/bot/pkg/adapter"
	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/syncgate"
	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const maxWebhookBody = 10 << 20 // 10 MiB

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
			Message:         mapMaybeInaccessibleMessage(query.Message),
			InlineMessageID: query.InlineMessageID,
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
		MessageID: int64(message.ID),
		Date:      time.Unix(int64(message.Date), 0),
		Chat:      mapChat(message.Chat),
		From:      mapUserPtr(message.From),
		Text:      message.Text,
		Caption:   message.Caption,
		Photo:     mapPhotoSizes(message.Photo),
		Document:  mapDocument(message.Document),
		Video:     mapVideo(message.Video),
		Audio:     mapAudio(message.Audio),
		Voice:     mapVoice(message.Voice),
	}
}

func mapMaybeInaccessibleMessage(message models.MaybeInaccessibleMessage) *botapi.Message {
	if message.Message != nil {
		return mapMessage(message.Message)
	}
	if inac := message.InaccessibleMessage; inac != nil {
		return &botapi.Message{
			MessageID: int64(inac.MessageID),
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

func mapPhotoSizes(sizes []models.PhotoSize) []botapi.PhotoSize {
	if len(sizes) == 0 {
		return nil
	}
	out := make([]botapi.PhotoSize, len(sizes))
	for i, size := range sizes {
		out[i] = botapi.PhotoSize{
			FileID:       size.FileID,
			FileUniqueID: size.FileUniqueID,
			Width:        size.Width,
			Height:       size.Height,
			FileSize:     int64(size.FileSize),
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

func mapReplyMarkup(markup *botapi.ReplyMarkup) models.ReplyMarkup {
	if markup == nil {
		return nil
	}
	if len(markup.InlineKeyboard) > 0 {
		rows := make([][]models.InlineKeyboardButton, len(markup.InlineKeyboard))
		for i, row := range markup.InlineKeyboard {
			rows[i] = make([]models.InlineKeyboardButton, len(row))
			for j, button := range row {
				rows[i][j] = models.InlineKeyboardButton{
					Text:         button.Text,
					CallbackData: button.CallbackData,
					URL:          button.URL,
				}
				if button.WebApp != nil {
					rows[i][j].WebApp = &models.WebAppInfo{URL: button.WebApp.URL}
				}
			}
		}
		return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
	}
	if len(markup.Keyboard) > 0 {
		rows := make([][]models.KeyboardButton, len(markup.Keyboard))
		for i, row := range markup.Keyboard {
			rows[i] = make([]models.KeyboardButton, len(row))
			for j, button := range row {
				rows[i][j] = models.KeyboardButton{Text: button.Text}
				if button.WebApp != nil {
					rows[i][j].WebApp = &models.WebAppInfo{URL: button.WebApp.URL}
				}
			}
		}
		return &models.ReplyKeyboardMarkup{
			Keyboard:        rows,
			ResizeKeyboard:  markup.ResizeKeyboard,
			OneTimeKeyboard: markup.OneTime,
		}
	}
	return nil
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
	if t == nil {
		return fmt.Errorf("telegram: nil transport")
	}
	replies, err := t.adapter.HandleUpdate(ctx, t.engine, t.gate, MapUpdate(update))
	if err != nil {
		return err
	}
	return ApplyOutgoing(ctx, bot, replies)
}

func (t *Transport) handler(ctx context.Context, bot *tgbot.Bot, update *models.Update) {
	var updateID int64
	if update != nil {
		updateID = update.ID
	}
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("telegram handler panic", "panic", rec, "update_id", updateID)
		}
	}()
	if update == nil {
		slog.Error("telegram update", "error", "nil update")
		return
	}
	if err := t.Process(ctx, bot, update); err != nil {
		slog.Error("telegram update", "error", redactSecrets(err.Error()), "update_id", updateID)
	}
}

func libraryErrorsHandler(err error) {
	if err == nil {
		return
	}
	slog.Error("telegram", "error", redactSecrets(err.Error()))
}

func newBot(token string, transport *Transport, opt options) (*tgbot.Bot, error) {
	botOpts := []tgbot.Option{
		tgbot.WithNotAsyncHandlers(),
		tgbot.WithDefaultHandler(transport.handler),
		tgbot.WithErrorsHandler(libraryErrorsHandler),
		tgbot.WithAllowedUpdates(opt.allowedUpdates),
		tgbot.WithWorkers(opt.workers),
	}
	if opt.skipGetMe {
		botOpts = append(botOpts, tgbot.WithSkipGetMe())
	}
	if opt.secretToken != "" {
		botOpts = append(botOpts, tgbot.WithWebhookSecretToken(opt.secretToken))
	}
	return tgbot.New(token, botOpts...)
}

// RunPolling starts Telegram long polling and returns when ctx is canceled.
// Start waits for in-flight handlers (go-telegram/bot v1.30+). Optional
// Option values configure allowed_updates, workers, and GetMe.
func RunPolling(ctx context.Context, token string, gate *syncgate.Gate, engineBot *engine.Bot, opts ...Option) error {
	if ctx == nil {
		return fmt.Errorf("telegram: nil context")
	}
	cfg := applyOptions(opts)
	transport := New(gate, engineBot)
	bot, err := newBot(token, transport, cfg)
	if err != nil {
		return err
	}
	bot.Start(ctx)
	return nil
}

// WebhookHandler creates a Telegram webhook handler backed by the shared engine.
// Updates are processed on the HTTP request goroutine (no StartWebhook), so the
// request context is honored and Telegram is not answered 503 just because
// library workers have not started. Optional Option values set secret_token
// and worker concurrency.
func WebhookHandler(token string, gate *syncgate.Gate, engineBot *engine.Bot, opts ...Option) (http.Handler, error) {
	cfg := applyOptions(opts)
	transport := New(gate, engineBot)
	bot, err := newBot(token, transport, cfg)
	if err != nil {
		return nil, err
	}
	return &webhookServer{
		bot:       bot,
		transport: transport,
		secret:    cfg.secretToken,
		sem:       make(chan struct{}, cfg.workers),
	}, nil
}

type webhookServer struct {
	bot       *tgbot.Bot
	transport *Transport
	secret    string
	sem       chan struct{}
}

func (s *webhookServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if s.secret != "" {
		got := r.Header.Get("X-Telegram-Bot-Api-Secret-Token")
		if subtle.ConstantTimeCompare([]byte(got), []byte(s.secret)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}
	if s.sem != nil {
		select {
		case s.sem <- struct{}{}:
			defer func() { <-s.sem }()
		case <-r.Context().Done():
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBody+1))
	if err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if len(body) > maxWebhookBody {
		http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
		return
	}

	var update models.Update
	if err := json.Unmarshal(body, &update); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}

	if err := s.transport.Process(r.Context(), s.bot, &update); err != nil {
		slog.Error("telegram webhook update", "error", redactSecrets(err.Error()), "update_id", update.ID)
		// Match polling: the update is accepted; retries belong to ApplyOutgoing.
	}
}
