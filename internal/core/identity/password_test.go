package identity

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"testing"
	"time"
)

// passStore is the smallest Store for the password rules: only passwords and sessions.
type passStore struct {
	Store
	pass     map[string]string
	sessions map[string]Session
}

func (p *passStore) SetPassword(_ context.Context, u, h string, _ time.Time) error {
	p.pass[u] = h
	return nil
}
func (p *passStore) PasswordHash(_ context.Context, u string) (string, error) { return p.pass[u], nil }
func (p *passStore) DeletePassword(_ context.Context, u string) (bool, error) {
	_, ok := p.pass[u]
	delete(p.pass, u)
	return ok, nil
}
func (p *passStore) InsertSession(_ context.Context, h string, s Session) error {
	p.sessions[h] = s
	return nil
}

func TestPasswordLoginOpensAnOwnerSession(t *testing.T) {
	st := &passStore{pass: map[string]string{}, sessions: map[string]Session{}}
	svc := &Service{Store: st, OwnerID: 7, Now: time.Now, Rand: rand.Reader}
	ctx := context.Background()
	if err := svc.SetPassword(ctx, "admin", "correct horse"); err != nil {
		t.Fatal(err)
	}
	if h := st.pass["admin"]; !strings.HasPrefix(h, "$argon2id$v=19$") || strings.Contains(h, "correct horse") {
		t.Fatalf("stored %q", h)
	}
	o, err := svc.LoginPassword(ctx, "admin", "correct horse")
	if err != nil || o.Session.UserID != 7 || o.Session.Via != ViaLogin {
		t.Fatalf("login: %+v %v", o, err)
	}
	for _, c := range [][2]string{{"admin", "wrong horse"}, {"nobody", "correct horse"}, {"", ""}} {
		if _, err := svc.LoginPassword(ctx, c[0], c[1]); !errors.Is(err, ErrUnauthorized) {
			t.Errorf("%q: %v", c[0], err)
		}
	}
	if err := svc.SetPassword(ctx, "admin", "short"); !errors.Is(err, ErrBadPassword) {
		t.Errorf("short: %v", err)
	}
	if err := svc.DeletePassword(ctx, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeletePassword(ctx, "admin"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete: %v", err)
	}
}
