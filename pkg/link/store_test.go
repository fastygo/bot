package link

import (
	"strconv"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/identity"
)

func TestLinkResolveAndMigrate(t *testing.T) {
	s := NewStore()
	id := identity.NewUserID()
	ident := identity.Identity{UserID: id, ChatID: identity.MinLocalID, FirstName: "Ada"}
	if err := s.PutIdentity(ident); err != nil {
		t.Fatal(err)
	}
	if err := s.Link(id, identity.ProviderLocal, "local-ada"); err != nil {
		t.Fatal(err)
	}
	got, ok := s.Resolve(identity.ProviderLocal, "local-ada")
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
	got, ok = s.Resolve(identity.ProviderTelegram, tgID)
	if !ok || got.UserID != id {
		t.Fatalf("telegram bind %v %+v", ok, got)
	}
	// webapp canonicalizes to telegram
	if err := s.Link(id, identity.ProviderWebApp, tgID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Resolve(identity.ProviderTelegram, tgID); !ok {
		t.Fatal("webapp alias")
	}
	if _, err := s.MigrateTelegram(tok, tgID); err == nil {
		t.Fatal("token reuse")
	}
}
