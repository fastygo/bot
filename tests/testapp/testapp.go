// Package testapp starts the real bot server for tests: a fresh SQLite database in a temp dir, migrations run, the
// HTTP handler behind httptest, the framework logs captured, CLI calls through the app's console, and small helpers
// for the client API (as the owner, with the host token) and the Bot API (with a bot token).
package testapp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/fastygo/bot/bootstrap"
)

// App is one running test application.
type App struct {
	App     *laravel.App
	Wired   *bootstrap.App
	Server  *httptest.Server
	DataDir string
	Host    string // the host token (owner)
	logs    *syncBuffer
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// New starts the app on a fresh database and creates the host token.
func New(t *testing.T) *App {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("BOT_DATA_DIR", dir)
	t.Setenv("DATABASE_URL", "sqlite://"+filepath.ToSlash(filepath.Join(dir, "bot.sqlite")))
	t.Setenv("APP_ENV", "testing")
	logs := &syncBuffer{}
	w := bootstrap.New()
	opts := w.Options
	opts.Logger = slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, errOut, err := call(app, "migrate", "--force"); err != nil {
		t.Fatalf("migrate: %v %s", err, errOut)
	}
	srv := httptest.NewServer(app)
	t.Cleanup(func() {
		srv.Close()
		w.Supervisor.StopAll()
		_ = app.Close()
	})
	a := &App{App: app, Wired: w, Server: srv, DataDir: dir, logs: logs}
	out, _ := a.CLI(t, "token", "new")
	a.Host = strings.TrimSpace(out)
	if a.Host == "" || strings.ContainsAny(a.Host, " \n") {
		t.Fatalf("token new printed %q, want exactly one token line", out)
	}
	return a
}

func call(app *laravel.App, args ...string) (string, string, error) {
	var out, errOut bytes.Buffer
	err := app.Call(context.Background(), console.New(strings.NewReader(""), &out, &errOut), args...)
	return out.String(), errOut.String(), err
}

// CLI runs a console command and returns stdout and stderr.
func (a *App) CLI(t *testing.T, args ...string) (stdout, stderr string) {
	t.Helper()
	out, errOut, err := call(a.App, args...)
	if err != nil {
		t.Fatalf("bot %s: %v; %s", strings.Join(args, " "), err, errOut)
	}
	return out, errOut
}

// Logs returns everything the framework logged so far.
func (a *App) Logs() string { return a.logs.String() }

// Do sends one request; auth is the bearer token ("" for none). body is JSON-encoded unless it is a string.
func (a *App) Do(t *testing.T, method, path, auth string, body any) (int, []byte) {
	t.Helper()
	var r io.Reader
	switch b := body.(type) {
	case nil:
	case string:
		r = strings.NewReader(b)
	default:
		raw, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		r = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, a.Server.URL+path, r)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	c := *a.Server.Client()
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	res, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

// Owner calls the client API as the owner and decodes a 2xx answer into out (nil: ignore).
func (a *App) Owner(t *testing.T, method, path string, body, out any) {
	t.Helper()
	status, raw := a.Do(t, method, path, a.Host, body)
	if status/100 != 2 {
		t.Fatalf("%s %s: %d %s", method, path, status, raw)
	}
	if out != nil {
		if err := json.Unmarshal(raw, out); err != nil {
			t.Fatalf("%s %s: decode %v: %s", method, path, err, raw)
		}
	}
}

// BotResponse is a Bot API envelope.
type BotResponse struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
}

// Bot calls a Bot API method with JSON params.
func (a *App) Bot(t *testing.T, token, method string, params any) (int, BotResponse) {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	status, raw := a.Do(t, http.MethodPost, "/bot"+token+"/"+method, "", params)
	var r BotResponse
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatalf("%s: not a Bot API envelope: %s", method, raw)
	}
	return status, r
}

// BotOK calls a method, fails unless ok, and decodes result into out.
func (a *App) BotOK(t *testing.T, token, method string, params, out any) json.RawMessage {
	t.Helper()
	status, r := a.Bot(t, token, method, params)
	if status != 200 || !r.OK {
		t.Fatalf("%s: %d %s", method, status, r.Description)
	}
	if out != nil {
		if err := json.Unmarshal(r.Result, out); err != nil {
			t.Fatalf("%s: decode %v: %s", method, err, r.Result)
		}
	}
	return r.Result
}

// ChatView is the part of the client chat view tests read.
type ChatView struct {
	ID            int64           `json:"id"`
	Type          string          `json:"type"`
	Title         string          `json:"title"`
	ReplyKeyboard json.RawMessage `json:"reply_keyboard"`
}

// Message is the part of a Bot API message tests read.
type Message struct {
	MessageID int64 `json:"message_id"`
	From      struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
		IsBot    bool   `json:"is_bot"`
	} `json:"from"`
	Chat struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
	Text        string          `json:"text"`
	EditDate    int64           `json:"edit_date"`
	ReplyMarkup json.RawMessage `json:"reply_markup"`
	ViaBot      *struct {
		Username string `json:"username"`
	} `json:"via_bot"`
}

// Private opens the owner's private chat with username.
func (a *App) Private(t *testing.T, username string) ChatView {
	t.Helper()
	var c ChatView
	a.Owner(t, http.MethodPost, "/api/v1/chats/private", map[string]string{"username": username}, &c)
	return c
}

// Say sends text as the owner.
func (a *App) Say(t *testing.T, chatID int64, text string) Message {
	t.Helper()
	var m Message
	a.Owner(t, http.MethodPost, "/api/v1/chats/"+itoa(chatID)+"/messages", map[string]any{"text": text}, &m)
	return m
}

// History returns a chat's messages as the owner sees them.
func (a *App) History(t *testing.T, chatID int64) []Message {
	t.Helper()
	var h struct {
		Messages []Message `json:"messages"`
	}
	a.Owner(t, http.MethodGet, "/api/v1/chats/"+itoa(chatID)+"/messages", nil, &h)
	return h.Messages
}

var tokenRe = regexp.MustCompile(`\b\d+:[A-Za-z0-9_-]{30,}\b`)

// Event is one server-sent event from /api/v1/events.
type Event struct{ Name, Data string }

// Events subscribes to the owner's live events until the test ends; it returns after the "ready" event.
func (a *App) Events(t *testing.T) <-chan Event {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, a.Server.URL+"/api/v1/events", nil)
	req.Header.Set("Authorization", "Bearer "+a.Host)
	res, err := a.Server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan Event, 256)
	ready := make(chan struct{})
	go func() {
		defer res.Body.Close()
		defer close(ch)
		sc := bufio.NewScanner(res.Body)
		sc.Buffer(make([]byte, 64*1024), 1<<20)
		var ev Event
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "event:"):
				ev.Name = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
			case strings.HasPrefix(line, "data:"):
				ev.Data += strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			case line == "":
				if ev.Name == "ready" {
					close(ready)
				} else if ev.Name != "" || ev.Data != "" {
					select {
					case ch <- ev:
					default:
					}
				}
				ev = Event{}
			}
		}
	}()
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("no ready event")
	}
	return ch
}

// TokenIn returns the first bot token in s.
func TokenIn(s string) string { return tokenRe.FindString(s) }

// NewBot creates a bot through the BotFather chat and returns its token, read from the live event: the stored
// message has it redacted.
func (a *App) NewBot(t *testing.T, name, username string) string {
	t.Helper()
	events := a.Events(t)
	bf := a.Private(t, "BotFather")
	a.Say(t, bf.ID, "/newbot")
	a.Say(t, bf.ID, name)
	a.Say(t, bf.ID, username)
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				t.Fatal("event stream closed")
			}
			if ev.Name == "message" && strings.Contains(ev.Data, "Done!") {
				var m Message
				_ = json.Unmarshal([]byte(ev.Data), &m)
				if tok := tokenRe.FindString(m.Text); tok != "" {
					return tok
				}
				t.Fatalf("BotFather did not answer with a token: %q", m.Text)
			}
		case <-deadline:
			t.Fatal("BotFather did not finish /newbot")
		}
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }
