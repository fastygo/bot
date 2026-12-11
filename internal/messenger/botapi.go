package messenger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
)

// Methods is the implemented Bot API subset (docs/bot-api.md). Anything else answers 404 "method not found".
var Methods = []string{
	"getMe", "getUpdates", "setWebhook", "deleteWebhook", "getWebhookInfo",
	"sendMessage", "editMessageText", "editMessageReplyMarkup", "deleteMessage", "sendChatAction",
	"answerCallbackQuery", "answerInlineQuery", "setMyCommands", "getMyCommands", "deleteMyCommands",
	"getChat", "getChatMember", "getChatMemberCount", "leaveChat", "close", "logOut",
}

// BotSession is a bot acting through the Bot API: the HTTP adapter makes one per request from the token, system
// bots get one per update.
type BotSession struct {
	s   *Service
	Bot User
}

// Session returns a session for a bot id (system bots; tests).
func (s *Service) Session(ctx context.Context, botID int64) (*BotSession, error) {
	u, ok, err := s.Store.User(ctx, botID)
	if err != nil {
		return nil, err
	}
	if !ok || !u.IsBot {
		return nil, errorf(ErrUnauthorized, "Unauthorized")
	}
	return &BotSession{s: s, Bot: u}, nil
}

// AuthBot checks a bot token ("<id>:<secret>") against the stored hash.
func (s *Service) AuthBot(ctx context.Context, token string) (*BotSession, error) {
	id, ok := SplitToken(token)
	if !ok {
		return nil, errorf(ErrUnauthorized, "Unauthorized")
	}
	b, found, err := s.Store.Bot(ctx, id)
	if err != nil {
		return nil, err
	}
	if !found || b.System || !TokenMatches(token, b.TokenHash) {
		return nil, errorf(ErrUnauthorized, "Unauthorized")
	}
	return s.Session(ctx, id)
}

// CallAPI runs a Bot API method with JSON params and returns the Telegram-shaped response.
func (s *Service) CallAPI(ctx context.Context, token, method string, params json.RawMessage) botapi.Response {
	b, err := s.AuthBot(ctx, token)
	if err != nil {
		return toResponse(nil, err)
	}
	res, err := b.Call(ctx, method, params)
	return toResponse(res, err)
}

func toResponse(res any, err error) botapi.Response {
	if err == nil {
		return botapi.OKResult(res)
	}
	var e *Error
	if errors.As(err, &e) {
		code := 400
		switch {
		case errors.Is(e.Kind, ErrUnauthorized):
			code = 401
		case errors.Is(e.Kind, ErrForbidden):
			code = 403
		case errors.Is(e.Kind, ErrNotFound):
			code = 404
		case errors.Is(e.Kind, ErrConflict):
			code = 409
		}
		desc := e.Message
		switch code {
		case 400:
			desc = "Bad Request: " + desc
		case 403:
			desc = "Forbidden: " + desc
		case 409:
			desc = "Conflict: " + desc
		case 404:
			if !strings.HasPrefix(desc, "Not Found") {
				desc = "Not Found: " + desc
			}
		}
		return botapi.ErrorResult(code, desc)
	}
	return botapi.ErrorResult(500, "Internal Server Error")
}

func badRequest(msg string) error { return errorf(ErrInvalid, msg) }

// Call runs one method. params is the JSON object of the method's parameters.
func (b *BotSession) Call(ctx context.Context, method string, params json.RawMessage) (any, error) {
	if len(bytes.TrimSpace(params)) == 0 {
		params = json.RawMessage("{}")
	}
	dec := func(v any) error {
		if err := json.Unmarshal(params, v); err != nil {
			return badRequest("can't parse parameters: " + err.Error())
		}
		return nil
	}
	switch method {
	case "getMe":
		return b.getMe(ctx), nil
	case "getUpdates":
		var p botapi.GetUpdates
		if err := dec(&p); err != nil {
			return nil, err
		}
		return b.getUpdates(ctx, p)
	case "setWebhook":
		var p botapi.SetWebhook
		if err := dec(&p); err != nil {
			return nil, err
		}
		return true, b.setWebhook(ctx, p)
	case "deleteWebhook":
		var p botapi.DeleteWebhook
		if err := dec(&p); err != nil {
			return nil, err
		}
		return true, b.deleteWebhook(ctx, p.DropPendingUpdates)
	case "getWebhookInfo":
		return b.webhookInfo(ctx)
	case "sendMessage":
		var p botapi.SendMessage
		if err := dec(&p); err != nil {
			return nil, err
		}
		return b.sendMessage(ctx, p)
	case "editMessageText":
		var p botapi.EditMessageText
		if err := dec(&p); err != nil {
			return nil, err
		}
		return b.editMessage(ctx, p.ChatID, p.MessageID, p.InlineMessageID, &p.Text, p.ReplyMarkup, true)
	case "editMessageReplyMarkup":
		var p botapi.EditMessageReplyMarkup
		if err := dec(&p); err != nil {
			return nil, err
		}
		return b.editMessage(ctx, p.ChatID, p.MessageID, p.InlineMessageID, nil, p.ReplyMarkup, true)
	case "deleteMessage":
		var p botapi.DeleteMessage
		if err := dec(&p); err != nil {
			return nil, err
		}
		return true, b.deleteMessage(ctx, p.ChatID, p.MessageID)
	case "sendChatAction":
		var p botapi.SendChatAction
		if err := dec(&p); err != nil {
			return nil, err
		}
		return true, b.chatAction(ctx, p.ChatID, p.Action)
	case "answerCallbackQuery":
		var p botapi.AnswerCallbackQuery
		if err := dec(&p); err != nil {
			return nil, err
		}
		if p.CallbackQueryID == "" {
			return nil, badRequest("callback_query_id is required")
		}
		if !b.s.Hub.Answer(p.CallbackQueryID, params) {
			return nil, badRequest("query is too old and response timeout expired or query ID is invalid")
		}
		return true, nil
	case "answerInlineQuery":
		var p struct {
			InlineQueryID string          `json:"inline_query_id"`
			Results       json.RawMessage `json:"results"`
		}
		if err := dec(&p); err != nil {
			return nil, err
		}
		if err := validInlineResults(p.Results); err != nil {
			return nil, err
		}
		if !b.s.Hub.Answer(p.InlineQueryID, params) {
			return nil, badRequest("query is too old and response timeout expired or query ID is invalid")
		}
		return true, nil
	case "setMyCommands":
		var p botapi.SetMyCommands
		if err := dec(&p); err != nil {
			return nil, err
		}
		return true, b.s.SetCommands(ctx, b.Bot.ID, p.Commands)
	case "getMyCommands":
		bot, _, err := b.s.Store.Bot(ctx, b.Bot.ID)
		if err != nil {
			return nil, err
		}
		if bot.Commands == nil {
			return []botapi.BotCommand{}, nil
		}
		return bot.Commands, nil
	case "deleteMyCommands":
		return true, b.s.SetCommands(ctx, b.Bot.ID, nil)
	case "getChat", "getChatMemberCount", "leaveChat":
		var p struct {
			ChatID botapi.ChatID `json:"chat_id"`
		}
		if err := dec(&p); err != nil {
			return nil, err
		}
		c, err := b.resolveChat(ctx, p.ChatID)
		if err != nil {
			return nil, err
		}
		switch method {
		case "getChatMemberCount":
			return len(b.s.memberIDs(ctx, c.ID)), nil
		case "leaveChat":
			if c.Type != ChatGroup {
				return nil, badRequest("chat is not a group")
			}
			return true, b.s.leaveAsBot(ctx, c, b.Bot)
		}
		return b.s.chatFor(ctx, c, b.Bot, b.s.users()), nil
	case "getChatMember":
		var p struct {
			ChatID botapi.ChatID `json:"chat_id"`
			UserID int64         `json:"user_id"`
		}
		if err := dec(&p); err != nil {
			return nil, err
		}
		c, err := b.resolveChat(ctx, p.ChatID)
		if err != nil {
			return nil, err
		}
		m, ok, err := b.s.Store.Member(ctx, c.ID, p.UserID)
		if err != nil {
			return nil, err
		}
		u := b.s.users().get(ctx, p.UserID)
		if !ok {
			return botapi.ChatMember{Status: botapi.ChatMemberStatusLeft, User: *apiUser(u)}, nil
		}
		return botapi.ChatMember{Status: m.Role, User: *apiUser(u)}, nil
	case "close", "logOut":
		return true, nil
	}
	return nil, errorf(ErrNotFound, "Not Found: method not found")
}

func validInlineResults(raw json.RawMessage) error {
	var rs []struct {
		Type                string `json:"type"`
		ID                  string `json:"id"`
		Title               string `json:"title"`
		InputMessageContent *struct {
			MessageText string `json:"message_text"`
		} `json:"input_message_content"`
	}
	if err := json.Unmarshal(raw, &rs); err != nil {
		return badRequest("results must be an array of InlineQueryResult")
	}
	if len(rs) > 50 {
		return badRequest("too many inline query results")
	}
	for _, r := range rs {
		if r.Type != "article" || r.ID == "" || r.Title == "" || r.InputMessageContent == nil || r.InputMessageContent.MessageText == "" {
			return badRequest("only InlineQueryResultArticle with id, title and input_message_content.message_text is supported")
		}
	}
	return nil
}

func (b *BotSession) getMe(ctx context.Context) botapi.User {
	u := apiUser(b.Bot)
	u.CanJoinGroups, u.SupportsInlineQueries = true, b.Bot.ID != BotFatherID
	return *u
}

// resolveChat maps a bot's chat_id to a chat it is in: a person's id is the private chat with that person, a
// negative id is a group.
func (b *BotSession) resolveChat(ctx context.Context, id botapi.ChatID) (Chat, error) {
	if id.IsUsername() {
		return Chat{}, badRequest("chat not found")
	}
	n := id.Int64()
	if n > 0 {
		c, ok, err := b.s.Store.PrivateChat(ctx, b.Bot.ID, n)
		if err != nil {
			return Chat{}, err
		}
		if !ok {
			return Chat{}, errorf(ErrForbidden, "bot can't initiate conversation with a user")
		}
		return c, nil
	}
	c, ok, err := b.s.Store.Chat(ctx, n)
	if err != nil {
		return Chat{}, err
	}
	if !ok {
		return Chat{}, badRequest("chat not found")
	}
	if _, member, err := b.s.Store.Member(ctx, c.ID, b.Bot.ID); err != nil || !member {
		if err != nil {
			return Chat{}, err
		}
		return Chat{}, errorf(ErrForbidden, "bot is not a member of the group chat")
	}
	return c, nil
}

func markupJSON(m botapi.ReplyMarkup) (inline *botapi.InlineKeyboardMarkup, keyboard string, set bool, err error) {
	switch v := m.(type) {
	case nil:
		return nil, "", false, nil
	case *botapi.InlineKeyboardMarkup:
		for _, row := range v.InlineKeyboard {
			for _, btn := range row {
				if btn.Text == "" {
					return nil, "", false, badRequest("inline keyboard button text is empty")
				}
				if len(btn.CallbackData) > 64 {
					return nil, "", false, badRequest("BUTTON_DATA_INVALID")
				}
				if btn.CallbackData == "" && btn.URL == "" && btn.SwitchInlineQuery == nil && btn.SwitchInlineQueryCurrentChat == nil && btn.CopyText == nil {
					return nil, "", false, badRequest("inline keyboard button must have callback_data, url, switch_inline_query* or copy_text")
				}
			}
		}
		return v, "", false, nil
	case *botapi.ReplyKeyboardMarkup:
		raw, _ := json.Marshal(v)
		return nil, string(raw), true, nil
	case *botapi.ReplyKeyboardRemove:
		return nil, "", true, nil
	case *botapi.ForceReply:
		return nil, "", false, nil
	}
	return nil, "", false, badRequest("unsupported reply_markup")
}

func (b *BotSession) sendMessage(ctx context.Context, p botapi.SendMessage) (*botapi.Message, error) {
	c, err := b.resolveChat(ctx, p.ChatID)
	if err != nil {
		return nil, err
	}
	text, err := checkText(p.Text)
	if err != nil {
		return nil, err
	}
	inline, keyboard, setKeyboard, err := markupJSON(p.ReplyMarkup)
	if err != nil {
		return nil, err
	}
	var replyTo int64
	if p.ReplyParameters != nil {
		if _, ok, _ := b.s.Store.Message(ctx, c.ID, p.ReplyParameters.MessageID); ok {
			replyTo = p.ReplyParameters.MessageID
		} else if !p.ReplyParameters.AllowSendingWithoutReply {
			return nil, badRequest("message to be replied not found")
		}
	}
	ents := p.Entities
	if ents == nil {
		ents = ParseEntities(text)
	}
	if setKeyboard {
		if err := b.s.Store.SetReplyKeyboard(ctx, c.ID, keyboard); err != nil {
			return nil, err
		}
		c.ReplyKeyboard = keyboard
	}
	msg := Message{FromID: b.Bot.ID, Text: text, Entities: ents, ReplyToID: replyTo, InlineMarkup: inline}
	b.sealSecrets(&msg)
	m, err := b.s.post(ctx, c, msg)
	if err != nil {
		return nil, err
	}
	if setKeyboard {
		b.s.publishKeyboard(ctx, c)
	}
	return b.s.render(ctx, c, m, b.Bot, b.s.users(), true), nil
}

func (s *Service) publishKeyboard(ctx context.Context, c Chat) {
	var raw json.RawMessage
	if c.ReplyKeyboard != "" {
		raw = json.RawMessage(c.ReplyKeyboard)
	}
	s.Hub.Publish(s.memberIDs(ctx, c.ID), Event{Type: "reply_keyboard", Data: map[string]any{"chat_id": c.ID, "reply_keyboard": raw}})
}

func (b *BotSession) ownMessage(ctx context.Context, chatID botapi.ChatID, msgID int64, inlineID string) (Chat, Message, error) {
	if inlineID != "" {
		return Chat{}, Message{}, badRequest("inline_message_id is not supported; edit by chat_id and message_id")
	}
	c, err := b.resolveChat(ctx, chatID)
	if err != nil {
		return Chat{}, Message{}, err
	}
	m, ok, err := b.s.Store.Message(ctx, c.ID, msgID)
	if err != nil {
		return Chat{}, Message{}, err
	}
	if !ok {
		return Chat{}, Message{}, badRequest("message to edit not found")
	}
	return c, m, nil
}

func (b *BotSession) editMessage(ctx context.Context, chatID botapi.ChatID, msgID int64, inlineID string, text *string, markup botapi.ReplyMarkup, keepMarkup bool) (*botapi.Message, error) {
	c, m, err := b.ownMessage(ctx, chatID, msgID, inlineID)
	if err != nil {
		return nil, err
	}
	if m.FromID != b.Bot.ID && m.ViaBotID != b.Bot.ID {
		return nil, badRequest("message can't be edited")
	}
	if text != nil && m.FromID != b.Bot.ID {
		return nil, badRequest("message can't be edited")
	}
	inline, _, setKeyboard, err := markupJSON(markup)
	if err != nil {
		return nil, err
	}
	if setKeyboard {
		return nil, badRequest("only inline keyboards can be edited")
	}
	changed := false
	if text != nil {
		t, err := checkText(*text)
		if err != nil {
			return nil, err
		}
		if t != m.Text {
			m.Text, m.Entities, changed = t, ParseEntities(t), true
			b.sealSecrets(&m)
		}
	}
	// editMessageText without reply_markup removes the inline keyboard, as in Telegram.
	if text == nil || markup != nil || m.InlineMarkup != nil {
		old, _ := json.Marshal(m.InlineMarkup)
		nw, _ := json.Marshal(inline)
		if string(old) != string(nw) {
			m.InlineMarkup, changed = inline, true
		}
	}
	if !changed {
		return nil, badRequest("message is not modified: specified new message content and reply markup are exactly the same as a current content and reply markup of the message")
	}
	m.EditedAt = b.s.now()
	if err := b.s.Store.UpdateMessage(ctx, m); err != nil {
		return nil, err
	}
	b.s.afterEdit(ctx, c, m, false)
	return b.s.render(ctx, c, m, b.Bot, b.s.users(), true), nil
}

func (b *BotSession) deleteMessage(ctx context.Context, chatID botapi.ChatID, msgID int64) error {
	c, m, err := b.ownMessage(ctx, chatID, msgID, "")
	if err != nil {
		return err
	}
	if m.FromID != b.Bot.ID {
		if mem, ok, _ := b.s.Store.Member(ctx, c.ID, b.Bot.ID); !ok || c.Type != ChatGroup || !isAdmin(mem) {
			return badRequest("message can't be deleted")
		}
	}
	return b.s.remove(ctx, c, m)
}

func (b *BotSession) chatAction(ctx context.Context, chatID botapi.ChatID, action string) error {
	c, err := b.resolveChat(ctx, chatID)
	if err != nil {
		return err
	}
	if action == "" {
		return badRequest("action is required")
	}
	b.s.Hub.Publish(b.s.memberIDs(ctx, c.ID), Event{Type: "chat_action", Data: map[string]any{"chat_id": c.ID, "user": viewUser(b.Bot), "action": action}})
	return nil
}

func (s *Service) leaveAsBot(ctx context.Context, c Chat, bot User) error {
	if _, err := s.post(ctx, c, Message{FromID: bot.ID, Service: ServiceMemberLeft, ServiceUser: bot.ID}); err != nil {
		return err
	}
	if err := s.Store.DeleteMember(ctx, c.ID, bot.ID); err != nil {
		return err
	}
	s.publishChat(ctx, c)
	return nil
}

// ---- updates: queue, long polling, webhooks ------------------------------------------------------------------

// deliver queues an update for a bot: system bots handle it in-process, webhook bots get a push, polling bots wake up.
func (s *Service) deliver(ctx context.Context, botID int64, u botapi.Update) {
	if sys, ok := s.systems[botID]; ok {
		if sess, err := s.Session(ctx, botID); err == nil {
			sys.HandleUpdate(ctx, sess, u)
		}
		return
	}
	if _, err := s.Store.EnqueueUpdate(ctx, botID, u); err != nil {
		s.Log.Error("enqueue update", "bot", botID, "error", err)
		return
	}
	s.Hub.Wake(botID)
	if b, ok, _ := s.Store.Bot(ctx, botID); ok && b.WebhookURL != "" {
		s.startPusher(ctx, botID)
	}
}

func (b *BotSession) getUpdates(ctx context.Context, p botapi.GetUpdates) ([]json.RawMessage, error) {
	bot, _, err := b.s.Store.Bot(ctx, b.Bot.ID)
	if err != nil {
		return nil, err
	}
	if bot.WebhookURL != "" {
		return nil, errorf(ErrConflict, "can't use getUpdates method while webhook is active; use deleteWebhook to delete the webhook first")
	}
	if p.Offset > 0 {
		if err := b.s.Store.AckUpdates(ctx, b.Bot.ID, p.Offset); err != nil {
			return nil, err
		}
	}
	limit := p.Limit
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	timeout := time.Duration(min(max(p.Timeout, 0), 50)) * time.Second
	deadline := time.Now().Add(timeout)
	for {
		wake := b.s.Hub.WakeChan(b.Bot.ID)
		ups, err := b.s.Store.PendingUpdates(ctx, b.Bot.ID, limit)
		if err != nil {
			return nil, err
		}
		out := make([]json.RawMessage, 0, len(ups))
		for _, u := range ups {
			if len(p.AllowedUpdates) == 0 || contains(p.AllowedUpdates, u.Kind) {
				out = append(out, u.Payload)
			}
		}
		if len(out) > 0 || time.Now().After(deadline) {
			return out, nil
		}
		t := time.NewTimer(time.Until(deadline))
		select {
		case <-wake:
		case <-t.C:
		case <-ctx.Done():
			t.Stop()
			return out, nil
		}
		t.Stop()
	}
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// WebhookAllowed: https anywhere, or plain http to a loopback host (a bot server on this machine).
func WebhookAllowed(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		h := u.Hostname()
		return h == "127.0.0.1" || h == "localhost" || h == "::1"
	}
	return false
}

func (b *BotSession) setWebhook(ctx context.Context, p botapi.SetWebhook) error {
	bot, _, err := b.s.Store.Bot(ctx, b.Bot.ID)
	if err != nil {
		return err
	}
	if p.URL == "" {
		return b.deleteWebhook(ctx, p.DropPendingUpdates)
	}
	if !WebhookAllowed(p.URL) {
		return badRequest("bad webhook: an HTTPS URL must be provided (plain http only to 127.0.0.1/localhost)")
	}
	if len(p.SecretToken) > 256 {
		return badRequest("secret token is too long")
	}
	bot.WebhookURL, bot.WebhookSecret, bot.WebhookError = p.URL, p.SecretToken, ""
	if p.DropPendingUpdates {
		if err := b.s.Store.DeleteAllUpdates(ctx, bot.UserID); err != nil {
			return err
		}
	}
	if err := b.s.Store.UpdateBot(ctx, bot); err != nil {
		return err
	}
	b.s.Hub.Wake(bot.UserID) // a waiting getUpdates returns
	b.s.startPusher(ctx, bot.UserID)
	return nil
}

func (b *BotSession) deleteWebhook(ctx context.Context, drop bool) error {
	bot, _, err := b.s.Store.Bot(ctx, b.Bot.ID)
	if err != nil {
		return err
	}
	bot.WebhookURL, bot.WebhookSecret, bot.WebhookError = "", "", ""
	if drop {
		if err := b.s.Store.DeleteAllUpdates(ctx, bot.UserID); err != nil {
			return err
		}
	}
	return b.s.Store.UpdateBot(ctx, bot)
}

func (b *BotSession) webhookInfo(ctx context.Context) (botapi.WebhookInfo, error) {
	bot, _, err := b.s.Store.Bot(ctx, b.Bot.ID)
	if err != nil {
		return botapi.WebhookInfo{}, err
	}
	n, err := b.s.Store.CountUpdates(ctx, bot.UserID)
	if err != nil {
		return botapi.WebhookInfo{}, err
	}
	info := botapi.WebhookInfo{URL: bot.WebhookURL, PendingUpdateCount: n, MaxConnections: 1}
	if bot.WebhookError != "" {
		info.LastErrorMessage = bot.WebhookError
	}
	return info, nil
}

// ResumeWebhooks restarts delivery to every webhook bot (after a restart).
func (s *Service) ResumeWebhooks(ctx context.Context) {
	bots, err := s.Store.WebhookBots(ctx)
	if err != nil {
		return
	}
	for _, b := range bots {
		s.startPusher(ctx, b.UserID)
	}
}

// startPusher runs one goroutine per webhook bot that posts queued updates in order until the queue is empty.
func (s *Service) startPusher(ctx context.Context, botID int64) {
	if _, running := s.pushing.LoadOrStore(botID, struct{}{}); running {
		return
	}
	ctx = context.WithoutCancel(ctx)
	go func() {
		defer s.pushing.Delete(botID)
		backoff := time.Second
		for {
			bot, ok, err := s.Store.Bot(ctx, botID)
			if err != nil || !ok || bot.WebhookURL == "" {
				return
			}
			ups, err := s.Store.PendingUpdates(ctx, botID, 1)
			if err != nil || len(ups) == 0 {
				return
			}
			if err := s.push(ctx, bot, ups[0].Payload); err != nil {
				bot.WebhookError = RedactToken(err.Error())
				_ = s.Store.UpdateBot(ctx, bot)
				time.Sleep(backoff)
				backoff = min(backoff*2, 30*time.Second)
				continue
			}
			backoff = time.Second
			_ = s.Store.DeleteUpdate(ctx, botID, ups[0].ID)
		}
	}()
}

func (s *Service) push(ctx context.Context, bot Bot, payload json.RawMessage) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, bot.WebhookURL, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if bot.WebhookSecret != "" {
		req.Header.Set("X-Telegram-Bot-Api-Secret-Token", bot.WebhookSecret)
	}
	res, err := s.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("connection failed: %w", err)
	}
	_ = res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("wrong response from the webhook: %d", res.StatusCode)
	}
	return nil
}

// sealSecrets keeps bot tokens a system bot (BotFather) issues out of the database: the stored text has them
// redacted, and the full text reaches the people in the chat once, in the live event (like the host token, shown
// only when issued). /token issues a new one.
func (b *BotSession) sealSecrets(m *Message) {
	if _, system := b.s.systems[b.Bot.ID]; !system {
		return
	}
	if red := RedactToken(m.Text); red != m.Text {
		m.Reveal = m.Text
		m.Text = strings.ReplaceAll(red, ":***", ":*** (shown once, use /token for a new one)")
		m.Entities = ParseEntities(m.Text)
	}
}
