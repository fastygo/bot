package grokbot

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fastygo/bot/internal/cabinet"
	"github.com/fastygo/bot/internal/xai"
	"github.com/fastygo/bot/pkg/botapi"
)

type call struct {
	Method string
	Params map[string]any
}

type fakeAPI struct {
	mu    sync.Mutex
	calls []call
	next  int64
}

func (f *fakeAPI) Call(_ context.Context, method string, params, out any) error {
	raw, _ := json.Marshal(params)
	var p map[string]any
	_ = json.Unmarshal(raw, &p)
	f.mu.Lock()
	f.calls = append(f.calls, call{method, p})
	f.next++
	id := f.next
	f.mu.Unlock()
	if m, ok := out.(*botapi.Message); ok {
		m.MessageID = id
	}
	return nil
}

func (f *fakeAPI) only(method string) []call {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []call
	for _, c := range f.calls {
		if c.Method == method {
			out = append(out, c)
		}
	}
	return out
}

type fakeLLM struct {
	mu       sync.Mutex
	requests []xai.Request
	answer   func(req xai.Request) (xai.Result, error)
}

func (f *fakeLLM) Stream(_ context.Context, req xai.Request, onDelta func(string)) (xai.Result, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	f.mu.Unlock()
	res, err := f.answer(req)
	if err == nil && res.Content != "" {
		onDelta(res.Content[:len(res.Content)/2])
	}
	return res, err
}

func (f *fakeLLM) Complete(ctx context.Context, req xai.Request) (xai.Result, error) {
	return f.Stream(ctx, req, func(string) {})
}

func newBot(llm *fakeLLM) (*Bot, *fakeAPI) {
	api := &fakeAPI{}
	b := New(api, llm, botapi.User{ID: 101, IsBot: true, Username: "grokky_bot", FirstName: "Grok"})
	b.EditEvery = 0
	return b, api
}

func msg(chatType string, chatID int64, text string) botapi.Update {
	return botapi.Update{Message: &botapi.Message{MessageID: 7, From: &botapi.User{ID: 100, FirstName: "Owner"},
		Chat: botapi.Chat{ID: chatID, Type: chatType}, Text: text, Entities: entities(text)}}
}

func entities(text string) []botapi.MessageEntity {
	if strings.HasPrefix(text, "/") {
		n := strings.IndexByte(text+" ", ' ')
		return []botapi.MessageEntity{{Type: "bot_command", Offset: 0, Length: n}}
	}
	return nil
}

func echo(content string) *fakeLLM {
	return &fakeLLM{answer: func(xai.Request) (xai.Result, error) { return xai.Result{Content: content}, nil }}
}

func TestStartShowsTheQuickKeyboard(t *testing.T) {
	b, api := newBot(echo("hi"))
	b.Handle(context.Background(), msg("private", 100, "/start"))
	s := api.only("sendMessage")
	if len(s) != 1 {
		t.Fatalf("sendMessage calls = %d", len(s))
	}
	raw, _ := json.Marshal(s[0].Params["reply_markup"])
	for _, want := range []string{BtnState, BtnTasks, BtnNewTask, BtnGrok} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("reply keyboard misses %q: %s", want, raw)
		}
	}
}

func TestQuestionStreamsAndEndsWithAnswerButtons(t *testing.T) {
	llm := echo("Четыре.")
	b, api := newBot(llm)
	b.Handle(context.Background(), msg("private", 100, "2+2?"))
	if len(llm.requests) != 1 || llm.requests[0].Model != "grok-4.7" {
		t.Fatalf("requests = %+v", llm.requests)
	}
	conv := llm.requests[0].Messages
	if conv[0].Role != "system" || conv[len(conv)-1].Content != "2+2?" {
		t.Fatalf("conversation = %+v", conv)
	}
	edits := api.only("editMessageText")
	last := edits[len(edits)-1]
	if last.Params["text"] != "Четыре." {
		t.Fatalf("final edit = %v", last.Params)
	}
	raw, _ := json.Marshal(last.Params["reply_markup"])
	if !strings.Contains(string(raw), `"g:r"`) || !strings.Contains(string(raw), `"g:s"`) || !strings.Contains(string(raw), `"g:c"`) {
		t.Fatalf("answer buttons = %s", raw)
	}
	if len(edits) < 2 {
		t.Fatalf("no streaming edit before the final one: %d edits", len(edits))
	}
	// The next question carries the context.
	b.Handle(context.Background(), msg("private", 100, "и ещё?"))
	if n := len(llm.requests[1].Messages); n != 4 {
		t.Fatalf("second request has %d messages, want system+user+assistant+user", n)
	}
	// /new resets it.
	b.Handle(context.Background(), msg("private", 100, "/new"))
	b.Handle(context.Background(), msg("private", 100, "снова"))
	if n := len(llm.requests[2].Messages); n != 2 {
		t.Fatalf("after /new: %d messages", n)
	}
}

func TestRegenerateReplacesTheLastAnswer(t *testing.T) {
	n := 0
	llm := &fakeLLM{answer: func(xai.Request) (xai.Result, error) { n++; return xai.Result{Content: strings.Repeat("x", n)}, nil }}
	b, api := newBot(llm)
	b.Handle(context.Background(), msg("private", 100, "q"))
	b.Handle(context.Background(), botapi.Update{CallbackQuery: &botapi.CallbackQuery{ID: "cb", From: botapi.User{ID: 100},
		Message: &botapi.Message{MessageID: 2, Chat: botapi.Chat{ID: 100, Type: "private"}}, Data: "g:r"}})
	if got := llm.requests[1].Messages; len(got) != 2 || got[1].Content != "q" {
		t.Fatalf("regenerate sent %+v", got)
	}
	if a := api.only("answerCallbackQuery"); len(a) != 1 {
		t.Fatalf("answerCallbackQuery = %d", len(a))
	}
	edits := api.only("editMessageText")
	if edits[len(edits)-1].Params["message_id"].(float64) != 2 || edits[len(edits)-1].Params["text"] != "xx" {
		t.Fatalf("regenerate edits %v", edits[len(edits)-1].Params)
	}
}

func TestGroupAnswersOnlyMentionsAndReplies(t *testing.T) {
	llm := echo("ok")
	b, _ := newBot(llm)
	b.Handle(context.Background(), msg("group", -5, "просто болтаем"))
	if len(llm.requests) != 0 {
		t.Fatal("answered a message not addressed to it")
	}
	b.Handle(context.Background(), msg("group", -5, "@grokky_bot привет"))
	u := msg("group", -5, "а ты что думаешь")
	u.Message.ReplyToMessage = &botapi.Message{MessageID: 3, From: &botapi.User{ID: 101, IsBot: true}}
	b.Handle(context.Background(), u)
	if len(llm.requests) != 2 {
		t.Fatalf("requests = %d, want 2", len(llm.requests))
	}
	if last := llm.requests[0].Messages; last[len(last)-1].Content != "Owner: привет" {
		t.Fatalf("group turn = %q", last[len(last)-1].Content)
	}
}

func TestDailyLimitAndPoliteErrors(t *testing.T) {
	llm := &fakeLLM{answer: func(xai.Request) (xai.Result, error) {
		return xai.Result{}, &xai.APIError{Status: 429, Body: "rate limited"}
	}}
	b, api := newBot(llm)
	b.DailyLimit = 1
	b.Handle(context.Background(), msg("private", 100, "q1"))
	edits := api.only("editMessageText")
	if txt := edits[len(edits)-1].Params["text"].(string); !strings.Contains(txt, "перегружен") {
		t.Fatalf("429 answer = %q", txt)
	}
	b.Handle(context.Background(), msg("private", 100, "q2"))
	sends := api.only("sendMessage")
	if txt := sends[len(sends)-1].Params["text"].(string); !strings.Contains(txt, "лимит") {
		t.Fatalf("over the limit = %q", txt)
	}
	if len(llm.requests) != 1 {
		t.Fatalf("the limit let %d requests through", len(llm.requests))
	}
	b.Now = func() time.Time { return time.Now().Add(24 * time.Hour) }
	b.Handle(context.Background(), msg("private", 100, "q3"))
	if len(llm.requests) != 2 {
		t.Fatal("the limit did not reset the next day")
	}
}

func TestCabinetCommandsWithoutCabinetSayNotConnected(t *testing.T) {
	b, api := newBot(echo(""))
	for _, c := range []string{"/state", "/tasks", "/add купить", "/activity", "/vault", BtnState, BtnTasks} {
		b.Handle(context.Background(), msg("private", 100, c))
	}
	for _, s := range api.only("sendMessage") {
		if s.Params["text"] != NotConnected {
			t.Fatalf("answer = %q", s.Params["text"])
		}
	}
}

func fakeCabinet(t *testing.T) (*cabinet.Client, *[]string) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sca_test" {
			w.WriteHeader(401)
			_, _ = w.Write([]byte(`{"error":"unauthorized","message":"bad token"}`))
			return
		}
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path+"?"+r.URL.RawQuery)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/state":
			_, _ = w.Write([]byte(`{"at":"2026-12-12T09:00:00Z","modules":{"boards":{"open":3,"overdue":1}}}`))
		case "GET /api/v1/cards":
			_, _ = w.Write([]byte(`{"items":[{"id":"c1","column":"todo","title":"Касса"},{"id":"c2","column":"in progress","title":"12 товаров"}],"total":7}`))
		case "POST /api/v1/cards":
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			_, _ = w.Write([]byte(`{"id":"c9","column":"todo","title":` + strings.TrimSpace(mustJSON(in["title"])) + `}`))
		case "POST /api/v1/cards/c1/move":
			var in map[string]string
			_ = json.NewDecoder(r.Body).Decode(&in)
			_, _ = w.Write([]byte(`{"id":"c1","column":` + mustJSON(in["column"]) + `,"title":"Касса"}`))
		case "GET /api/v1/activity":
			_, _ = w.Write([]byte(`{"items":[{"at":"2026-12-12T08:00:00Z","actor":{"kind":"user","name":"owner"},"action":"create","entity":"card","summary":"Создана карточка Касса"}],"total":1}`))
		case "GET /api/v1/vault":
			_, _ = w.Write([]byte(`{"exists":true,"locked":false,"secrets":4,"passwords":2,"values":"MUST-NOT-LEAK"}`))
		default:
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":"not_found","message":"no route"}`))
		}
	}))
	t.Cleanup(srv.Close)
	return &cabinet.Client{BaseURL: srv.URL, Token: "sca_test", HTTP: srv.Client()}, &seen
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

func TestCabinetTasksButtonsMoveCards(t *testing.T) {
	cab, seen := fakeCabinet(t)
	b, api := newBot(echo(""))
	b.Cabinet = cab
	b.Handle(context.Background(), msg("private", 100, "/tasks"))
	s := api.only("sendMessage")[0]
	text := s.Params["text"].(string)
	if !strings.Contains(text, "1–2 из 7") || !strings.Contains(text, "Касса") {
		t.Fatalf("tasks page = %q", text)
	}
	raw, _ := json.Marshal(s.Params["reply_markup"])
	if !strings.Contains(string(raw), `"t:d:0:c1"`) || !strings.Contains(string(raw), `"t:w:0:c2"`) || !strings.Contains(string(raw), `"t:p:5"`) {
		t.Fatalf("task buttons = %s", raw)
	}
	b.Handle(context.Background(), botapi.Update{CallbackQuery: &botapi.CallbackQuery{ID: "cb", From: botapi.User{ID: 100},
		Message: &botapi.Message{MessageID: 1, Chat: botapi.Chat{ID: 100, Type: "private"}}, Data: "t:d:0:c1"}})
	ans := api.only("answerCallbackQuery")
	if len(ans) != 1 || !strings.Contains(ans[0].Params["text"].(string), "Готово") {
		t.Fatalf("callback answer = %+v", ans)
	}
	joined := strings.Join(*seen, "\n")
	if !strings.Contains(joined, "POST /api/v1/cards/c1/move") || !strings.Contains(joined, "open=true") {
		t.Fatalf("smartycab calls:\n%s", joined)
	}
}

func TestCabinetAddActivityVaultState(t *testing.T) {
	cab, _ := fakeCabinet(t)
	b, api := newBot(echo(""))
	b.Cabinet = cab
	b.Handle(context.Background(), msg("private", 100, "/add Позвонить директору"))
	b.Handle(context.Background(), msg("private", 100, "/activity"))
	b.Handle(context.Background(), msg("private", 100, "/vault"))
	b.Handle(context.Background(), msg("private", 100, BtnState))
	b.Handle(context.Background(), msg("private", 100, BtnNewTask))
	b.Handle(context.Background(), msg("private", 100, "Через кнопку"))
	var texts []string
	for _, s := range api.only("sendMessage") {
		texts = append(texts, s.Params["text"].(string))
	}
	all := strings.Join(texts, "\n---\n")
	for _, want := range []string{"Задача добавлена: «Позвонить директору»", "Создана карточка Касса", "Хранилище открыто. Секретов: 4, паролей: 2", "boards: open 3, overdue 1", "Задача добавлена: «Через кнопку»"} {
		if !strings.Contains(all, want) {
			t.Errorf("missing %q in:\n%s", want, all)
		}
	}
	if strings.Contains(all, "MUST-NOT-LEAK") || strings.Contains(all, "sca_test") {
		t.Fatal("a secret reached the chat")
	}
}

func TestGrokUsesReadOnlyCabinetTools(t *testing.T) {
	cab, seen := fakeCabinet(t)
	round := 0
	llm := &fakeLLM{answer: func(req xai.Request) (xai.Result, error) {
		round++
		if round == 1 {
			for _, tl := range req.Tools {
				if strings.Contains(tl.Function.Name, "move") || strings.Contains(tl.Function.Name, "add") {
					t.Errorf("a write tool is offered to the model: %s", tl.Function.Name)
				}
			}
			tc := xai.ToolCall{ID: "t1", Type: "function"}
			tc.Function.Name, tc.Function.Arguments = "list_cards", `{}`
			return xai.Result{ToolCalls: []xai.ToolCall{tc}}, nil
		}
		last := req.Messages[len(req.Messages)-1]
		if last.Role != "tool" || !strings.Contains(last.Content, "Касса") {
			t.Errorf("tool result = %+v", last)
		}
		return xai.Result{Content: "У вас 7 задач."}, nil
	}}
	b, api := newBot(llm)
	b.Cabinet = cab
	b.Handle(context.Background(), msg("private", 100, "что у меня по задачам?"))
	edits := api.only("editMessageText")
	if edits[len(edits)-1].Params["text"] != "У вас 7 задач." {
		t.Fatalf("final = %v", edits[len(edits)-1].Params["text"])
	}
	for _, s := range *seen {
		if !strings.HasPrefix(s, "GET ") {
			t.Fatalf("the model made a write call: %s", s)
		}
	}
}

func TestInlineModeAnswersWithArticles(t *testing.T) {
	b, api := newBot(echo("Париж."))
	b.Handle(context.Background(), botapi.Update{InlineQuery: &botapi.InlineQuery{ID: "iq", From: botapi.User{ID: 100}, Query: "столица Франции"}})
	a := api.only("answerInlineQuery")
	if len(a) != 1 {
		t.Fatalf("answerInlineQuery = %d", len(a))
	}
	raw, _ := json.Marshal(a[0].Params["results"])
	if !strings.Contains(string(raw), "Париж.") || !strings.Contains(string(raw), `"article"`) {
		t.Fatalf("results = %s", raw)
	}
}
