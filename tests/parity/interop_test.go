package parity

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// The interop suite: the real github.com/go-telegram/bot client against every server in servers. Each case runs on
// a fresh server; a case is the contract of one method or update type (contracts/botapi.yaml), so a new transport
// gets the whole suite by implementing Peer.

type interopCase struct {
	name string
	// covers lists the contract items (methods, update types, error codes) the case checks; TestContractCoverage
	// keeps it in step with contracts/botapi.yaml.
	covers []string
	run    func(t *testing.T, p Peer)
}

func TestInterop(t *testing.T) {
	for _, s := range servers {
		t.Run(s.name, func(t *testing.T) {
			for _, c := range interopCases {
				t.Run(c.name, func(t *testing.T) {
					c.run(t, s.new(t))
				})
			}
		})
	}
}

// client is a go-telegram/bot instance pointed at a peer, collecting the updates and poller errors it sees.
type client struct {
	*tgbot.Bot
	updates chan *models.Update
	mu      sync.Mutex
	errs    []error
}

func connect(t *testing.T, p Peer, opts ...tgbot.Option) *client {
	t.Helper()
	c := &client{updates: make(chan *models.Update, 64)}
	all := []tgbot.Option{
		tgbot.WithServerURL(p.URL()),
		// pollTimeout 2s: getUpdates asks for timeout=1.
		tgbot.WithHTTPClient(2*time.Second, &http.Client{Timeout: 10 * time.Second}),
		tgbot.WithDefaultHandler(func(_ context.Context, _ *tgbot.Bot, u *models.Update) { c.updates <- u }),
		tgbot.WithErrorsHandler(func(err error) { c.mu.Lock(); c.errs = append(c.errs, err); c.mu.Unlock() }),
		tgbot.WithNotAsyncHandlers(),
	}
	b, err := tgbot.New(p.Token(), append(all, opts...)...)
	if err != nil {
		t.Fatalf("%s: go-telegram/bot New (getMe): %v", p.Name(), err)
	}
	c.Bot = b
	return c
}

// poll starts the library's own getUpdates loop until the test ends.
func (c *client) poll(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { c.Start(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
}

func (c *client) next(t *testing.T, what string, match func(*models.Update) bool) *models.Update {
	t.Helper()
	deadline := time.After(8 * time.Second)
	for {
		select {
		case u := <-c.updates:
			if match(u) {
				return u
			}
		case <-deadline:
			t.Fatalf("no %s update", what)
			return nil
		}
	}
}

func (c *client) quiet(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case u := <-c.updates:
		t.Fatalf("unexpected update %+v", u)
	case <-time.After(d):
	}
}

func (c *client) pollErrors() []error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]error(nil), c.errs...)
}

func ctxT(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// wantErr checks the go-telegram/bot error class, which the library derives from error_code in the envelope.
func wantErr(t *testing.T, what string, err, class error) {
	t.Helper()
	if !errors.Is(err, class) {
		t.Fatalf("%s: got %v, want %v", what, err, class)
	}
}

// say makes the person write and returns the message update the bot gets.
func say(t *testing.T, p Peer, c *client, text string) *models.Message {
	t.Helper()
	p.Say(t, text)
	return c.next(t, "message", func(u *models.Update) bool { return u.Message != nil && u.Message.Text == text }).Message
}

func ptr[T any](v T) *T { return &v }

var interopCases = []interopCase{
	{"getMe", []string{"getMe"}, func(t *testing.T, p Peer) {
		c := connect(t, p)
		me, err := c.GetMe(ctxT(t))
		if err != nil {
			t.Fatal(err)
		}
		if !me.IsBot || me.Username != parityUsername || me.FirstName == "" || me.ID == 0 || c.ID() != me.ID {
			t.Fatalf("getMe = %+v", me)
		}
		// Method names are case-insensitive, as in Telegram.
		for _, m := range []string{"getme", "GETME"} {
			res, err := http.Post(p.URL()+"/bot"+p.Token()+"/"+m, "application/json", strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			_ = res.Body.Close()
			if res.StatusCode != http.StatusOK {
				t.Fatalf("%s: HTTP %d, want 200", m, res.StatusCode)
			}
		}
	}},

	{"sendMessage/text-and-reply", []string{"sendMessage", "sendMessage.reply_parameters", "update.message"}, func(t *testing.T, p Peer) {
		c := connect(t, p)
		c.poll(t)
		in := say(t, p, c, "hello bot")
		if in.Chat.ID != p.Person() || in.From == nil || in.From.ID != p.Person() || in.From.IsBot || in.Date == 0 || in.Chat.Type != models.ChatTypePrivate {
			t.Fatalf("incoming message = %+v from %+v", in, in.From)
		}
		ctx := ctxT(t)
		// Numeric- and boolean-looking text must stay text (go-telegram/bot sends every field as a form value).
		for _, text := range []string{"42", "true", "{not json", "Привет, 世界 👋"} {
			m, err := c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: p.Person(), Text: text})
			if err != nil {
				t.Fatalf("sendMessage %q: %v", text, err)
			}
			if m.Text != text || m.ID == 0 || m.Chat.ID != p.Person() || m.From == nil || !m.From.IsBot || m.Date == 0 {
				t.Fatalf("sendMessage %q = %+v", text, m)
			}
		}
		r, err := c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: p.Person(), Text: "re", ReplyParameters: &models.ReplyParameters{MessageID: in.ID}})
		if err != nil {
			t.Fatal(err)
		}
		if r.ReplyToMessage == nil || r.ReplyToMessage.ID != in.ID || r.ReplyToMessage.Text != "hello bot" {
			t.Fatalf("reply_to_message = %+v", r.ReplyToMessage)
		}
		_, err = c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: p.Person(), Text: "re", ReplyParameters: &models.ReplyParameters{MessageID: 987654}})
		wantErr(t, "reply to a missing message", err, tgbot.ErrorBadRequest)
		if _, err := c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: p.Person(), Text: "re", ReplyParameters: &models.ReplyParameters{MessageID: 987654, AllowSendingWithoutReply: true}}); err != nil {
			t.Fatalf("allow_sending_without_reply: %v", err)
		}
		_, err = c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: p.Person(), Text: ""})
		wantErr(t, "empty text", err, tgbot.ErrorBadRequest)
	}},

	{"sendMessage/keyboards", []string{"sendMessage.reply_markup", "InlineKeyboardMarkup", "ReplyKeyboardMarkup", "ReplyKeyboardRemove", "ForceReply"}, func(t *testing.T, p Peer) {
		c := connect(t, p)
		c.poll(t)
		say(t, p, c, "/start")
		ctx := ctxT(t)
		inline := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
			{{Text: "Yes", CallbackData: "yes"}, {Text: "Site", URL: "https://example.com/"}},
			{{Text: "Share", SwitchInlineQuery: ptr("cats")}, {Text: "Here", SwitchInlineQueryCurrentChat: ptr("")}},
			{{Text: "Copy", CopyText: &models.CopyTextButton{Text: "code-123"}}},
		}}
		m, err := c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: p.Person(), Text: "inline", ReplyMarkup: inline})
		if err != nil {
			t.Fatal(err)
		}
		if m.ReplyMarkup == nil || len(m.ReplyMarkup.InlineKeyboard) != 3 {
			t.Fatalf("reply_markup = %+v", m.ReplyMarkup)
		}
		got := m.ReplyMarkup.InlineKeyboard
		if got[0][0].CallbackData != "yes" || got[0][1].URL != "https://example.com/" || got[1][0].SwitchInlineQuery == nil || *got[1][0].SwitchInlineQuery != "cats" ||
			got[1][1].SwitchInlineQueryCurrentChat == nil || got[2][0].CopyText == nil || got[2][0].CopyText.Text != "code-123" {
			t.Fatalf("inline keyboard round trip = %+v", got)
		}
		for name, mk := range map[string]models.ReplyMarkup{
			"ReplyKeyboardMarkup": &models.ReplyKeyboardMarkup{Keyboard: [][]models.KeyboardButton{{{Text: "A"}, {Text: "B"}}}, ResizeKeyboard: true, IsPersistent: true},
			"ReplyKeyboardRemove": &models.ReplyKeyboardRemove{RemoveKeyboard: true},
			"ForceReply":          &models.ForceReply{ForceReply: true, InputFieldPlaceholder: "answer"},
		} {
			m, err := c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: p.Person(), Text: name, ReplyMarkup: mk})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if m.ReplyMarkup != nil {
				t.Fatalf("%s: a sent message carries only inline keyboards, got %+v", name, m.ReplyMarkup)
			}
		}
		_, err = c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: p.Person(), Text: "x", ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "no action"}}}}})
		wantErr(t, "a button without an action", err, tgbot.ErrorBadRequest)
		_, err = c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: p.Person(), Text: "x", ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "long", CallbackData: strings.Repeat("d", 65)}}}}})
		wantErr(t, "callback_data over 64 bytes", err, tgbot.ErrorBadRequest)
	}},

	{"edit-and-delete", []string{"editMessageText", "editMessageReplyMarkup", "deleteMessage", "editMessageText.inline_message_id", "editMessageReplyMarkup.inline_message_id"}, func(t *testing.T, p Peer) {
		c := connect(t, p)
		c.poll(t)
		say(t, p, c, "/start")
		ctx := ctxT(t)
		kb := &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "A", CallbackData: "a"}}}}
		m, err := c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: p.Person(), Text: "v1", ReplyMarkup: kb})
		if err != nil {
			t.Fatal(err)
		}
		e, err := c.EditMessageReplyMarkup(ctx, &tgbot.EditMessageReplyMarkupParams{ChatID: p.Person(), MessageID: m.ID,
			ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "B", CallbackData: "b"}}}}})
		if err != nil {
			t.Fatal(err)
		}
		if e.ID != m.ID || e.ReplyMarkup == nil || e.ReplyMarkup.InlineKeyboard[0][0].CallbackData != "b" || e.EditDate == 0 {
			t.Fatalf("editMessageReplyMarkup = %+v", e)
		}
		e, err = c.EditMessageText(ctx, &tgbot.EditMessageTextParams{ChatID: p.Person(), MessageID: m.ID, Text: "v2", ReplyMarkup: kb})
		if err != nil {
			t.Fatal(err)
		}
		if e.Text != "v2" || e.ReplyMarkup == nil || e.ReplyMarkup.InlineKeyboard[0][0].CallbackData != "a" {
			t.Fatalf("editMessageText with reply_markup = %+v", e)
		}
		// As in Telegram, editMessageText without reply_markup removes the inline keyboard.
		e, err = c.EditMessageText(ctx, &tgbot.EditMessageTextParams{ChatID: p.Person(), MessageID: m.ID, Text: "v3"})
		if err != nil {
			t.Fatal(err)
		}
		if e.Text != "v3" || e.ReplyMarkup != nil {
			t.Fatalf("editMessageText without reply_markup kept %+v", e.ReplyMarkup)
		}
		_, err = c.EditMessageText(ctx, &tgbot.EditMessageTextParams{ChatID: p.Person(), MessageID: m.ID, Text: "v3"})
		wantErr(t, "message is not modified", err, tgbot.ErrorBadRequest)
		_, err = c.EditMessageText(ctx, &tgbot.EditMessageTextParams{ChatID: p.Person(), MessageID: 987654, Text: "x"})
		wantErr(t, "edit a missing message", err, tgbot.ErrorBadRequest)
		_, err = c.EditMessageText(ctx, &tgbot.EditMessageTextParams{InlineMessageID: "inline-1", Text: "x"})
		wantErr(t, "inline_message_id is rejected", err, tgbot.ErrorBadRequest)
		_, err = c.EditMessageReplyMarkup(ctx, &tgbot.EditMessageReplyMarkupParams{InlineMessageID: "inline-1", ReplyMarkup: kb})
		wantErr(t, "inline_message_id is rejected (reply markup)", err, tgbot.ErrorBadRequest)
		ok, err := c.DeleteMessage(ctx, &tgbot.DeleteMessageParams{ChatID: p.Person(), MessageID: m.ID})
		if err != nil || !ok {
			t.Fatalf("deleteMessage = %v %v", ok, err)
		}
		_, err = c.DeleteMessage(ctx, &tgbot.DeleteMessageParams{ChatID: p.Person(), MessageID: m.ID})
		wantErr(t, "delete twice", err, tgbot.ErrorBadRequest)
		_, err = c.EditMessageText(ctx, &tgbot.EditMessageTextParams{ChatID: p.Person(), MessageID: m.ID, Text: "gone"})
		wantErr(t, "edit a deleted message", err, tgbot.ErrorBadRequest)
	}},

	{"callback_query", []string{"answerCallbackQuery", "update.callback_query"}, func(t *testing.T, p Peer) {
		c := connect(t, p)
		c.poll(t)
		say(t, p, c, "/start")
		ctx := ctxT(t)
		m, err := c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: p.Person(), Text: "pick",
			ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Yes", CallbackData: "yes"}}}}})
		if err != nil {
			t.Fatal(err)
		}
		wait := p.Press(t, int64(m.ID), "yes")
		u := c.next(t, "callback_query", func(u *models.Update) bool { return u.CallbackQuery != nil })
		q := u.CallbackQuery
		if q.Data != "yes" || q.ID == "" || q.From.ID != p.Person() || q.ChatInstance == "" || q.Message.Message == nil || q.Message.Message.ID != m.ID {
			t.Fatalf("callback_query = %+v (message %+v)", q, q.Message.Message)
		}
		ok, err := c.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{CallbackQueryID: q.ID, Text: "Saved", ShowAlert: true})
		if err != nil || !ok {
			t.Fatalf("answerCallbackQuery = %v %v", ok, err)
		}
		if text, observable := wait(); observable && text != "Saved" {
			t.Fatalf("the person saw %q", text)
		}
		_, err = c.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{CallbackQueryID: "no-such-query", Text: "x"})
		wantErr(t, "unknown callback_query_id", err, tgbot.ErrorBadRequest)
	}},

	{"inline_query", []string{"answerInlineQuery", "update.inline_query"}, func(t *testing.T, p Peer) {
		c := connect(t, p)
		c.poll(t)
		ctx := ctxT(t)
		wait := p.Inline(t, "cats")
		u := c.next(t, "inline_query", func(u *models.Update) bool { return u.InlineQuery != nil })
		q := u.InlineQuery
		if q.Query != "cats" || q.ID == "" || q.From == nil || q.From.ID != p.Person() {
			t.Fatalf("inline_query = %+v", q)
		}
		_, err := c.AnswerInlineQuery(ctx, &tgbot.AnswerInlineQueryParams{InlineQueryID: q.ID, Results: []models.InlineQueryResult{
			&models.InlineQueryResultPhoto{ID: "p1", PhotoURL: "https://example.com/a.jpg", ThumbnailURL: "https://example.com/t.jpg"},
		}})
		wantErr(t, "a non-article result", err, tgbot.ErrorBadRequest)
		ok, err := c.AnswerInlineQuery(ctx, &tgbot.AnswerInlineQueryParams{InlineQueryID: q.ID, Results: []models.InlineQueryResult{
			&models.InlineQueryResultArticle{ID: "a1", Title: "Cats!", InputMessageContent: &models.InputTextMessageContent{MessageText: "🐱 cats"}},
		}})
		if err != nil || !ok {
			t.Fatalf("answerInlineQuery = %v %v", ok, err)
		}
		if answered, observable := wait(); observable && !answered {
			t.Fatal("the person got no results")
		}
		_, err = c.AnswerInlineQuery(ctx, &tgbot.AnswerInlineQueryParams{InlineQueryID: "no-such-query", Results: []models.InlineQueryResult{
			&models.InlineQueryResultArticle{ID: "a1", Title: "x", InputMessageContent: &models.InputTextMessageContent{MessageText: "x"}},
		}})
		wantErr(t, "unknown inline_query_id", err, tgbot.ErrorBadRequest)
	}},

	{"sendChatAction", []string{"sendChatAction"}, func(t *testing.T, p Peer) {
		c := connect(t, p)
		c.poll(t)
		say(t, p, c, "/start")
		ok, err := c.SendChatAction(ctxT(t), &tgbot.SendChatActionParams{ChatID: p.Person(), Action: models.ChatActionTyping})
		if err != nil || !ok {
			t.Fatalf("sendChatAction = %v %v", ok, err)
		}
		_, err = c.SendChatAction(ctxT(t), &tgbot.SendChatActionParams{ChatID: p.Stranger(), Action: models.ChatActionTyping})
		wantErr(t, "sendChatAction to a stranger", err, tgbot.ErrorForbidden)
	}},

	{"commands", []string{"setMyCommands", "getMyCommands", "deleteMyCommands"}, func(t *testing.T, p Peer) {
		c := connect(t, p)
		ctx := ctxT(t)
		if cmds, err := c.GetMyCommands(ctx, &tgbot.GetMyCommandsParams{}); err != nil || len(cmds) != 0 {
			t.Fatalf("getMyCommands before set = %v %v", cmds, err)
		}
		want := []models.BotCommand{{Command: "start", Description: "begin"}, {Command: "help", Description: "how"}}
		if ok, err := c.SetMyCommands(ctx, &tgbot.SetMyCommandsParams{Commands: want}); err != nil || !ok {
			t.Fatalf("setMyCommands = %v %v", ok, err)
		}
		got, err := c.GetMyCommands(ctx, &tgbot.GetMyCommandsParams{})
		if err != nil || len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
			t.Fatalf("getMyCommands = %+v %v", got, err)
		}
		_, err = c.SetMyCommands(ctx, &tgbot.SetMyCommandsParams{Commands: []models.BotCommand{{Command: "Bad Command", Description: "x"}}})
		wantErr(t, "an invalid command", err, tgbot.ErrorBadRequest)
		if ok, err := c.DeleteMyCommands(ctx, &tgbot.DeleteMyCommandsParams{}); err != nil || !ok {
			t.Fatalf("deleteMyCommands = %v %v", ok, err)
		}
		if cmds, err := c.GetMyCommands(ctx, &tgbot.GetMyCommandsParams{}); err != nil || len(cmds) != 0 {
			t.Fatalf("getMyCommands after delete = %v %v", cmds, err)
		}
	}},

	{"getUpdates/offset-and-edited", []string{"getUpdates", "getUpdates.offset", "getUpdates.timeout", "update.edited_message"}, func(t *testing.T, p Peer) {
		c := connect(t, p)
		c.poll(t)
		in := say(t, p, c, "first")
		p.Edit(t, int64(in.ID), "first, edited")
		u := c.next(t, "edited_message", func(u *models.Update) bool { return u.EditedMessage != nil })
		if e := u.EditedMessage; e.ID != in.ID || e.Text != "first, edited" || e.EditDate == 0 || e.Chat.ID != p.Person() {
			t.Fatalf("edited_message = %+v", e)
		}
		say(t, p, c, "second")
		// The poller acknowledges with offset = last update_id + 1: nothing is delivered twice.
		c.quiet(t, 2500*time.Millisecond)
	}},

	{"getUpdates/allowed_updates", []string{"getUpdates.allowed_updates"}, func(t *testing.T, p Peer) {
		c := connect(t, p, tgbot.WithAllowedUpdates(tgbot.AllowedUpdates{models.AllowedUpdateCallbackQuery}))
		ctx := ctxT(t)
		m0 := p.Say(t, "/start")
		_ = m0
		m, err := c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: p.Person(), Text: "pick",
			ReplyMarkup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Go", CallbackData: "go"}}}}})
		if err != nil {
			t.Fatal(err)
		}
		c.poll(t)
		p.Say(t, "filtered out")
		wait := p.Press(t, int64(m.ID), "go")
		u := <-c.updates
		if u.CallbackQuery == nil || u.CallbackQuery.Data != "go" {
			t.Fatalf("allowed_updates=[callback_query] delivered %+v", u)
		}
		// Answer it so the press does not wait for the answer timeout.
		if _, err := c.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{CallbackQueryID: u.CallbackQuery.ID}); err != nil {
			t.Fatal(err)
		}
		wait()
	}},

	{"my_chat_member", []string{"update.my_chat_member"}, func(t *testing.T, p Peer) {
		c := connect(t, p)
		c.poll(t)
		chatID, status := p.Member(t)
		u := c.next(t, "my_chat_member", func(u *models.Update) bool { return u.MyChatMember != nil })
		mc := u.MyChatMember
		if mc.Chat.ID != chatID || string(mc.NewChatMember.Type) != status || mc.Date == 0 {
			t.Fatalf("my_chat_member = %+v", mc)
		}
		if mc.NewChatMember.Type == models.ChatMemberTypeMember && (mc.NewChatMember.Member == nil || mc.NewChatMember.Member.User == nil || mc.NewChatMember.Member.User.ID != c.ID()) {
			t.Fatalf("new_chat_member.user is not the bot: %+v", mc.NewChatMember.Member)
		}
	}},

	{"webhook", []string{"setWebhook", "deleteWebhook", "getWebhookInfo", "setWebhook.secret_token", "error.409"}, func(t *testing.T, p Peer) {
		ctx := ctxT(t)
		const secret = "parity-secret_123"
		got := make(chan *models.Update, 8)
		hook, err := tgbot.New(p.Token(), tgbot.WithServerURL(p.URL()), tgbot.WithSkipGetMe(), tgbot.WithWebhookSecretToken(secret),
			tgbot.WithDefaultHandler(func(_ context.Context, _ *tgbot.Bot, u *models.Update) { got <- u }))
		if err != nil {
			t.Fatal(err)
		}
		hctx, stop := context.WithCancel(context.Background())
		t.Cleanup(stop)
		go hook.StartWebhook(hctx)
		srv := httptest.NewServer(hook.WebhookHandler())
		t.Cleanup(srv.Close)

		c := connect(t, p)
		if ok, err := c.SetWebhook(ctx, &tgbot.SetWebhookParams{URL: srv.URL + "/hook", SecretToken: secret}); err != nil || !ok {
			t.Fatalf("setWebhook = %v %v", ok, err)
		}
		info, err := c.GetWebhookInfo(ctx)
		if err != nil || info.URL != srv.URL+"/hook" {
			t.Fatalf("getWebhookInfo = %+v %v", info, err)
		}
		// go-telegram/bot's handler drops a request whose X-Telegram-Bot-Api-Secret-Token differs.
		p.Say(t, "via webhook")
		select {
		case u := <-got:
			if u.Message == nil || u.Message.Text != "via webhook" {
				t.Fatalf("webhook update = %+v", u)
			}
		case <-time.After(8 * time.Second):
			t.Fatal("the webhook got no update (or the secret header did not match)")
		}
		// getUpdates while a webhook is set: 409, which the library's poller reports as ErrorConflict.
		c.poll(t)
		deadline := time.Now().Add(5 * time.Second)
		for !hasErr(c.pollErrors(), tgbot.ErrorConflict) {
			if time.Now().After(deadline) {
				t.Fatalf("getUpdates with a webhook: errors %v, want ErrorConflict", c.pollErrors())
			}
			time.Sleep(50 * time.Millisecond)
		}
		if ok, err := c.DeleteWebhook(ctx, &tgbot.DeleteWebhookParams{DropPendingUpdates: true}); err != nil || !ok {
			t.Fatalf("deleteWebhook = %v %v", ok, err)
		}
		if info, err := c.GetWebhookInfo(ctx); err != nil || info.URL != "" {
			t.Fatalf("getWebhookInfo after delete = %+v %v", info, err)
		}
		// Polling works again.
		say(t, p, c, "after webhook")
	}},

	{"errors", []string{"error.400", "error.401", "error.403", "error.404"}, func(t *testing.T, p Peer) {
		ctx := ctxT(t)
		bad, err := tgbot.New("1:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", tgbot.WithServerURL(p.URL()), tgbot.WithSkipGetMe())
		if err != nil {
			t.Fatal(err)
		}
		_, err = bad.GetMe(ctx)
		wantErr(t, "a wrong token", err, tgbot.ErrorUnauthorized)
		id, _, _ := strings.Cut(p.Token(), ":")
		wrongSecret, _ := tgbot.New(id+":wrong-secret-AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", tgbot.WithServerURL(p.URL()), tgbot.WithSkipGetMe())
		_, err = wrongSecret.GetMe(ctx)
		wantErr(t, "the right id with a wrong secret", err, tgbot.ErrorUnauthorized)

		c := connect(t, p)
		_, err = c.SendSticker(ctx, &tgbot.SendStickerParams{ChatID: p.Person(), Sticker: &models.InputFileString{Data: "CAACAgIAAxkBAAE"}})
		wantErr(t, "an unknown method", err, tgbot.ErrorNotFound)
		_, err = c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: p.Stranger(), Text: "hi"})
		wantErr(t, "a person who never wrote", err, tgbot.ErrorForbidden)
		_, err = c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: int64(-42), Text: "hi"})
		wantErr(t, "an unknown group", err, tgbot.ErrorBadRequest)
		_, err = c.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: "@nobody", Text: "hi"})
		wantErr(t, "a @username chat_id", err, tgbot.ErrorBadRequest)
	}},
}

func hasErr(errs []error, class error) bool {
	for _, e := range errs {
		if errors.Is(e, class) {
			return true
		}
	}
	return false
}

// messengerCases cover the methods only the messenger serves (contracts/botapi.yaml, on: [messenger]).
var messengerCases = []interopCase{
	{"chat-info", []string{"getChat", "getChatMember", "getChatMemberCount", "leaveChat", "close", "logOut"}, func(t *testing.T, p Peer) {
		c := connect(t, p)
		c.poll(t)
		say(t, p, c, "/start")
		ctx := ctxT(t)
		pc, err := c.GetChat(ctx, &tgbot.GetChatParams{ChatID: p.Person()})
		if err != nil || pc.ID != p.Person() || pc.Type != models.ChatTypePrivate {
			t.Fatalf("getChat(private) = %+v %v", pc, err)
		}
		group, _ := p.Member(t)
		gc, err := c.GetChat(ctx, &tgbot.GetChatParams{ChatID: group})
		if err != nil || gc.ID != group || gc.Type != models.ChatTypeGroup || gc.Title == "" {
			t.Fatalf("getChat(group) = %+v %v", gc, err)
		}
		if n, err := c.GetChatMemberCount(ctx, &tgbot.GetChatMemberCountParams{ChatID: group}); err != nil || n < 2 {
			t.Fatalf("getChatMemberCount = %d %v", n, err)
		}
		m, err := c.GetChatMember(ctx, &tgbot.GetChatMemberParams{ChatID: group, UserID: c.ID()})
		if err != nil || m.Type != models.ChatMemberTypeMember || m.Member == nil || m.Member.User == nil || m.Member.User.ID != c.ID() {
			t.Fatalf("getChatMember(bot) = %+v %v", m, err)
		}
		if ok, err := c.LeaveChat(ctx, &tgbot.LeaveChatParams{ChatID: group}); err != nil || !ok {
			t.Fatalf("leaveChat = %v %v", ok, err)
		}
		_, err = c.GetChat(ctx, &tgbot.GetChatParams{ChatID: group})
		wantErr(t, "getChat after leaveChat", err, tgbot.ErrorForbidden)
		if ok, err := c.Close(ctx); err != nil || !ok {
			t.Fatalf("close = %v %v", ok, err)
		}
		if ok, err := c.Logout(ctx); err != nil || !ok {
			t.Fatalf("logOut = %v %v", ok, err)
		}
	}},
}

func TestInteropMessengerOnly(t *testing.T) {
	for _, c := range messengerCases {
		t.Run("messenger/"+c.name, func(t *testing.T) { c.run(t, newMessengerPeer(t)) })
	}
}
