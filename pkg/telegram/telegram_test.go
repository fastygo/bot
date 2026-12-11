package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/link"
	"github.com/fastygo/bot/pkg/reliability"
	"github.com/fastygo/bot/pkg/syncgate"
	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func TestMapUpdateMessage(t *testing.T) {
	update := &models.Update{
		ID: 42,
		Message: &models.Message{
			ID:   7,
			Date: 1_700_000_000,
			Chat: models.Chat{ID: 99, Type: models.ChatTypePrivate, Title: "ignored"},
			From: &models.User{ID: 11, FirstName: "Ada", Username: "ada"},
			Text: "hello",
			Entities: []models.MessageEntity{
				{Type: models.MessageEntityTypeBotCommand, Offset: 0, Length: 6},
			},
		},
	}

	got := MapUpdate(update)
	if got.UpdateID != 42 || got.Message == nil {
		t.Fatalf("unexpected update: %#v", got)
	}
	if got.Message.MessageID != 7 || got.Message.Chat.ID != 99 || got.Message.Text != "hello" {
		t.Fatalf("unexpected message: %#v", got.Message)
	}
	if got.Message.From == nil || got.Message.From.Username != "ada" {
		t.Fatalf("unexpected sender: %#v", got.Message.From)
	}
	if got.Message.Date != 1_700_000_000 {
		t.Fatalf("unexpected date: %d", got.Message.Date)
	}
	if len(got.Message.Entities) != 1 || got.Message.Entities[0].Type != "bot_command" {
		t.Fatalf("unexpected entities: %#v", got.Message.Entities)
	}
}

func TestMapUpdateIncomingMedia(t *testing.T) {
	update := &models.Update{
		ID: 8,
		Message: &models.Message{
			ID:      1,
			Date:    10,
			Chat:    models.Chat{ID: 2, Type: models.ChatTypePrivate},
			Caption: "pic",
			Photo: []models.PhotoSize{
				{FileID: "p1", FileUniqueID: "u1", Width: 10, Height: 10, FileSize: 99},
			},
			Document: &models.Document{FileID: "d1", FileName: "a.pdf", MimeType: "application/pdf", FileSize: 12},
			Video:    &models.Video{FileID: "v1", Width: 1, Height: 2, Duration: 3, MimeType: "video/mp4", FileSize: 4},
			Audio:    &models.Audio{FileID: "a1", Duration: 5, Title: "t"},
			Voice:    &models.Voice{FileID: "vo1", Duration: 6},
		},
	}
	got := MapUpdate(update).Message
	if got == nil || got.Caption != "pic" || len(got.Photo) != 1 || got.Photo[0].FileID != "p1" {
		t.Fatalf("photo: %#v", got)
	}
	if got.Document == nil || got.Document.FileName != "a.pdf" {
		t.Fatalf("document: %#v", got.Document)
	}
	if got.Video == nil || got.Video.Duration != 3 || got.Audio == nil || got.Voice == nil {
		t.Fatalf("media: %#v", got)
	}
}

func TestMapUpdateCallbackQuery(t *testing.T) {
	update := &models.Update{
		ID: 43,
		CallbackQuery: &models.CallbackQuery{
			ID:   "callback-id",
			From: models.User{ID: 12, FirstName: "Grace"},
			Data: "settings",
			Message: models.MaybeInaccessibleMessage{
				Message: &models.Message{
					ID:   8,
					Date: 1_700_000_001,
					Chat: models.Chat{ID: 100, Type: models.ChatTypePrivate},
				},
			},
		},
	}

	got := MapUpdate(update)
	if got.CallbackQuery == nil {
		t.Fatal("expected callback query")
	}
	if got.CallbackQuery.ID != "callback-id" || got.CallbackQuery.Data != "settings" {
		t.Fatalf("unexpected callback: %#v", got.CallbackQuery)
	}
	if got.CallbackQuery.From.ID != 12 || got.CallbackQuery.Message == nil || got.CallbackQuery.Message.Chat.ID != 100 {
		t.Fatalf("unexpected callback mapping: %#v", got.CallbackQuery)
	}
}

func TestMapUpdateCallbackQueryInlineMessage(t *testing.T) {
	got := MapUpdate(&models.Update{
		ID: 44,
		CallbackQuery: &models.CallbackQuery{
			ID:              "cb-inline",
			From:            models.User{ID: 1, FirstName: "A"},
			Data:            "x",
			InlineMessageID: "IM-99",
		},
	})
	if got.CallbackQuery == nil || got.CallbackQuery.Message != nil {
		t.Fatalf("expected nil message: %#v", got.CallbackQuery)
	}
	if got.CallbackQuery.InlineMessageID != "IM-99" {
		t.Fatalf("inline_message_id: %#v", got.CallbackQuery)
	}
	ctx := engine.NewContext(got)
	if ctx.ChatID != 0 || ctx.InlineMessageID != "IM-99" {
		t.Fatalf("engine context: %+v", ctx)
	}
}

func TestMapUpdateInaccessibleCallbackMessage(t *testing.T) {
	got := MapUpdate(&models.Update{
		CallbackQuery: &models.CallbackQuery{
			ID:   "cb",
			From: models.User{ID: 4, FirstName: "D"},
			Data: "d",
			Message: models.MaybeInaccessibleMessage{
				InaccessibleMessage: &models.InaccessibleMessage{
					Chat:      models.Chat{ID: 77, Type: models.ChatTypePrivate},
					MessageID: 3,
					Date:      0,
				},
			},
		},
	})
	if got.CallbackQuery == nil || got.CallbackQuery.Message == nil {
		t.Fatal("expected inaccessible message mapping")
	}
	if got.CallbackQuery.Message.Chat.ID != 77 || got.CallbackQuery.Message.MessageID != 3 {
		t.Fatalf("inaccessible: %#v", got.CallbackQuery.Message)
	}
	ctx := engine.NewContext(got)
	if ctx.ChatID != 77 {
		t.Fatalf("engine ChatID = %d", ctx.ChatID)
	}
}

func TestMapUpdateChosenInlineResult(t *testing.T) {
	got := MapUpdate(&models.Update{
		ChosenInlineResult: &models.ChosenInlineResult{
			ResultID:        "r1",
			From:            models.User{ID: 2, FirstName: "B"},
			InlineMessageID: "im",
			Query:           "q",
		},
	})
	if got.ChosenInlineResult == nil || got.ChosenInlineResult.ResultID != "r1" || got.ChosenInlineResult.Query != "q" {
		t.Fatalf("chosen: %#v", got.ChosenInlineResult)
	}
}

func TestMapUpdateNil(t *testing.T) {
	if got := MapUpdate(nil); got.UpdateID != 0 || got.Message != nil {
		t.Fatalf("nil update: %+v", got)
	}
}

func TestTransportBlocksBeforeHandlingUntilSynced(t *testing.T) {
	handled := false
	engineBot := engine.New(func(_ context.Context, _ *engine.Context) error {
		handled = true
		return nil
	})
	transport := New(syncgate.New(syncgate.State{}), engineBot)

	err := transport.Process(context.Background(), nil, &models.Update{
		Message: &models.Message{Chat: models.Chat{ID: 1, Type: models.ChatTypePrivate}, Text: "hello"},
	})
	if err == nil {
		t.Fatal("expected unsynced transport to reject the update")
	}
	if handled {
		t.Fatal("engine handled update before synchronization")
	}
}

func TestApplyOutgoingNilBot(t *testing.T) {
	err := ApplyOutgoing(context.Background(), nil, []botapi.OutgoingMessage{botapi.OutgoingText(1, "x", nil)})
	if err == nil || !strings.Contains(err.Error(), "bot is nil") {
		t.Fatalf("err = %v", err)
	}
}

func TestApplyOutgoingTextParseModeAndEditInline(t *testing.T) {
	api := newFakeAPI(t)
	bot := testBot(t, api)
	err := ApplyOutgoing(context.Background(), bot, []botapi.OutgoingMessage{
		{
			Kind:      botapi.OutgoingMessageKind,
			ChatID:    7,
			Text:      "<b>hi</b>",
			ParseMode: botapi.ParseModeHTML,
		},
		botapi.OutgoingEditInline("im-1", "edited", nil),
		botapi.OutgoingCallback("cb", "ok", true),
		botapi.OutgoingInline("iq", []botapi.InlineResult{
			botapi.InlineArticle("1", "Title", "Body"),
			botapi.InlinePhotoURL("2", "https://example/p.jpg", "https://example/t.jpg"),
			botapi.InlineCachedPhoto("3", "AgAC-file"),
		}),
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := api.methods()
	if !containsAll(calls, "sendMessage", "editMessageText", "answerCallbackQuery", "answerInlineQuery") {
		t.Fatalf("methods = %v", calls)
	}
	send := api.bodyOf("sendMessage")
	if send["parse_mode"] != "HTML" || send["text"] != "<b>hi</b>" {
		t.Fatalf("sendMessage body: %v", send)
	}
	edit := api.bodyOf("editMessageText")
	if edit["inline_message_id"] != "im-1" || edit["chat_id"] != nil {
		t.Fatalf("editMessageText should use inline_message_id only: %v", edit)
	}
}

func TestApplyOutgoingMediaFileIDURLAndUpload(t *testing.T) {
	api := newFakeAPI(t)
	bot := testBot(t, api)
	err := ApplyOutgoing(context.Background(), bot, []botapi.OutgoingMessage{
		botapi.OutgoingSendPhoto(1, botapi.OutgoingPhoto{FileID: "AgAC-photo", Caption: "c"}, nil),
		botapi.OutgoingSendDocument(1, botapi.OutgoingDocument{URL: "https://example/a.pdf"}, nil),
		botapi.OutgoingSendVideo(1, botapi.OutgoingVideo{Filename: "clip.mp4", Data: []byte("video-bytes"), Caption: "<i>v</i>"}, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	if photo := api.bodyOf("sendPhoto"); photo["photo"] != "AgAC-photo" || photo["caption"] != "c" {
		t.Fatalf("sendPhoto: %v", photo)
	}
	if doc := api.bodyOf("sendDocument"); doc["document"] != "https://example/a.pdf" {
		t.Fatalf("sendDocument: %v", doc)
	}
	if !api.sawUpload("sendVideo", "clip.mp4") {
		t.Fatalf("expected video upload, calls=%v uploads=%v", api.methods(), api.uploads)
	}
}

func TestApplyOutgoingPhotoRequiresPayload(t *testing.T) {
	bot := testBot(t, newFakeAPI(t))
	err := ApplyOutgoing(context.Background(), bot, []botapi.OutgoingMessage{{Kind: botapi.OutgoingPhotoKind}})
	if err == nil || !strings.Contains(err.Error(), "photo payload") {
		t.Fatalf("err = %v", err)
	}
	err = ApplyOutgoing(context.Background(), bot, []botapi.OutgoingMessage{{Kind: "nope"}})
	if err == nil || !strings.Contains(err.Error(), "unsupported outgoing kind") {
		t.Fatalf("err = %v", err)
	}
}

func TestApplyOutgoingRetriesTooManyRequests(t *testing.T) {
	prev := retryAfterUnit
	retryAfterUnit = time.Millisecond
	t.Cleanup(func() { retryAfterUnit = prev })

	api := newFakeAPI(t)
	api.failThenOK("sendMessage", 429, 1)
	bot := testBot(t, api)
	if err := ApplyOutgoing(context.Background(), bot, []botapi.OutgoingMessage{
		botapi.OutgoingText(1, "retry", nil),
	}); err != nil {
		t.Fatal(err)
	}
	if n := api.count("sendMessage"); n != 2 {
		t.Fatalf("sendMessage calls = %d, want 2", n)
	}
}

func TestApplyOutgoingDoesNotRetryBadRequest(t *testing.T) {
	api := newFakeAPI(t)
	api.failThenOK("sendMessage", 400, 0)
	bot := testBot(t, api)
	err := ApplyOutgoing(context.Background(), bot, []botapi.OutgoingMessage{
		botapi.OutgoingText(1, "nope", nil),
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if n := api.count("sendMessage"); n != 1 {
		t.Fatalf("sendMessage calls = %d, want 1", n)
	}
}

func TestApplyOutgoingHonorsContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	bot := testBot(t, newFakeAPI(t))
	err := ApplyOutgoing(ctx, bot, []botapi.OutgoingMessage{botapi.OutgoingText(1, "x", nil)})
	if !strings.Contains(err.Error(), "canceled") && err != context.Canceled {
		t.Fatalf("err = %v", err)
	}
}

func TestWebhookHandlerSecretAndProcess(t *testing.T) {
	gate := syncedGate()
	handled := make(chan botapi.Update, 1)
	engineBot := engine.New(func(_ context.Context, c *engine.Context) error {
		handled <- c.Update
		c.Reply("pong", nil)
		return nil
	})
	api := newFakeAPI(t)
	client, err := NewClient("123456:TESTTOKEN", gate, engineBot, Options{
		SkipGetMe:          true,
		ServerURL:          api.url(),
		WebhookSecretToken: "secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := client.HTTPHandler()

	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"update_id":9,"message":{"message_id":1,"date":1,"chat":{"id":5,"type":"private"},"text":"hi"}}`))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing secret: status %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"update_id":9,"message":{"message_id":1,"date":1,"chat":{"id":5,"type":"private"},"text":"hi"}}`))
	req.Header.Set("X-Telegram-Bot-Api-Secret-Token", "secret")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid webhook: status %d body %s", rec.Code, rec.Body.String())
	}
	select {
	case u := <-handled:
		if u.Message == nil || u.Message.Text != "hi" {
			t.Fatalf("handled %+v", u)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("handler did not run")
	}
	if api.count("sendMessage") != 1 {
		t.Fatalf("expected reply sendMessage, got %v", api.methods())
	}
}

func TestSetDeleteGetWebhook(t *testing.T) {
	api := newFakeAPI(t)
	api.result["getWebhookInfo"] = `{"url":"https://example/hook","pending_update_count":2,"allowed_updates":["message"]}`
	client, err := NewClient("123456:TESTTOKEN", syncedGate(), engine.New(func(context.Context, *engine.Context) error { return nil }), Options{
		SkipGetMe:          true,
		ServerURL:          api.url(),
		WebhookSecretToken: "tok",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SetWebhook(context.Background(), botapi.WebhookConfig{
		URL:                "https://example/hook",
		DropPendingUpdates: true,
	}); err != nil {
		t.Fatal(err)
	}
	set := api.bodyOf("setWebhook")
	if set["url"] != "https://example/hook" || set["secret_token"] != "tok" {
		t.Fatalf("setWebhook: %v", set)
	}
	if _, ok := set["allowed_updates"]; !ok {
		t.Fatalf("expected allowed_updates: %v", set)
	}
	info, err := client.GetWebhookInfo(context.Background())
	if err != nil || info.URL != "https://example/hook" || info.PendingUpdateCount != 2 {
		t.Fatalf("info=%+v err=%v", info, err)
	}
	if err := client.DeleteWebhook(context.Background(), true); err != nil {
		t.Fatal(err)
	}
	if del := api.bodyOf("deleteWebhook"); del["drop_pending_updates"] != true {
		t.Fatalf("deleteWebhook: %v", del)
	}
}

func TestRedactToken(t *testing.T) {
	const token = "123456:SECRET-VALUE"
	got := redactToken("error do request https://api.telegram.org/bot"+token+"/sendMessage", token)
	if strings.Contains(got, token) || !strings.Contains(got, "***") {
		t.Fatalf("redactToken = %q", got)
	}
}

func TestMapInlineResultUnsupported(t *testing.T) {
	_, err := mapInlineResult(botapi.InlineResult{Type: "sticker", ID: "1"})
	if err == nil {
		t.Fatal("expected unsupported type")
	}
}

func syncedGate() *syncgate.Gate {
	g := syncgate.New(syncgate.State{})
	_ = g.ObserveRemote(syncgate.Tip{Seq: 1, Hash: "x", Verified: true})
	return g
}

func testBot(t *testing.T, api *fakeAPI) *tgbot.Bot {
	t.Helper()
	bot, err := newBot("123456:TESTTOKEN", New(syncedGate(), engine.New(func(context.Context, *engine.Context) error { return nil })), Options{
		SkipGetMe: true,
		ServerURL: api.url(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return bot
}

type fakeAPI struct {
	server     *httptest.Server
	mu         sync.Mutex
	got        []fakeCall
	failures   map[string][]int // remaining HTTP statuses to fail with
	retryAfter int
	result     map[string]string
	uploads    []string
}

type fakeCall struct {
	method string
	body   map[string]any
}

func newFakeAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{
		failures: make(map[string][]int),
		result:   make(map[string]string),
	}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeAPI) url() string { return f.server.URL }

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	body, _ := io.ReadAll(r.Body)
	parsed := map[string]any{}
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		r.Body = io.NopCloser(bytes.NewReader(body))
		if err := r.ParseMultipartForm(1 << 20); err == nil {
			for k, vs := range r.MultipartForm.Value {
				if len(vs) == 1 {
					var v any
					if json.Unmarshal([]byte(vs[0]), &v) == nil {
						parsed[k] = v
					} else {
						parsed[k] = vs[0]
					}
				} else {
					parsed[k] = vs
				}
			}
			for k := range r.MultipartForm.File {
				f.mu.Lock()
				f.uploads = append(f.uploads, method+":"+k)
				f.mu.Unlock()
				parsed[k] = "upload:" + k
			}
		}
	} else if len(body) > 0 {
		_ = json.Unmarshal(body, &parsed)
	}

	f.mu.Lock()
	f.got = append(f.got, fakeCall{method: method, body: parsed})
	fail := f.failures[method]
	if len(fail) > 0 {
		status := fail[0]
		f.failures[method] = fail[1:]
		retryAfter := f.retryAfter
		f.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if status == 429 {
			_, _ = w.Write([]byte(`{"ok":false,"error_code":429,"description":"Too Many Requests","parameters":{"retry_after":` + strconv.Itoa(retryAfter) + `}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":false,"error_code":` + strconv.Itoa(status) + `,"description":"failed"}`))
		return
	}
	custom := f.result[method]
	f.mu.Unlock()

	w.Header().Set("Content-Type", "application/json")
	if custom != "" {
		_, _ = w.Write([]byte(`{"ok":true,"result":` + custom + `}`))
		return
	}
	switch method {
	case "answerCallbackQuery", "answerInlineQuery", "setWebhook", "deleteWebhook":
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	case "sendChatAction":
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	default:
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1,"date":1,"chat":{"id":1,"type":"private"},"text":"ok"}}`))
	}
}

func (f *fakeAPI) failThenOK(method string, status, retryAfter int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures[method] = append(f.failures[method], status)
	f.retryAfter = retryAfter
}

func (f *fakeAPI) methods() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, len(f.got))
	for i, c := range f.got {
		out[i] = c.method
	}
	return out
}

func (f *fakeAPI) count(method string) int {
	n := 0
	for _, m := range f.methods() {
		if m == method {
			n++
		}
	}
	return n
}

func (f *fakeAPI) bodyOf(method string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.got) - 1; i >= 0; i-- {
		if f.got[i].method == method {
			return f.got[i].body
		}
	}
	return nil
}

func (f *fakeAPI) sawUpload(method, filename string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, u := range f.uploads {
		if strings.HasPrefix(u, method+":") {
			return true
		}
	}
	_ = filename
	return false
}

func containsAll(got []string, want ...string) bool {
	set := map[string]bool{}
	for _, g := range got {
		set[g] = true
	}
	for _, w := range want {
		if !set[w] {
			return false
		}
	}
	return true
}

func TestDeepLinkAndOnStart(t *testing.T) {
	link := DeepLink("example_bot", "abc")
	if link != "https://t.me/example_bot?start=abc" {
		t.Fatalf("%s", link)
	}
	payload, ok := OnStart("/start abc")
	if !ok || payload != "abc" {
		t.Fatalf("%q %v", payload, ok)
	}
	if _, ok := OnStart("/help"); ok {
		t.Fatal("help is not start")
	}
}

func TestOnStartLinkMiddleware(t *testing.T) {
	store := link.NewMemoryStore()
	tok := link.NewTokens([]byte("s"), store, time.Hour)
	token, err := tok.Issue("acct", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	bot := engine.New(func(_ context.Context, c *engine.Context) error {
		c.Reply("fallback", nil)
		return nil
	}, OnStartLink(tok, store, nil))
	out, err := bot.Handle(context.Background(), botapi.Update{
		Message: &botapi.Message{
			Chat: botapi.Chat{ID: 9, Type: "private"},
			From: &botapi.User{ID: 99, FirstName: "A"},
			Text: "/start " + token,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 {
		t.Fatalf("%+v", out)
	}
	sm, ok := out[0].(*botapi.SendMessage)
	if !ok || !strings.Contains(sm.Text, "linked") {
		t.Fatalf("%+v", out[0])
	}
	internal, ok, _ := store.ByTelegram(99)
	if !ok || internal != "acct" {
		t.Fatalf("link %s %v", internal, ok)
	}
}

func TestForbiddenAndChatMember(t *testing.T) {
	store := reliability.NewInactiveStore()
	MapAPIError(store, &botapi.APIError{Code: 403, Description: "Forbidden: bot was blocked by the user"}, 42)
	if !store.IsInactive(42) {
		t.Fatal("403 should mark inactive")
	}
	MapMyChatMember(store, botapi.Update{MyChatMember: &botapi.ChatMemberUpdated{
		Chat:          botapi.Chat{ID: 42},
		NewChatMember: botapi.ChatMember{Status: botapi.ChatMemberStatusMember},
	}})
	if store.IsInactive(42) {
		t.Fatal("member should clear")
	}
	MapMyChatMember(store, botapi.Update{MyChatMember: &botapi.ChatMemberUpdated{
		Chat:          botapi.Chat{ID: 42},
		NewChatMember: botapi.ChatMember{Status: botapi.ChatMemberStatusKicked},
	}})
	if !store.IsInactive(42) {
		t.Fatal("kicked")
	}
}

func TestAPIDoAgainstFakeAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bot123:secret/sendMessage" {
			t.Errorf("path %s", r.URL.Path)
		}
		var p botapi.SendMessage
		_ = json.NewDecoder(r.Body).Decode(&p)
		msg := botapi.Message{MessageID: 1, Date: 1700000000, Chat: botapi.Chat{ID: p.ChatID.Int64(), Type: "private"}, Text: p.Text}
		_ = json.NewEncoder(w).Encode(botapi.OKResult(msg))
	}))
	defer srv.Close()

	c, err := NewAPI("123:secret", WithServerURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := c.Do(context.Background(), &botapi.SendMessage{ChatID: botapi.NewChatID(9), Text: "hi"})
	if err != nil {
		t.Fatal(err)
	}
	var msg botapi.Message
	if err := json.Unmarshal(raw, &msg); err != nil || msg.Text != "hi" {
		t.Fatalf("%v %+v", err, msg)
	}
}
