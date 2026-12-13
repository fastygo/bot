package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/core"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/link"
	"github.com/fastygo/bot/pkg/metrics"
	"github.com/fastygo/bot/pkg/reliability"
	"github.com/fastygo/bot/pkg/syncgate"
)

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
		ServerURL:          api.url(),
		WebhookSecretToken: "secret",
		Pipeline:           reliability.NewPipeline(nil),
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

func TestClientSendMethods(t *testing.T) {
	api := newFakeAPI(t)
	client, err := NewClient("123456:TESTTOKEN", syncedGate(), engine.New(func(context.Context, *engine.Context) error { return nil }), Options{
		ServerURL: api.url(),
		Pipeline:  reliability.NewPipeline(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	err = client.Send(context.Background(), []botapi.Method{
		&botapi.SendMessage{ChatID: botapi.NewChatID(7), Text: "<b>hi</b>", ParseMode: botapi.ParseModeHTML},
		&botapi.EditMessageText{InlineMessageID: "im-1", Text: "edited"},
		&botapi.AnswerCallbackQuery{CallbackQueryID: "cb", Text: "ok", ShowAlert: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := api.methods()
	if !containsAll(calls, "sendMessage", "editMessageText", "answerCallbackQuery") {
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

func TestClientSendMediaFileIDAndURL(t *testing.T) {
	api := newFakeAPI(t)
	client, err := NewClient("123456:TESTTOKEN", syncedGate(), engine.New(func(context.Context, *engine.Context) error { return nil }), Options{
		ServerURL: api.url(),
		Pipeline:  reliability.NewPipeline(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	err = client.Send(context.Background(), []botapi.Method{
		&botapi.SendPhoto{ChatID: botapi.NewChatID(1), Photo: botapi.FileID("AgAC-photo"), Caption: "c"},
		&botapi.SendDocument{ChatID: botapi.NewChatID(1), Document: botapi.FileURL("https://example/a.pdf")},
		&botapi.SendVideo{ChatID: botapi.NewChatID(1), Video: botapi.FileURL("https://example/v.mp4"), Caption: "<i>v</i>"},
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
}

func TestAPIRetriesTooManyRequests(t *testing.T) {
	prev := retryAfterUnit
	retryAfterUnit = time.Millisecond
	t.Cleanup(func() { retryAfterUnit = prev })

	apiSrv := newFakeAPI(t)
	apiSrv.failThenOK("sendMessage", 429, 1)
	client, err := NewAPI("123456:TESTTOKEN", WithServerURL(apiSrv.url()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := client.Do(context.Background(), &botapi.SendMessage{ChatID: botapi.NewChatID(1), Text: "retry"}); err != nil {
		t.Fatal(err)
	}
	if n := apiSrv.count("sendMessage"); n != 2 {
		t.Fatalf("sendMessage calls = %d, want 2", n)
	}
}

func TestAPIDoesNotRetryBadRequest(t *testing.T) {
	apiSrv := newFakeAPI(t)
	apiSrv.failThenOK("sendMessage", 400, 0)
	client, err := NewAPI("123456:TESTTOKEN", WithServerURL(apiSrv.url()))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Do(context.Background(), &botapi.SendMessage{ChatID: botapi.NewChatID(1), Text: "nope"})
	if err == nil {
		t.Fatal("expected error")
	}
	if n := apiSrv.count("sendMessage"); n != 1 {
		t.Fatalf("sendMessage calls = %d, want 1", n)
	}
}

func TestAPIHonorsContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	client, err := NewAPI("123456:TESTTOKEN", WithServerURL(newFakeAPI(t).url()))
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Do(ctx, &botapi.SendMessage{ChatID: botapi.NewChatID(1), Text: "x"})
	if err == nil || (!strings.Contains(err.Error(), "canceled") && err != context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestSetDeleteGetWebhook(t *testing.T) {
	api := newFakeAPI(t)
	api.result["getWebhookInfo"] = `{"url":"https://example/hook","pending_update_count":2,"allowed_updates":["message"]}`
	client, err := NewClient("123456:TESTTOKEN", syncedGate(), engine.New(func(context.Context, *engine.Context) error { return nil }), Options{
		ServerURL:          api.url(),
		WebhookSecretToken: "tok",
		Pipeline:           reliability.NewPipeline(nil),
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

func TestUnsyncedGateDoesNotHandle(t *testing.T) {
	handled := false
	engineBot := engine.New(func(_ context.Context, _ *engine.Context) error {
		handled = true
		return nil
	})
	api := newFakeAPI(t)
	client, err := NewClient("123456:TESTTOKEN", syncgate.New(syncgate.State{}), engineBot, Options{
		ServerURL: api.url(),
		Pipeline:  reliability.NewPipeline(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	client.handleUpdate(context.Background(), botapi.Update{
		UpdateID: 1,
		Message:  &botapi.Message{Chat: botapi.Chat{ID: 1, Type: botapi.ChatTypePrivate}, Text: "hello"},
	})
	if handled {
		t.Fatal("engine handled update before synchronization")
	}
	if api.count("sendMessage") != 0 {
		t.Fatalf("methods %v", api.methods())
	}
}

func TestStartPollingSendsReply(t *testing.T) {
	var mu sync.Mutex
	var updatesServed int
	// stop releases a parked long poll: the server may not see the client hang up (the body is unread), and
	// httptest.Server.Close waits for active handlers.
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		w.Header().Set("Content-Type", "application/json")
		if method == "getUpdates" {
			mu.Lock()
			n := updatesServed
			updatesServed++
			mu.Unlock()
			if n == 0 {
				_, _ = w.Write([]byte(`{"ok":true,"result":[{"update_id":1,"message":{"message_id":1,"date":1,"chat":{"id":5,"type":"private"},"text":"hi","from":{"id":5,"is_bot":false,"first_name":"A"}}}]}`))
				return
			}
			select {
			case <-r.Context().Done():
			case <-stop:
			}
			_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
			return
		}
		if method == "sendMessage" {
			_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":2,"date":1,"chat":{"id":5,"type":"private"},"text":"pong"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(stop) }) // runs before srv.Close

	got := make(chan struct{}, 1)
	engineBot := engine.New(func(_ context.Context, c *engine.Context) error {
		c.Reply("pong", nil)
		got <- struct{}{}
		return nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	client, err := NewClient("123456:TESTTOKEN", syncedGate(), engineBot, Options{
		ServerURL:   srv.URL,
		PollTimeout: 1,
		Pipeline:    reliability.NewPipeline(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		client.StartPolling(ctx)
		close(done)
	}()
	select {
	case <-got:
	case <-time.After(3 * time.Second):
		t.Fatal("polling did not handle update")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("StartPolling did not return")
	}
}

func syncedGate() *syncgate.Gate {
	g := syncgate.New(syncgate.State{})
	_ = g.ObserveRemote(syncgate.Tip{Seq: 1, Hash: "x", Verified: true})
	return g
}

type fakeAPI struct {
	server     *httptest.Server
	mu         sync.Mutex
	got        []fakeCall
	failures   map[string][]int
	retryAfter int
	result     map[string]string
}

type fakeCall struct {
	method    string
	body      map[string]any
	files     map[string][]byte
	filenames map[string]string
	media     string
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
	ct := r.Header.Get("Content-Type")
	media, _, _ := mime.ParseMediaType(ct)
	parsed := map[string]any{}
	files := map[string][]byte{}
	filenames := map[string]string{}
	if media == "multipart/form-data" {
		if err := r.ParseMultipartForm(32 << 20); err == nil && r.MultipartForm != nil {
			for k, vs := range r.MultipartForm.Value {
				if len(vs) == 0 {
					continue
				}
				var decoded any
				if json.Unmarshal([]byte(vs[0]), &decoded) == nil {
					parsed[k] = decoded
				} else {
					parsed[k] = vs[0]
				}
			}
			for k, fhs := range r.MultipartForm.File {
				if len(fhs) == 0 {
					continue
				}
				fh := fhs[0]
				rc, err := fh.Open()
				if err != nil {
					continue
				}
				data, _ := io.ReadAll(rc)
				_ = rc.Close()
				files[k] = data
				filenames[k] = fh.Filename
			}
		}
	} else {
		body, _ := io.ReadAll(r.Body)
		if len(body) > 0 {
			_ = json.Unmarshal(body, &parsed)
		}
	}

	f.mu.Lock()
	f.got = append(f.got, fakeCall{method: method, body: parsed, files: files, filenames: filenames, media: media})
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
	case "answerCallbackQuery", "answerInlineQuery", "setWebhook", "deleteWebhook", "setChatMenuButton", "sendChatAction":
		_, _ = w.Write([]byte(`{"ok":true,"result":true}`))
	case "getUpdates":
		_, _ = w.Write([]byte(`{"ok":true,"result":[]}`))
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

func (f *fakeAPI) last(method string) fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := len(f.got) - 1; i >= 0; i-- {
		if f.got[i].method == method {
			return f.got[i]
		}
	}
	return fakeCall{}
}

func (f *fakeAPI) allOf(method string) []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []fakeCall
	for _, c := range f.got {
		if c.method == method {
			out = append(out, c)
		}
	}
	return out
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

func TestDeepLink(t *testing.T) {
	link := DeepLink("example_bot", "abc")
	if link != "https://t.me/example_bot?start=abc" {
		t.Fatalf("%s", link)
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
	}, OnStartLink(tok, nil))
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

func TestRedactErrorStripsTokenFromURL(t *testing.T) {
	const token = "123456:ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	err := redactError(bytes.ErrTooLarge, token) // no token in this error
	if err != bytes.ErrTooLarge {
		t.Fatalf("unchanged error wrapped: %v", err)
	}
	wrapped := redactError(&urlError{s: "Post https://api.telegram.org/bot" + token + "/sendMessage: EOF"}, token)
	if strings.Contains(wrapped.Error(), token) {
		t.Fatalf("leaked: %q", wrapped.Error())
	}
}

type urlError struct{ s string }

func (e *urlError) Error() string { return e.s }

func TestAPISendsMultipartOnUpload(t *testing.T) {
	apiSrv := newFakeAPI(t)
	client, err := NewAPI("123456:TESTTOKEN", WithServerURL(apiSrv.url()))
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("PNGDATA")
	_, err = client.Do(context.Background(), &botapi.SendPhoto{
		ChatID:  botapi.NewChatID(1),
		Photo:   botapi.FileBytes("hi.png", payload),
		Caption: "cap",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := apiSrv.last("sendPhoto")
	if got.media != "multipart/form-data" {
		t.Fatalf("content-type %q", got.media)
	}
	if string(got.files["photo"]) != "PNGDATA" || got.filenames["photo"] != "hi.png" {
		t.Fatalf("file %+v names %+v", got.files, got.filenames)
	}
	if fmtChat := got.body["chat_id"]; fmtChat != float64(1) && fmtChat != "1" && fmtChat != json.Number("1") {
		if s, _ := fmtChat.(string); s != "1" {
			if n, ok := fmtChat.(float64); !ok || n != 1 {
				t.Fatalf("chat_id %T %v", fmtChat, fmtChat)
			}
		}
	}
	if got.body["caption"] != "cap" {
		t.Fatalf("caption %v", got.body["caption"])
	}
}

func TestAPIRetriesUploadResendsBody(t *testing.T) {
	prev := retryAfterUnit
	retryAfterUnit = time.Millisecond
	t.Cleanup(func() { retryAfterUnit = prev })

	apiSrv := newFakeAPI(t)
	apiSrv.failThenOK("sendDocument", 429, 1)
	client, err := NewAPI("123456:TESTTOKEN", WithServerURL(apiSrv.url()))
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte("PDFBYTES")
	_, err = client.Do(context.Background(), &botapi.SendDocument{
		ChatID:   botapi.NewChatID(1),
		Document: botapi.FileReader("a.pdf", bytes.NewReader(payload)),
	})
	if err != nil {
		t.Fatal(err)
	}
	calls := apiSrv.allOf("sendDocument")
	if len(calls) != 2 {
		t.Fatalf("retries %d", len(calls))
	}
	for i, c := range calls {
		if c.media != "multipart/form-data" || string(c.files["document"]) != "PDFBYTES" {
			t.Fatalf("call %d: media=%q files=%v", i, c.media, c.files)
		}
	}
}

func TestPollRetriesTransientAndStopsOnFatal(t *testing.T) {
	api := newFakeAPI(t)
	api.failThenOK("getUpdates", 409, 0) // concurrent poller: transient
	api.failThenOK("getUpdates", 409, 0)
	api.failThenOK("getUpdates", 401, 0) // revoked token: fatal
	reg := &metrics.Registry{}
	var retries int
	client, err := NewClient("123456:TESTTOKEN", nil, engine.New(func(context.Context, *engine.Context) error { return nil }), Options{
		ServerURL: api.url(),
		Metrics:   reg,
		Poll: core.PumpOptions{
			MinBackoff: time.Millisecond,
			MaxBackoff: 2 * time.Millisecond,
			OnRetry:    func(error, int, time.Duration) { retries++ },
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err = client.Poll(ctx)
	var apiErr *botapi.APIError
	if !errors.As(err, &apiErr) || apiErr.Code != 401 {
		t.Fatalf("Poll err = %v, want 401", err)
	}
	if retries != 2 || reg.Get("bot_poll_retries_total") != 2 {
		t.Fatalf("retries=%d metric=%d", retries, reg.Get("bot_poll_retries_total"))
	}
	if strings.Contains(err.Error(), "TESTTOKEN") {
		t.Fatalf("token leaked: %v", err)
	}
}
