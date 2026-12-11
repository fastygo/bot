package link

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/identity"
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
	if err := store.LinkTelegram(id, 42); err != nil {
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

func TestRedeemLinksAndIsSingleUse(t *testing.T) {
	store := NewMemoryStore()
	tok := NewTokens([]byte("k"), store, time.Hour)
	now := time.Unix(1_700_000_000, 0)
	token, err := tok.Issue("acct", now)
	if err != nil {
		t.Fatal(err)
	}
	id, err := tok.Redeem(token, identity.ProviderTelegram, "42", now)
	if err != nil || id != "acct" {
		t.Fatalf("id=%q err=%v", id, err)
	}
	if got, ok, _ := store.Resolve(identity.ProviderTelegram, "42"); !ok || got != "acct" {
		t.Fatalf("resolve %q %v", got, ok)
	}
	if _, err := tok.Redeem(token, identity.ProviderTelegram, "43", now); !errors.Is(err, ErrUsed) {
		t.Fatalf("reuse err=%v", err)
	}
	if _, ok, _ := store.Resolve(identity.ProviderTelegram, "43"); ok {
		t.Fatal("reused token must not bind")
	}
}

func TestTokensRequireStore(t *testing.T) {
	tok := NewTokens([]byte("k"), nil, time.Hour)
	token, err := tok.Issue("u", time.Unix(1, 0))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tok.Consume(token, time.Unix(2, 0)); !errors.Is(err, ErrNoStore) {
		t.Fatalf("err=%v", err)
	}
}

func validStartCharset(s string) bool {
	for _, r := range s {
		ok := (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
		if !ok {
			return false
		}
	}
	return true
}

func TestTokensFitStartParamForGeneratedUserIDs(t *testing.T) {
	store := NewMemoryStore()
	tok := NewTokens([]byte("k"), store, time.Hour)
	now := time.Unix(1_700_000_000, 0)
	id := string(identity.NewUserID())
	token, err := tok.Issue(id, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(token) > StartParamMax || !validStartCharset(token) {
		t.Fatalf("token %q (%d chars)", token, len(token))
	}
	got, err := tok.Consume(token, now)
	if err != nil || got != id {
		t.Fatalf("got %q err=%v", got, err)
	}
	// Mixed-case or long raw ids that cannot fit are rejected, not truncated.
	if _, err := tok.Issue(strings.Repeat("X", 40), now); !errors.Is(err, ErrLimit) {
		t.Fatalf("long id err=%v", err)
	}
}
