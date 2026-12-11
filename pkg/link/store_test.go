package link

import (
	"strconv"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/identity"
)

func TestLinkResolveAndMigrate(t *testing.T) {
	s := NewMemoryStore()
	id := identity.NewUserID()
	ident := identity.Identity{UserID: id, ChatID: identity.MinLocalID, FirstName: "Ada"}
	if err := s.PutIdentity(ident); err != nil {
		t.Fatal(err)
	}
	if err := s.Link(string(id), identity.ProviderLocal, "local-ada"); err != nil {
		t.Fatal(err)
	}
	gotID, ok, err := s.Resolve(identity.ProviderLocal, "local-ada")
	if err != nil || !ok || gotID != string(id) {
		t.Fatalf("%v %v %v", ok, gotID, err)
	}
	got, ok := s.Identity(id)
	if !ok || got.ChatID != identity.MinLocalID {
		t.Fatalf("%v %+v", ok, got)
	}

	tgID := strconv.FormatInt(111111111, 10)
	tokens := NewTokens([]byte("secret"), s, time.Hour)
	tok, err := tokens.Issue(string(id), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got, err := tokens.Redeem(tok, identity.ProviderTelegram, tgID, time.Now()); err != nil || got != string(id) {
		t.Fatalf("%v %q", err, got)
	}
	gotID, ok, err = s.Resolve(identity.ProviderTelegram, tgID)
	if err != nil || !ok || gotID != string(id) {
		t.Fatalf("telegram bind %v %v %v", ok, gotID, err)
	}
	// webapp canonicalizes to telegram
	if err := s.Link(string(id), identity.ProviderWebApp, tgID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Resolve(identity.ProviderTelegram, tgID); !ok {
		t.Fatal("webapp alias")
	}
	if _, err := tokens.Redeem(tok, identity.ProviderTelegram, tgID, time.Now()); err == nil {
		t.Fatal("token reuse")
	}
}
