package parity

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/telegram"
	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// Client parity: pkg/telegram (our client to real Telegram) and github.com/go-telegram/bot must put the same
// parameters on the wire and read the same values out of Telegram's answers. testdata/client.json holds, per method,
// the canonical request and the result Telegram returns; an httptest server records what each client sends and
// answers with the fixture. Requests are compared after decoding (go-telegram/bot sends multipart/form-data,
// pkg/telegram sends JSON) and dropping zero values; results are compared after re-marshalling the decoded value.
// No network and no real token.

const clientToken = "123456:parity-fixture-token"

type clientFixtures struct {
	Methods []struct {
		Name    string          `json:"name"`
		Method  string          `json:"method"`
		Request json.RawMessage `json:"request"`
		Result  json.RawMessage `json:"result"`
	} `json:"methods"`
	Updates []json.RawMessage `json:"updates"`
	Errors  []struct {
		Name     string          `json:"name"`
		Envelope json.RawMessage `json:"envelope"`
	} `json:"errors"`
}

func loadClientFixtures(t *testing.T) clientFixtures {
	t.Helper()
	raw, err := os.ReadFile("testdata/client.json")
	if err != nil {
		t.Fatal(err)
	}
	var f clientFixtures
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// canon decodes JSON and drops zero values (false, 0, "", null, {} and []) recursively, so omitempty differences
// between the two libraries do not count, while every value that reaches Telegram does.
func canon(t *testing.T, raw []byte) any {
	t.Helper()
	if len(raw) == 0 {
		return nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("canon %s: %v", raw, err)
	}
	return dropZero(v)
}

func canonValue(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return canon(t, raw)
}

func dropZero(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			if e = dropZero(e); e != nil {
				out[k] = e
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []any:
		if len(x) == 0 {
			return nil
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = dropZero(e)
		}
		return out
	case string:
		if x == "" {
			return nil
		}
	case float64:
		if x == 0 {
			return nil
		}
	case bool:
		if !x {
			return nil
		}
	}
	return v
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

type wireCall struct {
	method string
	params any
	ct     string
}

// recorder is a fake Bot API server: it records each call's method and decoded parameters and answers with reply.
type recorder struct {
	t     *testing.T
	mu    sync.Mutex
	calls []wireCall
	reply func(method string, n int) []byte
	srv   *httptest.Server
}

func newRecorder(t *testing.T, reply func(method string, n int) []byte) *recorder {
	r := &recorder{t: t, reply: reply}
	r.srv = httptest.NewServer(http.HandlerFunc(r.serve))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *recorder) serve(w http.ResponseWriter, req *http.Request) {
	prefix := "/bot" + clientToken + "/"
	if !strings.HasPrefix(req.URL.Path, prefix) {
		http.Error(w, "bad token path", http.StatusNotFound)
		return
	}
	method := strings.TrimPrefix(req.URL.Path, prefix)
	ct, _, _ := mime.ParseMediaType(req.Header.Get("Content-Type"))
	var params []byte
	switch ct {
	case "multipart/form-data":
		if err := req.ParseMultipartForm(1 << 20); err != nil {
			r.t.Errorf("%s: multipart: %v", method, err)
		}
		params = botapi.FormParams(req.MultipartForm.Value)
	case "application/json":
		var buf json.RawMessage
		if err := json.NewDecoder(req.Body).Decode(&buf); err != nil {
			r.t.Errorf("%s: json: %v", method, err)
		}
		params = buf
	}
	r.mu.Lock()
	n := 0
	for _, c := range r.calls {
		if c.method == method {
			n++
		}
	}
	r.calls = append(r.calls, wireCall{method: method, params: canon(r.t, params), ct: ct})
	r.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(r.reply(method, n))
}

func (r *recorder) snapshot() []wireCall {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]wireCall(nil), r.calls...)
}

func (r *recorder) reset() {
	r.mu.Lock()
	r.calls = nil
	r.mu.Unlock()
}

func okEnvelope(result json.RawMessage) []byte {
	b, _ := json.Marshal(map[string]any{"ok": true, "result": result})
	return b
}

func newTheirs(t *testing.T, url string, opts ...tgbot.Option) *tgbot.Bot {
	t.Helper()
	all := append([]tgbot.Option{tgbot.WithServerURL(url), tgbot.WithSkipGetMe(), tgbot.WithErrorsHandler(func(error) {}), tgbot.WithHTTPClient(time.Second, &http.Client{Timeout: 5 * time.Second})}, opts...)
	b, err := tgbot.New(clientToken, all...)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func newOurs(t *testing.T, url string, opts ...telegram.APIOption) *telegram.API {
	t.Helper()
	all := append([]telegram.APIOption{telegram.WithServerURL(url), telegram.WithHTTPClient(&http.Client{Timeout: 5 * time.Second})}, opts...)
	a, err := telegram.NewAPI(clientToken, all...)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func strPtr(s string) *string { return &s }

// goTelegramCalls builds each fixture's call with go-telegram/bot's typed params, written by hand from the fixture,
// so the fixture is checked against an independent encoder rather than against itself.
var goTelegramCalls = map[string]func(context.Context, *tgbot.Bot) (any, error){
	"getMe": func(ctx context.Context, b *tgbot.Bot) (any, error) { return b.GetMe(ctx) },
	"sendMessage/inline-keyboard-and-reply": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.SendMessage(ctx, &tgbot.SendMessageParams{
			ChatID: int64(100), Text: "Pick one",
			ReplyParameters: &models.ReplyParameters{MessageID: 6, AllowSendingWithoutReply: true},
			ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{
				{{Text: "Yes", CallbackData: "yes"}, {Text: "Site", URL: "https://example.com/"}},
				{{Text: "Share", SwitchInlineQuery: strPtr("cats")}, {Text: "Copy", CopyText: &models.CopyTextButton{Text: "code-123"}}},
			}},
		})
	},
	"sendMessage/numeric-text": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: 100, Text: "42"})
	},
	"sendMessage/reply-keyboard": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: 100, Text: "Choose", ReplyMarkup: models.ReplyKeyboardMarkup{
			Keyboard:       [][]models.KeyboardButton{{{Text: "A"}, {Text: "B"}}},
			ResizeKeyboard: true, IsPersistent: true, OneTimeKeyboard: true, InputFieldPlaceholder: "pick",
		}})
	},
	"sendMessage/remove-keyboard": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: 100, Text: "Gone", ReplyMarkup: models.ReplyKeyboardRemove{RemoveKeyboard: true}})
	},
	"sendMessage/force-reply": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: -1001, Text: "Answer me", ReplyMarkup: models.ForceReply{ForceReply: true, InputFieldPlaceholder: "here"}})
	},
	"editMessageText": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.EditMessageText(ctx, &tgbot.EditMessageTextParams{ChatID: 100, MessageID: 7, Text: "Picked",
			ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "Undo", CallbackData: "undo"}}}}})
	},
	"editMessageReplyMarkup": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.EditMessageReplyMarkup(ctx, &tgbot.EditMessageReplyMarkupParams{ChatID: 100, MessageID: 7,
			ReplyMarkup: models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{{{Text: "B", CallbackData: "b"}}}}})
	},
	"deleteMessage": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.DeleteMessage(ctx, &tgbot.DeleteMessageParams{ChatID: 100, MessageID: 7})
	},
	"answerCallbackQuery": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{CallbackQueryID: "4382bfdwdsb323b2d9", Text: "Saved", ShowAlert: true, CacheTime: 5})
	},
	"answerInlineQuery": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.AnswerInlineQuery(ctx, &tgbot.AnswerInlineQueryParams{InlineQueryID: "iq-1", CacheTime: 10, IsPersonal: true, NextOffset: "20",
			Results: []models.InlineQueryResult{&models.InlineQueryResultArticle{ID: "a1", Title: "Cats!", Description: "all the cats",
				InputMessageContent: &models.InputTextMessageContent{MessageText: "🐱 cats"}}}})
	},
	"sendChatAction": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.SendChatAction(ctx, &tgbot.SendChatActionParams{ChatID: 100, Action: models.ChatActionTyping})
	},
	"setMyCommands": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.SetMyCommands(ctx, &tgbot.SetMyCommandsParams{Commands: []models.BotCommand{{Command: "start", Description: "Begin"}, {Command: "help", Description: "How it works"}}})
	},
	"getMyCommands": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.GetMyCommands(ctx, &tgbot.GetMyCommandsParams{})
	},
	"deleteMyCommands": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.DeleteMyCommands(ctx, &tgbot.DeleteMyCommandsParams{})
	},
	"setWebhook": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.SetWebhook(ctx, &tgbot.SetWebhookParams{URL: "https://bot.example.com/hook", SecretToken: "s3cr3t_TOKEN-1", DropPendingUpdates: true,
			MaxConnections: 10, AllowedUpdates: []string{"message", "callback_query"}})
	},
	"deleteWebhook": func(ctx context.Context, b *tgbot.Bot) (any, error) {
		return b.DeleteWebhook(ctx, &tgbot.DeleteWebhookParams{DropPendingUpdates: true})
	},
	"getWebhookInfo": func(ctx context.Context, b *tgbot.Bot) (any, error) { return b.GetWebhookInfo(ctx) },
}

// ourResult is the Go type pkg/telegram callers decode each method's result into.
func ourResult(method string) any {
	switch method {
	case "getMe":
		return &botapi.User{}
	case "sendMessage", "editMessageText", "editMessageReplyMarkup":
		return &botapi.Message{}
	case "getMyCommands":
		return &[]botapi.BotCommand{}
	case "getWebhookInfo":
		return &botapi.WebhookInfo{}
	default:
		return new(bool)
	}
}

func TestClientParityMethods(t *testing.T) {
	f := loadClientFixtures(t)
	byName := map[string]int{}
	for i, m := range f.Methods {
		byName[m.Name] = i
	}
	var current int
	rec := newRecorder(t, func(string, int) []byte { return okEnvelope(f.Methods[current].Result) })
	ours := newOurs(t, rec.srv.URL)
	theirs := newTheirs(t, rec.srv.URL)
	ctx := context.Background()
	covered := map[string]bool{}
	for i, fx := range f.Methods {
		current = i
		t.Run(fx.Name, func(t *testing.T) {
			call, ok := goTelegramCalls[fx.Name]
			if !ok {
				t.Fatalf("no go-telegram/bot call for fixture %q", fx.Name)
			}
			want := canon(t, fx.Request)
			wantResult := canon(t, fx.Result)

			rec.reset()
			m, err := botapi.DecodeMethod(fx.Method, fx.Request)
			if err != nil {
				t.Fatalf("botapi.DecodeMethod: %v", err)
			}
			raw, err := ours.Do(ctx, m)
			if err != nil {
				t.Fatalf("pkg/telegram: %v", err)
			}
			got := ourResult(fx.Method)
			if err := json.Unmarshal(raw, got); err != nil {
				t.Fatalf("pkg/telegram result: %v", err)
			}
			oursCalls := rec.snapshot()

			rec.reset()
			theirsResult, err := call(ctx, theirs)
			if err != nil {
				t.Fatalf("go-telegram/bot: %v", err)
			}
			theirsCalls := rec.snapshot()

			for _, side := range []struct {
				name  string
				calls []wireCall
			}{{"pkg/telegram", oursCalls}, {"go-telegram/bot", theirsCalls}} {
				if len(side.calls) != 1 {
					t.Fatalf("%s made %d calls, want 1", side.name, len(side.calls))
				}
				if side.calls[0].method != fx.Method {
					t.Errorf("%s called %q, want %q", side.name, side.calls[0].method, fx.Method)
				}
				if !reflect.DeepEqual(side.calls[0].params, want) {
					t.Errorf("%s sent (%s)\n  %s\nwant\n  %s", side.name, side.calls[0].ct, jsonString(side.calls[0].params), jsonString(want))
				}
			}
			if g := canonValue(t, got); !reflect.DeepEqual(g, wantResult) {
				t.Errorf("pkg/telegram parsed\n  %s\nwant\n  %s", jsonString(g), jsonString(wantResult))
			}
			if g := canonValue(t, theirsResult); !reflect.DeepEqual(g, wantResult) {
				t.Errorf("go-telegram/bot parsed\n  %s\nwant\n  %s", jsonString(g), jsonString(wantResult))
			}
			covered[fx.Method] = true
		})
	}

	// Every method both servers serve and Telegram has must have a client fixture (getUpdates is checked below).
	c := loadContract(t)
	for _, name := range c.portable() {
		if name == "getUpdates" {
			continue
		}
		if !covered[name] {
			t.Errorf("contract method %s has no client fixture in testdata/client.json", name)
		}
	}
}

func TestClientParityGetUpdates(t *testing.T) {
	f := loadClientFixtures(t)
	batch, _ := json.Marshal(f.Updates)
	reply := func(method string, n int) []byte {
		if method == "getUpdates" && n == 0 {
			return okEnvelope(batch)
		}
		if method == "getUpdates" {
			time.Sleep(20 * time.Millisecond)
		}
		return okEnvelope(json.RawMessage("[]"))
	}
	want := make([]any, len(f.Updates))
	var lastID float64
	for i, u := range f.Updates {
		want[i] = canon(t, u)
		if id := want[i].(map[string]any)["update_id"].(float64); id > lastID {
			lastID = id
		}
	}
	allowed := []string{"message", "edited_message", "callback_query", "inline_query", "my_chat_member"}

	// pkg/telegram
	rec := newRecorder(t, reply)
	ours := newOurs(t, rec.srv.URL, telegram.WithPollTimeout(1), telegram.WithAllowedUpdates(allowed...))
	ctx := context.Background()
	first, err := ours.Updates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ours.Updates(ctx); err != nil {
		t.Fatal(err)
	}
	oursCalls := rec.snapshot()

	// go-telegram/bot's poller
	rec2 := newRecorder(t, reply)
	got := make(chan *models.Update, len(f.Updates))
	theirs := newTheirs(t, rec2.srv.URL, tgbot.WithAllowedUpdates(allowed), tgbot.WithNotAsyncHandlers(),
		tgbot.WithDefaultHandler(func(_ context.Context, _ *tgbot.Bot, u *models.Update) { got <- u }))
	pctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { theirs.Start(pctx); close(done) }()
	var theirsUpdates []*models.Update
	deadline := time.After(3 * time.Second)
	for len(theirsUpdates) < len(f.Updates) {
		select {
		case u := <-got:
			theirsUpdates = append(theirsUpdates, u)
		case <-deadline:
			t.Fatalf("go-telegram/bot delivered %d of %d updates", len(theirsUpdates), len(f.Updates))
		}
	}
	for len(rec2.snapshot()) < 2 {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
	theirsCalls := rec2.snapshot()

	if len(first) != len(want) {
		t.Fatalf("pkg/telegram parsed %d updates, want %d", len(first), len(want))
	}
	for i := range want {
		if g := canonValue(t, first[i]); !reflect.DeepEqual(g, want[i]) {
			t.Errorf("pkg/telegram update %d\n  %s\nwant\n  %s", i, jsonString(g), jsonString(want[i]))
		}
		if g := canonValue(t, theirsUpdates[i]); !reflect.DeepEqual(g, want[i]) {
			t.Errorf("go-telegram/bot update %d\n  %s\nwant\n  %s", i, jsonString(g), jsonString(want[i]))
		}
	}

	// Both send allowed_updates the same way and acknowledge the batch with offset = last update_id + 1.
	for _, side := range []struct {
		name  string
		calls []wireCall
	}{{"pkg/telegram", oursCalls}, {"go-telegram/bot", theirsCalls}} {
		if len(side.calls) < 2 {
			t.Fatalf("%s made %d getUpdates calls", side.name, len(side.calls))
		}
		for i, call := range side.calls[:2] {
			p, _ := call.params.(map[string]any)
			if call.method != "getUpdates" {
				t.Errorf("%s call %d: %s", side.name, i, call.method)
			}
			if !reflect.DeepEqual(p["allowed_updates"], canonValue(t, allowed)) {
				t.Errorf("%s allowed_updates = %v", side.name, p["allowed_updates"])
			}
			for k := range p {
				if !sliceHas([]string{"offset", "limit", "timeout", "allowed_updates"}, k) {
					t.Errorf("%s getUpdates sent unexpected %q", side.name, k)
				}
			}
		}
		p, _ := side.calls[1].params.(map[string]any)
		if p["offset"] != lastID+1 {
			t.Errorf("%s second getUpdates offset = %v, want %v", side.name, p["offset"], lastID+1)
		}
	}
}

func sliceHas(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func TestClientParityWebhook(t *testing.T) {
	f := loadClientFixtures(t)
	const secret = "s3cr3t_TOKEN-1"
	ours := newOurs(t, "http://127.0.0.1:1")
	var oursGot []botapi.Update
	oursH := ours.WebhookHandler(func(_ context.Context, u botapi.Update) error { oursGot = append(oursGot, u); return nil }, secret)

	theirsCh := make(chan *models.Update, 1)
	theirs := newTheirs(t, "http://127.0.0.1:1", tgbot.WithWebhookSecretToken(secret), tgbot.WithNotAsyncHandlers(),
		tgbot.WithDefaultHandler(func(_ context.Context, _ *tgbot.Bot, u *models.Update) { theirsCh <- u }))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go theirs.StartWebhook(ctx)
	theirsH := theirs.WebhookHandler()

	post := func(h http.Handler, body json.RawMessage, token string) int {
		req := httptest.NewRequest(http.MethodPost, "/hook", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("X-Telegram-Bot-Api-Secret-Token", token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		return w.Code
	}
	for i, raw := range f.Updates {
		want := canon(t, raw)
		if code := post(oursH, raw, secret); code != http.StatusOK {
			t.Fatalf("pkg/telegram webhook: %d", code)
		}
		if code := postWhenRunning(func() int { return post(theirsH, raw, secret) }); code != http.StatusOK {
			t.Fatalf("go-telegram/bot webhook: %d", code)
		}
		var tu *models.Update
		select {
		case tu = <-theirsCh:
		case <-time.After(2 * time.Second):
			t.Fatalf("go-telegram/bot webhook dropped update %d", i)
		}
		if g := canonValue(t, oursGot[len(oursGot)-1]); !reflect.DeepEqual(g, want) {
			t.Errorf("pkg/telegram webhook update %d\n  %s\nwant\n  %s", i, jsonString(g), jsonString(want))
		}
		if g := canonValue(t, tu); !reflect.DeepEqual(g, want) {
			t.Errorf("go-telegram/bot webhook update %d\n  %s\nwant\n  %s", i, jsonString(g), jsonString(want))
		}
	}

	// A wrong secret: neither delivers the update. pkg/telegram answers 401 (Telegram retries the delivery);
	// go-telegram/bot answers 200 and drops it. Status codes are documented, not compared.
	n := len(oursGot)
	if code := post(oursH, f.Updates[0], "wrong"); code != http.StatusUnauthorized {
		t.Errorf("pkg/telegram wrong secret: %d, want 401", code)
	}
	post(theirsH, f.Updates[0], "wrong")
	if len(oursGot) != n {
		t.Error("pkg/telegram delivered an update with a wrong secret")
	}
	select {
	case <-theirsCh:
		t.Error("go-telegram/bot delivered an update with a wrong secret")
	case <-time.After(100 * time.Millisecond):
	}
}

// postWhenRunning retries while go-telegram/bot answers 503 because StartWebhook has not started its run yet.
func postWhenRunning(post func() int) int {
	deadline := time.Now().Add(2 * time.Second)
	for {
		code := post()
		if code != http.StatusServiceUnavailable || time.Now().After(deadline) {
			return code
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestClientParityErrors(t *testing.T) {
	f := loadClientFixtures(t)
	for _, fx := range f.Errors {
		t.Run(fx.Name, func(t *testing.T) {
			var env botapi.Response
			if err := json.Unmarshal(fx.Envelope, &env); err != nil {
				t.Fatal(err)
			}
			rec := newRecorder(t, func(string, int) []byte { return fx.Envelope })
			ours := newOurs(t, rec.srv.URL)
			theirs := newTheirs(t, rec.srv.URL)

			// pkg/telegram retries 429 after retry_after; a short deadline stops it after the first answer.
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()
			_, oursErr := ours.Do(ctx, &botapi.SendMessage{ChatID: botapi.NewChatID(100), Text: "x"})
			_, theirsErr := theirs.SendMessage(context.Background(), &tgbot.SendMessageParams{ChatID: 100, Text: "x"})

			var api *botapi.APIError
			if !errors.As(oursErr, &api) {
				t.Fatalf("pkg/telegram error %v is not *botapi.APIError", oursErr)
			}
			if api.Code != env.ErrorCode || api.Description != env.Description {
				t.Errorf("pkg/telegram: %d %q, want %d %q", api.Code, api.Description, env.ErrorCode, env.Description)
			}
			if theirsErr == nil {
				t.Fatal("go-telegram/bot returned no error")
			}

			var wantRetry time.Duration
			var wantMigrate int64
			if env.Parameters != nil {
				wantRetry = time.Duration(env.Parameters.RetryAfter) * time.Second
				wantMigrate = env.Parameters.MigrateToChatID
			}
			if api.RetryAfter() != wantRetry || api.MigrateToChatID() != wantMigrate {
				t.Errorf("pkg/telegram parameters: retry %v migrate %d", api.RetryAfter(), api.MigrateToChatID())
			}

			var tooMany *tgbot.TooManyRequestsError
			var migrate *tgbot.MigrateError
			switch {
			case env.ErrorCode == 429:
				if !errors.As(theirsErr, &tooMany) || time.Duration(tooMany.RetryAfter)*time.Second != wantRetry {
					t.Errorf("go-telegram/bot 429: %v", theirsErr)
				}
			case wantMigrate != 0:
				if !errors.As(theirsErr, &migrate) || int64(migrate.MigrateToChatID) != wantMigrate {
					t.Errorf("go-telegram/bot migrate: %v", theirsErr)
				}
			default:
				sentinel := map[int]error{400: tgbot.ErrorBadRequest, 401: tgbot.ErrorUnauthorized, 403: tgbot.ErrorForbidden, 404: tgbot.ErrorNotFound, 409: tgbot.ErrorConflict}[env.ErrorCode]
				if !errors.Is(theirsErr, sentinel) {
					t.Errorf("go-telegram/bot %d: %v is not %v", env.ErrorCode, theirsErr, sentinel)
				}
			}
		})
	}
}
