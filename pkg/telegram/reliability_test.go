package telegram

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/metrics"
	"github.com/fastygo/bot/pkg/reliability"
)

func TestForbiddenMarksInactive(t *testing.T) {
	api := newFakeAPI(t)
	api.failThenOK("sendMessage", 403, 0)
	engineBot := engine.New(func(_ context.Context, c *engine.Context) error {
		c.Reply("hi", nil)
		return nil
	})
	client, err := NewClient("123456:TESTTOKEN", syncedGate(), engineBot, Options{
		ServerURL: api.url(),
		Pipeline:  reliability.NewPipeline(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	client.handleUpdate(context.Background(), botapi.Update{
		UpdateID: 1,
		Message: &botapi.Message{
			MessageID: 1, Date: 1, Chat: botapi.Chat{ID: 44, Type: botapi.ChatTypePrivate},
			From: &botapi.User{ID: 44, FirstName: "A"}, Text: "x",
		},
	})
	if !client.Pipeline().Inactive.IsInactive(44) {
		t.Fatal("403 should mark chat inactive")
	}
	var apiErr *botapi.APIError
	if err := client.Send(context.Background(), []botapi.Method{
		&botapi.SendMessage{ChatID: botapi.NewChatID(44), Text: "again"},
	}); err != nil && !errors.Is(err, reliability.ErrRecipientInactive) {
		if errors.As(err, &apiErr) {
			t.Fatalf("send after inactive: %v", err)
		}
	}
	if api.count("sendMessage") != 1 {
		t.Fatalf("inactive send should be skipped, methods=%v", api.methods())
	}
}

func TestMyChatMemberBlocked(t *testing.T) {
	api := newFakeAPI(t)
	engineBot := engine.New(func(context.Context, *engine.Context) error { return nil })
	client, err := NewClient("123456:TESTTOKEN", syncedGate(), engineBot, Options{
		ServerURL: api.url(),
		Pipeline:  reliability.NewPipeline(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	client.handleUpdate(context.Background(), botapi.Update{
		UpdateID: 3,
		MyChatMember: &botapi.ChatMemberUpdated{
			Chat: botapi.Chat{ID: 99, Type: botapi.ChatTypePrivate},
			From: botapi.User{ID: 99, FirstName: "U"},
			NewChatMember: botapi.ChatMember{
				Status: botapi.ChatMemberStatusKicked,
				User:   botapi.User{ID: 99, FirstName: "U"},
			},
		},
	})
	if !client.Pipeline().Inactive.IsInactive(99) {
		t.Fatal("kicked should mark inactive")
	}
}

func TestDedupDropsSecondUpdate(t *testing.T) {
	n := 0
	engineBot := engine.New(func(context.Context, *engine.Context) error {
		n++
		return nil
	})
	api := newFakeAPI(t)
	client, err := NewClient("123456:TESTTOKEN", syncedGate(), engineBot, Options{
		ServerURL: api.url(),
		Pipeline:  reliability.NewPipeline(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	u := botapi.Update{UpdateID: 8, Message: &botapi.Message{Chat: botapi.Chat{ID: 1, Type: botapi.ChatTypePrivate}, Text: "a"}}
	client.handleUpdate(context.Background(), u)
	client.handleUpdate(context.Background(), u)
	if n != 1 {
		t.Fatalf("handled %d", n)
	}
}

func TestAsyncWebhookAcksThenProcesses(t *testing.T) {
	gate := syncedGate()
	handled := make(chan botapi.Update, 1)
	engineBot := engine.New(func(_ context.Context, c *engine.Context) error {
		handled <- c.Update
		return nil
	})
	api := newFakeAPI(t)
	client, err := NewClient("123456:TESTTOKEN", gate, engineBot, Options{
		ServerURL:          api.url(),
		WebhookSecretToken: "secret",
		AsyncWebhook:       true,
		WebhookQueueSize:   4,
		Pipeline:           reliability.NewPipeline(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Shutdown(context.Background()) })
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"update_id":9,"message":{"message_id":1,"date":1,"chat":{"id":5,"type":"private"},"text":"hi"}}`))
	req.Header.Set("X-Telegram-Bot-Api-Secret-Token", "secret")
	rec := httptest.NewRecorder()
	client.HTTPHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	select {
	case u := <-handled:
		if u.Message == nil || u.Message.Text != "hi" {
			t.Fatalf("%+v", u)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("async worker did not run")
	}
}

func TestDefaultAllowedUpdatesIncludesMembers(t *testing.T) {
	got := strings.Join(DefaultAllowedUpdates(), ",")
	if !strings.Contains(got, "my_chat_member") || !strings.Contains(got, "chat_member") {
		t.Fatalf("allowed = %s", got)
	}
}

func TestRedactBotTokenPattern(t *testing.T) {
	const token = "123456:SECRET-VALUE-ABCDEFGHIJ"
	got := Redact("error https://api.telegram.org/bot" + token + "/sendMessage X-Telegram-Bot-Api-Secret-Token: abc")
	if strings.Contains(got, token) || strings.Contains(got, "SECRET-VALUE") {
		t.Fatalf("leaked: %q", got)
	}
}

func TestClientSend(t *testing.T) {
	api := newFakeAPI(t)
	client, err := NewClient("123456:TESTTOKEN", syncedGate(), engine.New(func(context.Context, *engine.Context) error { return nil }), Options{
		ServerURL: api.url(),
		Pipeline:  reliability.NewPipeline(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Send(context.Background(), []botapi.Method{
		&botapi.SendMessage{ChatID: botapi.NewChatID(1), Text: "hi"},
	}); err != nil {
		t.Fatal(err)
	}
	if api.count("sendMessage") != 1 {
		t.Fatalf("methods %v", api.methods())
	}
}

func TestSetChatMenuButton(t *testing.T) {
	api := newFakeAPI(t)
	api.result["setChatMenuButton"] = `true`
	client, err := NewClient("123456:TESTTOKEN", syncedGate(), engine.New(func(context.Context, *engine.Context) error { return nil }), Options{
		ServerURL: api.url(),
		Pipeline:  reliability.NewPipeline(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.SetChatMenuButton(context.Background(), 0, botapi.MenuButtonWebAppValue("App", "https://example/app")); err != nil {
		t.Fatal(err)
	}
	if api.count("setChatMenuButton") != 1 {
		t.Fatalf("methods %v", api.methods())
	}
	body := api.bodyOf("setChatMenuButton")
	if _, ok := body["chat_id"]; ok {
		t.Fatalf("default menu button should omit chat_id: %v", body)
	}
}

func TestMetricsOnSend(t *testing.T) {
	var m metrics.Registry
	api := newFakeAPI(t)
	client, err := NewClient("123456:TESTTOKEN", syncedGate(), engine.New(func(context.Context, *engine.Context) error { return nil }), Options{
		ServerURL: api.url(),
		Metrics:   &m,
		Pipeline:  reliability.NewPipeline(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Send(context.Background(), []botapi.Method{
		&botapi.SendMessage{ChatID: botapi.NewChatID(1), Text: "hi"},
	}); err != nil {
		t.Fatal(err)
	}
	if m.Get("bot_sends_total", "channel", "telegram", "result", "ok") < 1 {
		t.Fatalf("sends = %d", m.Get("bot_sends_total", "channel", "telegram", "result", "ok"))
	}
}

func TestEnqueueBroadcastAsyncQueue(t *testing.T) {
	api := newFakeAPI(t)
	client, err := NewClient("123456:TESTTOKEN", syncedGate(), engine.New(func(context.Context, *engine.Context) error { return nil }), Options{
		ServerURL:  api.url(),
		AsyncQueue: true,
		Pipeline:   reliability.NewPipeline(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.EnqueueBroadcast(context.Background(), []botapi.Method{
		&botapi.SendMessage{ChatID: botapi.NewChatID(1), Text: "blast"},
	}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if api.count("sendMessage") >= 1 {
			_ = client.Shutdown(context.Background())
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	_ = client.Shutdown(context.Background())
	t.Fatalf("broadcast not sent, methods=%v", api.methods())
}
