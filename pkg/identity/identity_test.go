package identity

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestLocalIDRange(t *testing.T) {
	if MinLocalID != 1<<52 || MaxLocalID != 1<<53 {
		t.Fatalf("range %d %d", MinLocalID, MaxLocalID)
	}
	if IsLocalID(1) || IsLocalID(-100123) || !IsLocalID(MinLocalID) || IsLocalID(MaxLocalID) {
		t.Fatal("IsLocalID")
	}
	a := NewAllocator(0)
	id, err := a.Next()
	if err != nil || id != MinLocalID {
		t.Fatalf("first %d %v", id, err)
	}
	if !IsLocalID(id) {
		t.Fatal("allocated id not in range")
	}
}

func TestSessionHMAC(t *testing.T) {
	auth, err := NewAuthenticator([]byte("test-secret-32-bytes-minimum-ok!"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	ident := Identity{UserID: "abc", ChatID: MinLocalID, FirstName: "Ada"}
	tok, _, err := auth.Issue(ident)
	if err != nil {
		t.Fatal(err)
	}
	got, err := auth.Verify(tok)
	if err != nil || got.UserID != "abc" || got.ChatID != MinLocalID {
		t.Fatalf("%v %+v", err, got)
	}
	if _, err := auth.Verify(tok + "x"); err == nil {
		t.Fatal("tamper")
	}

	req := httptest.NewRequest(http.MethodGet, "/chat/stream?user=attacker", nil)
	if _, err := auth.SessionFromRequest(req); err == nil {
		t.Fatal("must not trust ?user=")
	}
	req.Header.Set("X-User-ID", "attacker")
	if _, err := auth.SessionFromRequest(req); err == nil {
		t.Fatal("must not trust X-User-ID")
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	got, err = auth.SessionFromRequest(req)
	if err != nil || got.UserID != "abc" {
		t.Fatalf("bearer %v %+v", err, got)
	}
}

func TestCanonicalProvider(t *testing.T) {
	if CanonicalProvider(ProviderWebApp) != ProviderTelegram {
		t.Fatal("webapp is telegram")
	}
}
