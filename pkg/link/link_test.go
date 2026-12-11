package link

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
)

func TestIssueConsumeLink(t *testing.T) {
	store := NewMemoryStore()
	tok := NewTokens([]byte("link-secret"), store, time.Hour)
	now := time.Unix(1_700_000_000, 0)
	token, err := tok.Issue("user-1", now)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) > StartParamMax {
		t.Fatalf("len %d", len(token))
	}
	if !validStartCharset(token) {
		t.Fatalf("charset %q", token)
	}
	id, err := tok.Consume(token, now.Add(time.Minute))
	if err != nil || id != "user-1" {
		t.Fatalf("id=%s err=%v", id, err)
	}
	if _, err := tok.Consume(token, now.Add(time.Minute)); err != ErrUsed {
		t.Fatalf("reuse err=%v", err)
	}
	if err := store.Link(id, 42); err != nil {
		t.Fatal(err)
	}
	tg, ok, _ := store.ByInternal("user-1")
	if !ok || tg != 42 {
		t.Fatalf("by internal %d %v", tg, ok)
	}
	internal, ok, _ := store.ByTelegram(42)
	if !ok || internal != "user-1" {
		t.Fatalf("by telegram %s %v", internal, ok)
	}
}

func TestConsumeExpiredAndTamper(t *testing.T) {
	tok := NewTokens([]byte("k"), NewMemoryStore(), time.Second)
	now := time.Unix(100, 0)
	token, err := tok.Issue("u", now)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tok.Consume(token, now.Add(2*time.Second)); err != ErrToken {
		t.Fatalf("expired %v", err)
	}
	tampered := []byte(token)
	tampered[len(tampered)/2] ^= 1
	if _, err := tok.Consume(string(tampered), now); err == nil {
		t.Fatal("tamper")
	}
}

func TestStartPayload(t *testing.T) {
	if p, ok := StartPayload("/start ab_c"); !ok || p != "ab_c" {
		t.Fatalf("%q %v", p, ok)
	}
	if p, ok := StartPayload("/start@MyBot tok"); !ok || p != "tok" {
		t.Fatalf("%q %v", p, ok)
	}
	if _, ok := StartPayload("/help x"); ok {
		t.Fatal("not start")
	}
	if p, ok := StartPayload("/start"); !ok || p != "" {
		t.Fatalf("empty payload %q %v", p, ok)
	}
}

func TestDeepLink(t *testing.T) {
	got := DeepLink("@mybot", "abc")
	if got != "https://t.me/mybot?start=abc" {
		t.Fatalf("%s", got)
	}
}

func TestOnStartMiddleware(t *testing.T) {
	store := NewMemoryStore()
	tok := NewTokens([]byte("s"), store, time.Hour)
	token, err := tok.Issue("acct", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	bot := engine.New(func(_ context.Context, c *engine.Context) error {
		c.Reply("fallback", nil)
		return nil
	}, OnStart(tok, store, nil))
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
	if len(out) != 1 || !strings.Contains(out[0].Text, "linked") {
		t.Fatalf("%+v", out)
	}
	internal, ok, _ := store.ByTelegram(99)
	if !ok || internal != "acct" {
		t.Fatalf("link %s %v", internal, ok)
	}
}
