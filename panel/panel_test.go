package botpanel

import "testing"

func TestNewAdminPanel(t *testing.T) {
	p, err := NewAdminPanel()
	if err != nil {
		t.Fatal(err)
	}
	if p.ID() != "bot-admin" {
		t.Fatalf("id=%s", p.ID())
	}
	if len(p.Pages()) == 0 {
		t.Fatal("expected pages")
	}
}
