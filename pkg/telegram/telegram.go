// Package telegram maps the go-telegram transport to the portable bot engine.
package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	coreadapter "github.com/fastygo/bot/pkg/adapter"
	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/clock"
	"github.com/fastygo/bot/pkg/core"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/events"
	"github.com/fastygo/bot/pkg/metrics"
	"github.com/fastygo/bot/pkg/syncgate"
	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// DefaultWorkers is the worker count used when Options.Workers is unset.
// Several workers let polling handle updates concurrently under
// WithNotAsyncHandlers, and reduce 503s if a caller uses StartWebhook.
const DefaultWorkers = 4

// Options configures polling, webhook verification, and test doubles.
// Reliability features (queue, dedup, recipient store, async webhook) are
// opt-in: the zero value preserves previous send-immediately / sync-webhook
// behaviour.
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

	// Dedup, when set, drops duplicate update_id values (webhook and polling).
	Dedup DedupStore
	// Recipients, when set, skips sends to inactive chats and records
	// my_chat_member / 403 Forbidden.
	Recipients RecipientStore
	// Queue enables the outbound send queue with Telegram rate limits.
	Queue *QueueConfig
	// AsyncWebhook acks HTTP 200 first and processes via a bounded worker pool.
	AsyncWebhook bool
	// WebhookQueueSize is the async webhook job buffer (backpressure). 0 → 64.
	WebhookQueueSize int
	// Clock overrides wall time (tests).
	Clock clock.Clock
	// Metrics is an optional registry for queue/send/dedup series.
	Metrics *metrics.Registry
	// Events is an optional outbound event emitter.
	Events events.Emitter
	// ShutdownTimeout is used after polling stops to drain the send queue.
	ShutdownTimeout time.Duration
}

// DefaultAllowedUpdates are the update types this wrapper maps into botapi.
func DefaultAllowedUpdates() []string {
	return []string{
		models.AllowedUpdateMessage,
		models.AllowedUpdateCallbackQuery,
		models.AllowedUpdateInlineQuery,
		models.AllowedUpdateChosenInlineResult,
		models.AllowedUpdateMyChatMember,
		models.AllowedUpdateChatMember,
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
	if update.MyChatMember != nil {
		out.MyChatMember = mapChatMemberUpdated(update.MyChatMember)
	}
	if update.ChatMember != nil {
		out.ChatMember = mapChatMemberUpdated(update.ChatMember)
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
		Date:            int64(message.Date),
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
			Date:      int64(inac.Date),
			Chat:      mapChat(inac.Chat),
		}
	}
	return nil
}

func mapChat(chat models.Chat) botapi.Chat {
	return botapi.Chat{
		ID:        chat.ID,
		Type:      string(chat.Type),
		Title:     chat.Title,
		Username:  chat.Username,
		FirstName: chat.FirstName,
		LastName:  chat.LastName,
	}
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
	adapter coreadapter.Base
	opts    Options
	queue   *SendQueue
	clk     clock.Clock
	metrics *metrics.Registry
	events  events.Emitter
}

func New(gate *syncgate.Gate, engineBot *engine.Bot) *Transport {
	return NewWithOptions(gate, engineBot, Options{})
}

func NewWithOptions(gate *syncgate.Gate, engineBot *engine.Bot, opts Options) *Transport {
	clk := opts.Clock
	if clk == nil {
		clk = clock.Real()
	}
	return &Transport{
		gate:    gate,
		engine:  engineBot,
		adapter: coreadapter.NewTelegram(),
		opts:    opts,
		clk:     clk,
		metrics: opts.Metrics,
		events:  opts.Events,
	}
}

func (t *Transport) Process(ctx context.Context, bot *tgbot.Bot, update *models.Update) error {
	mapped := MapUpdate(update)
	t.noteMember(mapped)
	if t.opts.Dedup != nil && t.opts.Dedup.Seen(mapped.UpdateID, t.clk.Now()) {
		if t.metrics != nil {
			t.metrics.Inc("bot_dedup_hits_total")
		}
		return nil
	}
	if mapped.Message != nil {
		events.Emit(t.events, ctx, events.Event{
			Type:     events.TypeMessageReceived,
			At:       t.clk.Now(),
			ChatID:   mapped.Message.Chat.ID,
			UpdateID: mapped.UpdateID,
			Channel:  "telegram",
		})
	}
	replies, err := t.adapter.HandleUpdate(ctx, t.engine, t.gate, mapped)
	if err != nil {
		return err
	}
	outgoing, err := botapi.OutgoingFromMethods(replies)
	if err != nil {
		return err
	}
	return t.dispatch(ctx, bot, outgoing)
}

func (t *Transport) noteMember(u botapi.Update) {
	m := u.MyChatMember
	if m == nil {
		m = u.ChatMember
	}
	if m == nil || t.opts.Recipients == nil {
		return
	}
	status := RecipientActive
	reason := m.NewChatMember.Status
	if inactiveStatus(reason) {
		status = RecipientInactive
	}
	userID := m.From.ID
	if m.NewChatMember.User.ID != 0 {
		userID = m.NewChatMember.User.ID
	}
	t.opts.Recipients.Set(Recipient{
		ChatID:    m.Chat.ID,
		UserID:    userID,
		Kind:      KindFromChatType(m.Chat.Type),
		Status:    status,
		Reason:    reason,
		UpdatedAt: t.clk.Now(),
	})
	typ := events.TypeRecipientActive
	if status == RecipientInactive {
		typ = events.TypeRecipientBlocked
	}
	events.Emit(t.events, context.Background(), events.Event{
		Type:     typ,
		At:       t.clk.Now(),
		ChatID:   m.Chat.ID,
		UpdateID: u.UpdateID,
		Channel:  "telegram",
		Error:    reason,
	})
}

func (t *Transport) dispatch(ctx context.Context, bot *tgbot.Bot, replies []botapi.OutgoingMessage) error {
	if len(replies) == 0 {
		return nil
	}
	chatID := chatIDOf(replies)
	kind := ChatPrivate
	if t.opts.Recipients != nil {
		if r, ok := t.opts.Recipients.Get(chatID); ok {
			kind = r.Kind
			if r.Status == RecipientInactive {
				return nil
			}
		}
	}
	send := func(ctx context.Context, msgs []botapi.OutgoingMessage) error {
		return t.apply(ctx, bot, msgs)
	}
	if t.queue != nil {
		return t.queue.Submit(ctx, PriorityInteractive, chatID, kind, replies)
	}
	return send(ctx, replies)
}

func (t *Transport) apply(ctx context.Context, bot *tgbot.Bot, replies []botapi.OutgoingMessage) error {
	err := ApplyOutgoing(ctx, bot, replies)
	if err == nil {
		return nil
	}
	if isForbidden(err) {
		chatID := chatIDOf(replies)
		if t.opts.Recipients != nil && chatID != 0 {
			r, _ := t.opts.Recipients.Get(chatID)
			r.ChatID = chatID
			r.Status = RecipientInactive
			r.Reason = "forbidden"
			r.UpdatedAt = t.clk.Now()
			t.opts.Recipients.Set(r)
		}
		events.Emit(t.events, ctx, events.Event{
			Type:    events.TypeRecipientBlocked,
			At:      t.clk.Now(),
			ChatID:  chatID,
			Channel: "telegram",
			Error:   "forbidden",
		})
		events.Emit(t.events, ctx, events.Event{
			Type:    events.TypeDeliveryFailed,
			At:      t.clk.Now(),
			ChatID:  chatID,
			Channel: "telegram",
			Error:   "forbidden",
		})
	} else {
		events.Emit(t.events, ctx, events.Event{
			Type:    events.TypeDeliveryFailed,
			At:      t.clk.Now(),
			ChatID:  chatIDOf(replies),
			Channel: "telegram",
			Error:   Redact(err.Error()),
		})
	}
	return err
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
			slog.Error("telegram library", "error", Redact(err.Error(), token))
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

// Client is a Telegram Bot API session bound to the shared engine.
type Client struct {
	bot       *tgbot.Bot
	api       *API
	opts      Options
	transport *Transport
	queue     *SendQueue
	pool      *workerPool
	events    events.Emitter
	metrics   *metrics.Registry
	cancel    context.CancelFunc
	runCtx    context.Context
}

// NewClient creates a Bot API client. The bot token is not logged.
func NewClient(token string, gate *syncgate.Gate, engineBot *engine.Bot, opts Options) (*Client, error) {
	transport := NewWithOptions(gate, engineBot, opts)
	bot, err := newBot(token, transport, opts)
	if err != nil {
		return nil, err
	}
	clk := opts.Clock
	if clk == nil {
		clk = clock.Real()
	}
	runCtx, cancel := context.WithCancel(context.Background())
	var apiOpts []APIOption
	if opts.ServerURL != "" {
		apiOpts = append(apiOpts, WithServerURL(opts.ServerURL))
	}
	api, _ := NewAPI(token, apiOpts...)
	c := &Client{
		bot:       bot,
		api:       api,
		opts:      opts,
		transport: transport,
		events:    opts.Events,
		metrics:   opts.Metrics,
		cancel:    cancel,
		runCtx:    runCtx,
	}
	if opts.Queue != nil {
		limiter := NewLimiter(clk, opts.Metrics)
		c.queue = NewSendQueue(*opts.Queue, limiter, opts.Recipients, func(ctx context.Context, msgs []botapi.OutgoingMessage) error {
			return transport.apply(ctx, bot, msgs)
		}, opts.Metrics, clk)
		transport.queue = c.queue
	}
	if opts.AsyncWebhook {
		c.pool = newWorkerPool(runCtx, opts.WebhookQueueSize, opts.workers(), func(ctx context.Context, u *models.Update) {
			transport.handler(ctx, bot, u)
		})
	}
	return c, nil
}

// StartPolling starts Telegram long polling and returns when ctx is canceled.
// Start waits for in-flight handlers (go-telegram/bot v1.30+). The send queue
// is then drained with ShutdownTimeout (default 30s).
func (c *Client) StartPolling(ctx context.Context) {
	c.bot.Start(ctx)
	timeout := c.opts.ShutdownTimeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	drain, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	_ = c.Shutdown(drain)
}

// Shutdown cancels webhook workers and drains the send queue.
func (c *Client) Shutdown(ctx context.Context) error {
	if c.cancel != nil {
		c.cancel()
	}
	var first error
	if c.pool != nil {
		if err := c.pool.shutdown(ctx); err != nil && first == nil {
			first = err
		}
	}
	if c.queue != nil {
		if err := c.queue.Shutdown(ctx); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// EnqueueBroadcast submits outbound messages at broadcast priority.
func (c *Client) EnqueueBroadcast(ctx context.Context, msgs []botapi.OutgoingMessage) error {
	if c.queue == nil {
		return c.transport.apply(ctx, c.bot, msgs)
	}
	return c.queue.Submit(ctx, PriorityBroadcast, chatIDOf(msgs), ChatPrivate, msgs)
}

// Send implements delivery.TelegramSender (interactive priority when queued).
func (c *Client) Send(ctx context.Context, msgs []botapi.OutgoingMessage) error {
	if c.queue == nil {
		return c.transport.apply(ctx, c.bot, msgs)
	}
	kind := ChatPrivate
	id := chatIDOf(msgs)
	if c.opts.Recipients != nil {
		if r, ok := c.opts.Recipients.Get(id); ok {
			kind = r.Kind
		}
	}
	return c.queue.Submit(ctx, PriorityInteractive, id, kind, msgs)
}

// SendOutgoing is an alias for Send.
func (c *Client) SendOutgoing(ctx context.Context, msgs []botapi.OutgoingMessage) error {
	return c.Send(ctx, msgs)
}

// Bot exposes the underlying go-telegram client for advanced callers.
func (c *Client) Bot() *tgbot.Bot { return c.bot }

// Do implements core.Sender using the HTTP Bot API client.
func (c *Client) Do(ctx context.Context, m botapi.Method) (json.RawMessage, error) {
	if c == nil || c.api == nil {
		return nil, fmt.Errorf("telegram: client has no API transport")
	}
	return c.api.Do(ctx, m)
}

// Updates implements core.UpdateSource using getUpdates.
func (c *Client) Updates(ctx context.Context) ([]botapi.Update, error) {
	if c == nil || c.api == nil {
		return nil, fmt.Errorf("telegram: client has no API transport")
	}
	return c.api.Updates(ctx)
}

var (
	_ core.UpdateSource = (*Client)(nil)
	_ core.Sender       = (*Client)(nil)
)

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
