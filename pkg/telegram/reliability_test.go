package telegram

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/clock"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/metrics"
	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

func TestMemoryDedupTTL(t *testing.T) {
	d := NewMemoryDedup(time.Second)
	now := time.Unix(10, 0)
	if d.Seen(1, now) {
		t.Fatal("first seen")
	}
	if !d.Seen(1, now.Add(500*time.Millisecond)) {
		t.Fatal("duplicate")
	}
	if d.Seen(1, now.Add(2*time.Second)) {
		t.Fatal("expired should be new")
	}
	if d.Seen(2, now) {
		t.Fatal("other id")
	}
}

func TestLimiterPerChatFakeClock(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_000, 0))
	lim := NewLimiter(clk, nil)
	ctx := context.Background()
	if err := lim.Wait(ctx, 7, ChatPrivate); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- lim.Wait(ctx, 7, ChatPrivate) }()
	select {
	case <-done:
		t.Fatal("second wait returned before Advance")
	case <-time.After(30 * time.Millisecond):
	}
	clk.Advance(time.Second)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("did not wake")
	}
}

func TestLimiterGroupWindowFakeClock(t *testing.T) {
	clk := clock.NewFake(time.Unix(5_000, 0))
	lim := NewLimiter(clk, nil)
	ctx := context.Background()
	for i := 0; i < GroupWindowN; i++ {
		if err := lim.Wait(ctx, 9, ChatGroup); err != nil {
			t.Fatal(err)
		}
		clk.Advance(PerChatInterval)
	}
	done := make(chan error, 1)
	go func() { done <- lim.Wait(ctx, 9, ChatGroup) }()
	select {
	case <-done:
		t.Fatal("21st group message should wait")
	case <-time.After(30 * time.Millisecond):
	}
	clk.Advance(GroupWindow)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("group window did not release")
	}
}

func TestSendQueuePriorityAndShutdown(t *testing.T) {
	var mu sync.Mutex
	var order []string
	send := func(_ context.Context, msgs []botapi.OutgoingMessage) error {
		mu.Lock()
		defer mu.Unlock()
		order = append(order, msgs[0].Text)
		return nil
	}
	clk := clock.NewFake(time.Unix(1, 0))
	q := NewSendQueue(QueueConfig{Size: 8, Workers: 1}, nil, nil, send, nil, clk)
	ctx := context.Background()
	if err := q.Submit(ctx, PriorityBroadcast, 1, ChatPrivate, []botapi.OutgoingMessage{botapi.OutgoingText(1, "b", nil)}); err != nil {
		t.Fatal(err)
	}
	if err := q.Submit(ctx, PriorityInteractive, 1, ChatPrivate, []botapi.OutgoingMessage{botapi.OutgoingText(1, "i", nil)}); err != nil {
		t.Fatal(err)
	}
	if err := q.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(order) != 2 {
		t.Fatalf("order = %v", order)
	}
}

func TestSendQueueSkipsInactive(t *testing.T) {
	called := 0
	send := func(context.Context, []botapi.OutgoingMessage) error {
		called++
		return nil
	}
	rec := NewMemoryRecipients()
	rec.Set(Recipient{ChatID: 5, Status: RecipientInactive})
	q := NewSendQueue(QueueConfig{Size: 4, Workers: 1}, nil, rec, send, nil, clock.Real())
	if err := q.Submit(context.Background(), PriorityInteractive, 5, ChatPrivate, []botapi.OutgoingMessage{botapi.OutgoingText(5, "x", nil)}); err != nil {
		t.Fatal(err)
	}
	_ = q.Shutdown(context.Background())
	if called != 0 {
		t.Fatalf("called = %d", called)
	}
}

func TestForbiddenMarksInactive(t *testing.T) {
	api := newFakeAPI(t)
	api.failThenOK("sendMessage", 403, 0)
	rec := NewMemoryRecipients()
	engineBot := engine.New(func(_ context.Context, c *engine.Context) error {
		c.Reply("hi", nil)
		return nil
	})
	client, err := NewClient("123456:TESTTOKEN", syncedGate(), engineBot, Options{
		SkipGetMe:  true,
		ServerURL:  api.url(),
		Recipients: rec,
	})
	if err != nil {
		t.Fatal(err)
	}
	err = client.transport.Process(context.Background(), client.bot, &models.Update{
		ID: 1,
		Message: &models.Message{
			ID: 1, Date: 1, Chat: models.Chat{ID: 44, Type: models.ChatTypePrivate},
			From: &models.User{ID: 44, FirstName: "A"}, Text: "x",
		},
	})
	if err == nil {
		t.Fatal("expected forbidden")
	}
	if !errors.Is(err, tgbot.ErrorForbidden) {
		t.Fatalf("err = %v", err)
	}
	got, ok := rec.Get(44)
	if !ok || got.Status != RecipientInactive {
		t.Fatalf("recipient = %+v ok=%v", got, ok)
	}
}

func TestMyChatMemberBlocked(t *testing.T) {
	rec := NewMemoryRecipients()
	engineBot := engine.New(func(context.Context, *engine.Context) error { return nil })
	tr := NewWithOptions(syncedGate(), engineBot, Options{Recipients: rec})
	err := tr.Process(context.Background(), nil, &models.Update{
		ID: 3,
		MyChatMember: &models.ChatMemberUpdated{
			Chat: models.Chat{ID: 99, Type: models.ChatTypePrivate},
			From: models.User{ID: 99, FirstName: "U"},
			NewChatMember: models.ChatMember{
				Type:   models.ChatMemberTypeBanned,
				Banned: &models.ChatMemberBanned{Status: models.ChatMemberTypeBanned, User: &models.User{ID: 99, FirstName: "U"}},
			},
			OldChatMember: models.ChatMember{
				Type:   models.ChatMemberTypeMember,
				Member: &models.ChatMemberMember{Status: models.ChatMemberTypeMember, User: &models.User{ID: 99}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	got, ok := rec.Get(99)
	if !ok || got.Status != RecipientInactive {
		t.Fatalf("got %+v ok=%v", got, ok)
	}
}

func TestDedupDropsSecondUpdate(t *testing.T) {
	n := 0
	engineBot := engine.New(func(context.Context, *engine.Context) error {
		n++
		return nil
	})
	tr := NewWithOptions(syncedGate(), engineBot, Options{Dedup: NewMemoryDedup(time.Hour)})
	u := &models.Update{ID: 8, Message: &models.Message{Chat: models.Chat{ID: 1, Type: models.ChatTypePrivate}, Text: "a"}}
	if err := tr.Process(context.Background(), nil, u); err != nil {
		t.Fatal(err)
	}
	if err := tr.Process(context.Background(), nil, u); err != nil {
		t.Fatal(err)
	}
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
		SkipGetMe:          true,
		ServerURL:          api.url(),
		WebhookSecretToken: "secret",
		AsyncWebhook:       true,
		WebhookQueueSize:   4,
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

func TestMapUpdateMyChatMember(t *testing.T) {
	got := MapUpdate(&models.Update{
		ID: 1,
		MyChatMember: &models.ChatMemberUpdated{
			Chat: models.Chat{ID: 2, Type: models.ChatTypePrivate},
			From: models.User{ID: 3, FirstName: "A"},
			NewChatMember: models.ChatMember{
				Type:   models.ChatMemberTypeMember,
				Member: &models.ChatMemberMember{User: &models.User{ID: 3, FirstName: "A"}},
			},
		},
	})
	if got.MyChatMember == nil || got.MyChatMember.NewChatMember.Status != "member" || got.MyChatMember.Chat.ID != 2 {
		t.Fatalf("%+v", got.MyChatMember)
	}
	ctx := engine.NewContext(got)
	if ctx.ChatID != 2 || ctx.From == nil || ctx.From.ID != 3 {
		t.Fatalf("engine %+v", ctx)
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
		SkipGetMe: true,
		ServerURL: api.url(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Send(context.Background(), []botapi.OutgoingMessage{botapi.OutgoingText(1, "hi", nil)}); err != nil {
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
		SkipGetMe: true,
		ServerURL: api.url(),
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
}

func TestMetricsRateLimitWait(t *testing.T) {
	var m metrics.Registry
	clk := clock.NewFake(time.Unix(1, 0))
	lim := NewLimiter(clk, &m)
	_ = lim.Wait(context.Background(), 1, ChatPrivate)
	done := make(chan struct{})
	go func() {
		_ = lim.Wait(context.Background(), 1, ChatPrivate)
		close(done)
	}()
	time.Sleep(20 * time.Millisecond)
	clk.Advance(time.Second)
	<-done
	if m.Get("bot_rate_limit_waits_total") < 1 {
		t.Fatalf("waits = %d", m.Get("bot_rate_limit_waits_total"))
	}
}
