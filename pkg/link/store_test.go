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

	tok, err := s.IssueStartToken(id, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tgID := strconv.FormatInt(111111111, 10)
	migrated, err := s.MigrateTelegram(tok, tgID)
	if err != nil || migrated.UserID != id {
		t.Fatalf("%v %+v", err, migrated)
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
	if _, err := s.MigrateTelegram(tok, tgID); err == nil {
		t.Fatal("token reuse")
	}
}
