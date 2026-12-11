// Package local is an in-process Telegram Bot API 10.5 hub for bots that
// run without real Telegram (PWA web chat, embedded Go apps).
//
// Mount Hub.BotAPI as an http.Handler serving /bot<token>/<method> and
// GET /file/bot<token>/<file_path> with the same JSON envelope as
// api.telegram.org. Local tokens use the Telegram shape "<digits>:<secret>"
// so existing client libraries work when pointed at the hub with a custom
// server URL. Multipart sendPhoto/sendDocument/… uploads are stored in
// memory and returned as file_id.
package local

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/core"
	"github.com/fastygo/bot/pkg/identity"
	"github.com/fastygo/bot/pkg/link"
)

var (
	ErrUnknownBot  = errors.New("local: unknown bot token")
	ErrUnknownChat = errors.New("local: chat not found")
	ErrWebhookMode = errors.New("local: webhook is active")
)

// BotInfo registers a bot on the hub.
type BotInfo struct {
	Token     string
	ID        int64 // bot user id; default: digits prefix of Token
	Username  string
	FirstName string
}

// Hub is a mountable in-process Bot API. It has no process-wide globals.
type Hub struct {
	mu        sync.Mutex
	bots      map[string]*botInst
	chats     map[int64]*botapi.Chat
	users     map[int64]*botapi.User
	alloc     *identity.Allocator
	links     *link.MemoryStore
	auth      *identity.Authenticator
	now       func() time.Time
	webhookDo func(*http.Request) (*http.Response, error)
}

type webhookState struct {
	URL            string
	SecretToken    string
	MaxConnections int
	Allowed        []string
}

type pendingCB struct {
	ChatID    int64
	MessageID int64
	From      botapi.User
}

type botInst struct {
	info         BotInfo
	user         botapi.User
	nextUpdateID int64
	nextMsgID    int64
	pending      []botapi.Update
	wait         chan struct{}
	webhook      webhookState
	messages     map[int64]map[int64]*botapi.Message
	commands     []botapi.BotCommand
	handler      core.UpdateHandler
	subs         map[int64]map[chan sseEvent]struct{}
	callbacks    map[string]pendingCB
	files        map[string]*storedFile
	filesByPath  map[string]*storedFile
	nextFile     int64
}

type sseEvent struct {
	Event string
	Data  json.RawMessage
}

// Option configures NewHub.
type Option func(*Hub)

// WithAuthenticator sets the session authenticator for the web chat.
func WithAuthenticator(a *identity.Authenticator) Option {
	return func(h *Hub) { h.auth = a }
}

// WithLinkStore sets the identity link store.
func WithLinkStore(s *link.MemoryStore) Option {
	return func(h *Hub) { h.links = s }
}

// WithAllocator sets the local chat id allocator.
func WithAllocator(a *identity.Allocator) Option {
	return func(h *Hub) { h.alloc = a }
}

// WithBot registers a bot when the hub is created.
func WithBot(info BotInfo) Option {
	return func(h *Hub) { _ = h.AddBot(info) }
}

// NewHub returns an in-process Bot API hub.
func NewHub(opts ...Option) *Hub {
	h := &Hub{
		bots:      make(map[string]*botInst),
		chats:     make(map[int64]*botapi.Chat),
		users:     make(map[int64]*botapi.User),
		alloc:     identity.NewAllocator(0),
		links:     link.NewMemoryStore(),
		now:       time.Now,
		webhookDo: http.DefaultClient.Do,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(h)
		}
	}
	if h.links == nil {
		h.links = link.NewMemoryStore()
	}
	if h.alloc == nil {
		h.alloc = identity.NewAllocator(0)
	}
	return h
}

// Auth returns the session authenticator.
func (h *Hub) Auth() *identity.Authenticator { return h.auth }

// Links returns the identity link store.
func (h *Hub) Links() *link.MemoryStore { return h.links }

// Allocator returns the local chat id allocator.
func (h *Hub) Allocator() *identity.Allocator { return h.alloc }

// SetAuthenticator replaces the session authenticator.
func (h *Hub) SetAuthenticator(a *identity.Authenticator) { h.auth = a }

func parseBotID(token string) int64 {
	n, _, _ := strings.Cut(token, ":")
	id, _ := strconv.ParseInt(n, 10, 64)
	return id
}

// ValidToken reports whether token looks like a Telegram bot token (digits:secret).
func ValidToken(token string) bool {
	id, secret, ok := strings.Cut(token, ":")
	if !ok || secret == "" {
		return false
	}
	if _, err := strconv.ParseInt(id, 10, 64); err != nil || id == "" {
		return false
	}
	return true
}

// AddBot registers a bot. The token must have the <digits>:<secret> shape.
func (h *Hub) AddBot(info BotInfo) error {
	if !ValidToken(info.Token) {
		return fmt.Errorf("local: token must be <digits>:<secret>")
	}
	if info.ID == 0 {
		info.ID = parseBotID(info.Token)
	}
	if info.FirstName == "" {
		info.FirstName = "Bot"
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, exists := h.bots[info.Token]; exists {
		return fmt.Errorf("local: bot already registered")
	}
	u := botapi.User{
		ID:        info.ID,
		IsBot:     true,
		FirstName: info.FirstName,
		Username:  info.Username,
	}
	h.bots[info.Token] = &botInst{
		info:         info,
		user:         u,
		nextUpdateID: 1,
		nextMsgID:    1,
		wait:         make(chan struct{}, 1),
		messages:     make(map[int64]map[int64]*botapi.Message),
		subs:         make(map[int64]map[chan sseEvent]struct{}),
		callbacks:    make(map[string]pendingCB),
		files:        make(map[string]*storedFile),
		filesByPath:  make(map[string]*storedFile),
	}
	h.users[info.ID] = &u
	return nil
}

func (h *Hub) botLocked(token string) (*botInst, error) {
	b, ok := h.bots[token]
	if !ok {
		return nil, ErrUnknownBot
	}
	return b, nil
}

// SetHandler pushes new updates for token straight to handler instead of queueing them for getUpdates.
func (h *Hub) SetHandler(token string, handler core.UpdateHandler) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return err
	}
	b.handler = handler
	return nil
}

// RegisterUser allocates a local ChatID and identity, bound as provider "local".
func (h *Hub) RegisterUser(firstName, lastName, username string) (identity.Identity, error) {
	if firstName == "" {
		firstName = "User"
	}
	chatID, err := h.alloc.Next()
	if err != nil {
		return identity.Identity{}, err
	}
	ident := identity.Identity{
		UserID:    identity.NewUserID(),
		ChatID:    chatID,
		FirstName: firstName,
		LastName:  lastName,
		Username:  username,
	}
	h.mu.Lock()
	h.users[chatID] = &botapi.User{
		ID:        chatID,
		IsBot:     false,
		FirstName: firstName,
		LastName:  lastName,
		Username:  username,
	}
	h.chats[chatID] = &botapi.Chat{
		ID:        chatID,
		Type:      botapi.ChatTypePrivate,
		FirstName: firstName,
		LastName:  lastName,
		Username:  username,
	}
	h.mu.Unlock()
	if err := h.links.PutIdentity(ident); err != nil {
		return identity.Identity{}, err
	}
	if err := h.links.Link(string(ident.UserID), identity.ProviderLocal, string(ident.UserID)); err != nil {
		return identity.Identity{}, err
	}
	return ident, nil
}

func (h *Hub) ensureChatLocked(id int64) *botapi.Chat {
	if c, ok := h.chats[id]; ok {
		return c
	}
	c := &botapi.Chat{ID: id, Type: botapi.ChatTypePrivate, FirstName: "User"}
	if u, ok := h.users[id]; ok {
		c.FirstName = u.FirstName
		c.LastName = u.LastName
		c.Username = u.Username
	}
	h.chats[id] = c
	if _, ok := h.users[id]; !ok {
		h.users[id] = &botapi.User{ID: id, FirstName: c.FirstName}
	}
	return c
}

func (h *Hub) nextMessageID(b *botInst) int64 {
	id := b.nextMsgID
	b.nextMsgID++
	return id
}

func (h *Hub) storeMessage(b *botInst, msg *botapi.Message) {
	byChat := b.messages[msg.Chat.ID]
	if byChat == nil {
		byChat = make(map[int64]*botapi.Message)
		b.messages[msg.Chat.ID] = byChat
	}
	cp := *msg
	byChat[msg.MessageID] = &cp
}

func (h *Hub) lookupMessage(b *botInst, chatID, messageID int64) *botapi.Message {
	if byChat := b.messages[chatID]; byChat != nil {
		return byChat[messageID]
	}
	return nil
}

// enqueueUpdate assigns update_id and either queues for getUpdates or
// returns a deliver function that MUST run after Hub.mu is released
// (handlers/senders may re-enter the hub).
func (h *Hub) enqueueUpdate(b *botInst, u botapi.Update) (botapi.Update, func()) {
	if u.UpdateID == 0 {
		u.UpdateID = b.nextUpdateID
		b.nextUpdateID++
	} else if u.UpdateID >= b.nextUpdateID {
		b.nextUpdateID = u.UpdateID + 1
	}
	handler := b.handler
	webhook := b.webhook
	if handler != nil {
		return u, func() { _ = handler(context.Background(), u) }
	}
	if webhook.URL != "" {
		return u, func() { h.postWebhook(webhook, u) }
	}
	b.pending = append(b.pending, u)
	select {
	case b.wait <- struct{}{}:
	default:
	}
	return u, func() {}
}

func (h *Hub) postWebhook(w webhookState, u botapi.Update) {
	if w.Allowed != nil && !allowed(w.Allowed, u.Kind()) {
		return
	}
	body, err := json.Marshal(u)
	if err != nil {
		return
	}
	req, err := http.NewRequest(http.MethodPost, w.URL, bytes.NewReader(body))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if w.SecretToken != "" {
		req.Header.Set("X-Telegram-Bot-Api-Secret-Token", w.SecretToken)
	}
	resp, err := h.webhookDo(req)
	if err != nil {
		return
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
}

func allowed(list []string, kind string) bool {
	if len(list) == 0 || kind == "" {
		return true
	}
	for _, a := range list {
		if a == kind {
			return true
		}
	}
	return false
}

func (h *Hub) emitSSE(b *botInst, chatID int64, ev sseEvent) {
	subs := b.subs[chatID]
	for ch := range subs {
		select {
		case ch <- ev:
		default:
			// drop if subscriber is slow; they can reconnect
		}
	}
}

func (h *Hub) subscribe(token string, chatID int64) (<-chan sseEvent, func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return nil, nil, err
	}
	ch := make(chan sseEvent, 16)
	if b.subs[chatID] == nil {
		b.subs[chatID] = make(map[chan sseEvent]struct{})
	}
	b.subs[chatID][ch] = struct{}{}
	unsub := func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if m := b.subs[chatID]; m != nil {
			delete(m, ch)
			close(ch)
		}
	}
	return ch, unsub, nil
}

// Call executes a Bot API method for token and returns the envelope.
func (h *Hub) Call(ctx context.Context, token string, method string, params json.RawMessage) botapi.Response {
	return h.CallWithFiles(ctx, token, method, params, nil)
}

// CallWithFiles is Call with multipart file parts merged into InputFile fields.
func (h *Hub) CallWithFiles(ctx context.Context, token string, method string, params json.RawMessage, files map[string]botapi.InputFile) botapi.Response {
	if !ValidToken(token) {
		return botapi.ErrorResult(401, "Unauthorized")
	}
	h.mu.Lock()
	if _, err := h.botLocked(token); err != nil {
		h.mu.Unlock()
		return botapi.ErrorResult(401, "Unauthorized")
	}
	h.mu.Unlock()
	return h.call(ctx, token, method, params, files)
}

func (h *Hub) call(ctx context.Context, token string, method string, params json.RawMessage, files map[string]botapi.InputFile) botapi.Response {
	m, err := botapi.DecodeMethod(method, params)
	if err != nil {
		if strings.Contains(err.Error(), "unknown method") {
			return botapi.ErrorResult(404, "Not Found")
		}
		return botapi.ErrorResult(400, "Bad Request: "+err.Error())
	}
	botapi.ApplyUploads(m, files)
	return h.dispatch(ctx, token, m)
}

func (h *Hub) dispatch(ctx context.Context, token string, m botapi.Method) botapi.Response {
	switch v := m.(type) {
	case *botapi.GetMe:
		return h.doGetMe(token)
	case *botapi.GetUpdates:
		return h.doGetUpdates(ctx, token, v)
	case *botapi.SetWebhook:
		return h.doSetWebhook(token, v)
	case *botapi.DeleteWebhook:
		return h.doDeleteWebhook(token, v)
	case *botapi.GetWebhookInfo:
		return h.doGetWebhookInfo(token)
	case *botapi.SendMessage:
		return h.doSendMessage(token, v)
	case *botapi.EditMessageText:
		return h.doEditMessageText(token, v)
	case *botapi.EditMessageReplyMarkup:
		return h.doEditMessageReplyMarkup(token, v)
	case *botapi.AnswerCallbackQuery:
		return h.doAnswerCallbackQuery(token, v)
	case *botapi.AnswerInlineQuery:
		return botapi.OKResult(true)
	case *botapi.SendPhoto:
		return h.doSendMedia(token, "photo", v.ChatID, v.Photo, v.Caption, v.ReplyMarkup)
	case *botapi.SendDocument:
		return h.doSendMedia(token, "document", v.ChatID, v.Document, v.Caption, v.ReplyMarkup)
	case *botapi.SendVideo:
		return h.doSendMedia(token, "video", v.ChatID, v.Video, v.Caption, v.ReplyMarkup)
	case *botapi.SendAudio:
		return h.doSendMedia(token, "audio", v.ChatID, v.Audio, v.Caption, v.ReplyMarkup)
	case *botapi.SendVoice:
		return h.doSendMedia(token, "voice", v.ChatID, v.Voice, v.Caption, v.ReplyMarkup)
	case *botapi.SendAnimation:
		return h.doSendMedia(token, "animation", v.ChatID, v.Animation, v.Caption, v.ReplyMarkup)
	case *botapi.GetFile:
		return h.doGetFile(token, v)
	case *botapi.SendChatAction:
		return h.doSendChatAction(token, v)
	case *botapi.DeleteMessage:
		return h.doDeleteMessage(token, v)
	case *botapi.SetMyCommands:
		return h.doSetMyCommands(token, v)
	case *botapi.SetChatMenuButton:
		return botapi.OKResult(true)
	default:
		return botapi.ErrorResult(404, "Not Found")
	}
}

func (h *Hub) doGetMe(token string) botapi.Response {
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return botapi.ErrorResult(401, "Unauthorized")
	}
	return botapi.OKResult(b.user)
}

func (h *Hub) doGetUpdates(ctx context.Context, token string, p *botapi.GetUpdates) botapi.Response {
	limit := p.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 100 {
		limit = 100
	}
	timeout := time.Duration(p.Timeout) * time.Second
	if p.Timeout < 0 {
		timeout = 0
	}

	for {
		h.mu.Lock()
		b, err := h.botLocked(token)
		if err != nil {
			h.mu.Unlock()
			return botapi.ErrorResult(401, "Unauthorized")
		}
		if b.webhook.URL != "" {
			h.mu.Unlock()
			return botapi.ErrorResult(409, "Conflict: can't use getUpdates method while webhook is active; use deleteWebhook to delete the webhook first")
		}
		if p.Offset != 0 {
			kept := b.pending[:0]
			for _, u := range b.pending {
				if u.UpdateID >= p.Offset {
					kept = append(kept, u)
				}
			}
			b.pending = kept
		}
		var batch []botapi.Update
		for _, u := range b.pending {
			if !allowed(p.AllowedUpdates, u.Kind()) {
				continue
			}
			batch = append(batch, u)
			if len(batch) >= limit {
				break
			}
		}
		if len(batch) > 0 {
			// Telegram leaves them until offset confirms; we keep pending
			// until a later getUpdates with offset = last+1.
			h.mu.Unlock()
			return botapi.OKResult(batch)
		}
		waitCh := b.wait
		h.mu.Unlock()

		if timeout <= 0 {
			return botapi.OKResult([]botapi.Update{})
		}
		timer := time.NewTimer(timeout)
		select {
		case <-ctx.Done():
			timer.Stop()
			return botapi.Response{OK: false, ErrorCode: 499, Description: ctx.Err().Error()}
		case <-timer.C:
			return botapi.OKResult([]botapi.Update{})
		case <-waitCh:
			timer.Stop()
			timeout = 0 // one more pass without blocking
		}
	}
}

func (h *Hub) doSetWebhook(token string, p *botapi.SetWebhook) botapi.Response {
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return botapi.ErrorResult(401, "Unauthorized")
	}
	if p.DropPendingUpdates {
		b.pending = nil
	}
	b.webhook = webhookState{
		URL:            strings.TrimSpace(p.URL),
		SecretToken:    p.SecretToken,
		MaxConnections: p.MaxConnections,
		Allowed:        append([]string(nil), p.AllowedUpdates...),
	}
	return botapi.OKResult(true)
}

func (h *Hub) doDeleteWebhook(token string, p *botapi.DeleteWebhook) botapi.Response {
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return botapi.ErrorResult(401, "Unauthorized")
	}
	if p != nil && p.DropPendingUpdates {
		b.pending = nil
	}
	b.webhook = webhookState{}
	return botapi.OKResult(true)
}

func (h *Hub) doGetWebhookInfo(token string) botapi.Response {
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return botapi.ErrorResult(401, "Unauthorized")
	}
	info := botapi.WebhookInfo{
		URL:                b.webhook.URL,
		PendingUpdateCount: len(b.pending),
		MaxConnections:     b.webhook.MaxConnections,
		AllowedUpdates:     b.webhook.Allowed,
	}
	return botapi.OKResult(info)
}

func inlineMarkup(m botapi.ReplyMarkup) *botapi.InlineKeyboardMarkup {
	switch v := m.(type) {
	case *botapi.InlineKeyboardMarkup:
		return v
	case botapi.InlineKeyboardMarkup:
		return &v
	default:
		return nil
	}
}

func (h *Hub) doSendMessage(token string, p *botapi.SendMessage) botapi.Response {
	if p.Text == "" {
		return botapi.ErrorResult(400, "Bad Request: message text is empty")
	}
	chatID := p.ChatID.Int64()
	if p.ChatID.IsUsername() || chatID == 0 {
		return botapi.ErrorResult(400, "Bad Request: chat not found")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return botapi.ErrorResult(401, "Unauthorized")
	}
	chat := h.ensureChatLocked(chatID)
	from := b.user
	msg := &botapi.Message{
		MessageID:   h.nextMessageID(b),
		From:        &from,
		Date:        h.now().Unix(),
		Chat:        *chat,
		Text:        p.Text,
		ReplyMarkup: inlineMarkup(p.ReplyMarkup),
	}
	if p.ReplyParameters != nil && p.ReplyParameters.MessageID != 0 {
		if prev := h.lookupMessage(b, chatID, p.ReplyParameters.MessageID); prev != nil {
			cp := *prev
			msg.ReplyToMessage = &cp
		}
	}
	h.storeMessage(b, msg)
	raw, _ := json.Marshal(msg)
	h.emitSSE(b, chatID, sseEvent{Event: "message", Data: raw})
	return botapi.OKResult(msg)
}

func (h *Hub) doEditMessageText(token string, p *botapi.EditMessageText) botapi.Response {
	chatID := p.ChatID.Int64()
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return botapi.ErrorResult(401, "Unauthorized")
	}
	msg := h.lookupMessage(b, chatID, p.MessageID)
	if msg == nil {
		return botapi.ErrorResult(400, "Bad Request: message to edit not found")
	}
	msg.Text = p.Text
	msg.EditDate = h.now().Unix()
	if p.ReplyMarkup != nil {
		msg.ReplyMarkup = inlineMarkup(p.ReplyMarkup)
	}
	h.storeMessage(b, msg)
	raw, _ := json.Marshal(msg)
	h.emitSSE(b, chatID, sseEvent{Event: "edited_message", Data: raw})
	return botapi.OKResult(msg)
}

func (h *Hub) doEditMessageReplyMarkup(token string, p *botapi.EditMessageReplyMarkup) botapi.Response {
	chatID := p.ChatID.Int64()
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return botapi.ErrorResult(401, "Unauthorized")
	}
	msg := h.lookupMessage(b, chatID, p.MessageID)
	if msg == nil {
		return botapi.ErrorResult(400, "Bad Request: message to edit not found")
	}
	msg.ReplyMarkup = inlineMarkup(p.ReplyMarkup)
	msg.EditDate = h.now().Unix()
	h.storeMessage(b, msg)
	raw, _ := json.Marshal(msg)
	h.emitSSE(b, chatID, sseEvent{Event: "edited_message", Data: raw})
	return botapi.OKResult(msg)
}

func (h *Hub) doAnswerCallbackQuery(token string, p *botapi.AnswerCallbackQuery) botapi.Response {
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return botapi.ErrorResult(401, "Unauthorized")
	}
	if p.CallbackQueryID == "" {
		return botapi.ErrorResult(400, "Bad Request: callback_query_id is empty")
	}
	meta, ok := b.callbacks[p.CallbackQueryID]
	payload, _ := json.Marshal(map[string]any{
		"callback_query_id": p.CallbackQueryID,
		"text":              p.Text,
		"show_alert":        p.ShowAlert,
		"url":               p.URL,
	})
	if ok {
		h.emitSSE(b, meta.ChatID, sseEvent{Event: "callback_answer", Data: payload})
	}
	return botapi.OKResult(true)
}

func (h *Hub) doSendMedia(token, kind string, chatID botapi.ChatID, file botapi.InputFile, caption string, markup botapi.ReplyMarkup) botapi.Response {
	id := chatID.Int64()
	if id == 0 {
		return botapi.ErrorResult(400, "Bad Request: chat not found")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return botapi.ErrorResult(401, "Unauthorized")
	}
	if err := file.Buffer(); err != nil {
		return botapi.ErrorResult(400, "Bad Request: "+err.Error())
	}
	fileID, fileName, mimeType, size, ok := resolveInputFile(b, kindDir(kind), file)
	if !ok {
		return botapi.ErrorResult(400, "Bad Request: file is empty")
	}
	chat := h.ensureChatLocked(id)
	from := b.user
	msg := &botapi.Message{
		MessageID:   h.nextMessageID(b),
		From:        &from,
		Date:        h.now().Unix(),
		Chat:        *chat,
		Caption:     caption,
		ReplyMarkup: inlineMarkup(markup),
	}
	switch kind {
	case "photo":
		msg.Photo = []botapi.PhotoSize{{FileID: fileID, FileUniqueID: fileID, Width: 1, Height: 1, FileSize: size}}
	case "document":
		msg.Document = &botapi.Document{FileID: fileID, FileUniqueID: fileID, FileName: fileName, MimeType: mimeType, FileSize: size}
	case "video":
		msg.Video = &botapi.Video{FileID: fileID, FileUniqueID: fileID, FileName: fileName, MimeType: mimeType, FileSize: size}
	case "audio":
		msg.Audio = &botapi.Audio{FileID: fileID, FileUniqueID: fileID, FileName: fileName, MimeType: mimeType, FileSize: size}
	case "voice":
		msg.Voice = &botapi.Voice{FileID: fileID, FileUniqueID: fileID, MimeType: mimeType, FileSize: size}
	case "animation":
		msg.Animation = &botapi.Animation{FileID: fileID, FileUniqueID: fileID, FileName: fileName, MimeType: mimeType, FileSize: size}
	}
	h.storeMessage(b, msg)
	raw, _ := json.Marshal(msg)
	h.emitSSE(b, id, sseEvent{Event: "message", Data: raw})
	return botapi.OKResult(msg)
}

func kindDir(kind string) string {
	switch kind {
	case "photo":
		return "photos"
	case "video", "animation":
		return "videos"
	case "audio", "voice":
		return "music"
	default:
		return "documents"
	}
}

func (h *Hub) doGetFile(token string, p *botapi.GetFile) botapi.Response {
	if p == nil || p.FileID == "" {
		return botapi.ErrorResult(400, "Bad Request: file_id is empty")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return botapi.ErrorResult(401, "Unauthorized")
	}
	sf := b.files[p.FileID]
	if sf == nil {
		return botapi.ErrorResult(400, "Bad Request: file not found")
	}
	return botapi.OKResult(sf.Meta)
}

func (h *Hub) doSendChatAction(token string, p *botapi.SendChatAction) botapi.Response {
	chatID := p.ChatID.Int64()
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return botapi.ErrorResult(401, "Unauthorized")
	}
	payload, _ := json.Marshal(map[string]any{"chat_id": chatID, "action": p.Action})
	h.emitSSE(b, chatID, sseEvent{Event: "chat_action", Data: payload})
	return botapi.OKResult(true)
}

func (h *Hub) doDeleteMessage(token string, p *botapi.DeleteMessage) botapi.Response {
	chatID := p.ChatID.Int64()
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return botapi.ErrorResult(401, "Unauthorized")
	}
	if by := b.messages[chatID]; by != nil {
		delete(by, p.MessageID)
	}
	payload, _ := json.Marshal(map[string]any{"chat_id": chatID, "message_id": p.MessageID})
	h.emitSSE(b, chatID, sseEvent{Event: "message_deleted", Data: payload})
	return botapi.OKResult(true)
}

func (h *Hub) doSetMyCommands(token string, p *botapi.SetMyCommands) botapi.Response {
	h.mu.Lock()
	defer h.mu.Unlock()
	b, err := h.botLocked(token)
	if err != nil {
		return botapi.ErrorResult(401, "Unauthorized")
	}
	b.commands = append([]botapi.BotCommand(nil), p.Commands...)
	return botapi.OKResult(true)
}

// UserMessage injects a private-chat text update as if the user typed in PWA.
func (h *Hub) UserMessage(token string, ident identity.Identity, text string) (botapi.Update, error) {
	return h.userMessage(token, ident, text, 0, "")
}

func (h *Hub) userMessage(token string, ident identity.Identity, text string, replyTo int64, extraData string) (botapi.Update, error) {
	_ = extraData
	h.mu.Lock()
	b, err := h.botLocked(token)
	if err != nil {
		h.mu.Unlock()
		return botapi.Update{}, err
	}
	chat := h.ensureChatLocked(ident.ChatID)
	from := botapi.User{
		ID:        ident.ChatID,
		FirstName: ident.FirstName,
		LastName:  ident.LastName,
		Username:  ident.Username,
	}
	if u, ok := h.users[ident.ChatID]; ok {
		from = *u
	}
	msg := &botapi.Message{
		MessageID: h.nextMessageID(b),
		From:      &from,
		Date:      h.now().Unix(),
		Chat:      *chat,
		Text:      text,
	}
	if replyTo != 0 {
		if prev := h.lookupMessage(b, ident.ChatID, replyTo); prev != nil {
			cp := *prev
			msg.ReplyToMessage = &cp
		}
	}
	h.storeMessage(b, msg)
	u, deliver := h.enqueueUpdate(b, botapi.Update{Message: msg})
	h.mu.Unlock()
	deliver()
	return u, nil
}

// UserCallback injects a callback_query update (PWA button press).
func (h *Hub) UserCallback(token string, ident identity.Identity, messageID int64, data string) (botapi.Update, error) {
	h.mu.Lock()
	b, err := h.botLocked(token)
	if err != nil {
		h.mu.Unlock()
		return botapi.Update{}, err
	}
	from := botapi.User{ID: ident.ChatID, FirstName: ident.FirstName, LastName: ident.LastName, Username: ident.Username}
	if u, ok := h.users[ident.ChatID]; ok {
		from = *u
	}
	var msg *botapi.Message
	if orig := h.lookupMessage(b, ident.ChatID, messageID); orig != nil {
		cp := *orig
		msg = &cp
	}
	cbID := fmt.Sprintf("cb%d-%d", ident.ChatID, b.nextMsgID)
	b.callbacks[cbID] = pendingCB{ChatID: ident.ChatID, MessageID: messageID, From: from}
	cq := &botapi.CallbackQuery{
		ID:           cbID,
		From:         from,
		Message:      msg,
		ChatInstance: strconv.FormatInt(ident.ChatID, 10),
		Data:         data,
	}
	u, deliver := h.enqueueUpdate(b, botapi.Update{CallbackQuery: cq})
	h.mu.Unlock()
	deliver()
	return u, nil
}

// UserInlineQuery simulates an inline query from ident.
func (h *Hub) UserInlineQuery(token string, ident identity.Identity, query string) (botapi.Update, error) {
	h.mu.Lock()
	b, err := h.botLocked(token)
	if err != nil {
		h.mu.Unlock()
		return botapi.Update{}, err
	}
	from := botapi.User{ID: ident.ChatID, FirstName: ident.FirstName}
	if u, ok := h.users[ident.ChatID]; ok {
		from = *u
	}
	iq := &botapi.InlineQuery{
		ID:       fmt.Sprintf("iq%d-%d", ident.ChatID, b.nextUpdateID),
		From:     from,
		Query:    query,
		ChatType: "sender",
	}
	u, deliver := h.enqueueUpdate(b, botapi.Update{InlineQuery: iq})
	h.mu.Unlock()
	deliver()
	return u, nil
}
