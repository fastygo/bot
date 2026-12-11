package contract

import (
	"bufio"
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/bot/tests/testapp"
)

func TestClientAPIRequiresAuth(t *testing.T) {
	a := testapp.New(t)
	for _, p := range []string{"/api/v1/chats", "/api/v1/bots", "/api/v1/me", "/api/v1/runners"} {
		if status, _ := a.Do(t, http.MethodGet, p, "", nil); status != 401 {
			t.Errorf("%s without auth: %d", p, status)
		}
		if status, _ := a.Do(t, http.MethodGet, p, "fbh_wrong", nil); status != 401 {
			t.Errorf("%s with a wrong token: %d", p, status)
		}
	}
	if status, body := a.Do(t, http.MethodGet, "/healthz", "", nil); status != 200 || !strings.Contains(string(body), `"ok"`) {
		t.Fatalf("healthz: %d %s", status, body)
	}
}

func TestOwnerGroupAdminFlow(t *testing.T) {
	a := testapp.New(t)
	a.Owner(t, http.MethodPost, "/api/v1/users", map[string]string{"username": "alice", "first_name": "Alice"}, nil)
	var g testapp.ChatView
	a.Owner(t, http.MethodPost, "/api/v1/chats/group", map[string]any{"title": "Friends", "members": []string{"alice"}}, &g)
	var full struct {
		Members []struct {
			User struct {
				Username string `json:"username"`
				ID       int64  `json:"id"`
			} `json:"user"`
			Role string `json:"role"`
		} `json:"members"`
		MembersCount int `json:"members_count"`
	}
	a.Owner(t, http.MethodGet, "/api/v1/chats/"+strconv.FormatInt(g.ID, 10), nil, &full)
	if full.MembersCount != 2 {
		t.Fatalf("members = %+v", full)
	}
	var alice int64
	for _, m := range full.Members {
		if m.User.Username == "alice" {
			alice = m.User.ID
		}
	}
	a.Owner(t, http.MethodPut, "/api/v1/chats/"+strconv.FormatInt(g.ID, 10)+"/members/"+strconv.FormatInt(alice, 10), map[string]string{"role": "administrator"}, nil)
	a.Owner(t, http.MethodGet, "/api/v1/chats/"+strconv.FormatInt(g.ID, 10), nil, &full)
	for _, m := range full.Members {
		if m.User.Username == "alice" && m.Role != "administrator" {
			t.Fatalf("alice role = %s", m.Role)
		}
	}
	m := a.Say(t, g.ID, "hello")
	var reply testapp.Message
	a.Owner(t, http.MethodPost, "/api/v1/chats/"+strconv.FormatInt(g.ID, 10)+"/messages", map[string]any{"text": "re", "reply_to": m.MessageID}, &reply)
	a.Owner(t, http.MethodDelete, "/api/v1/chats/"+strconv.FormatInt(g.ID, 10)+"/messages/"+strconv.FormatInt(m.MessageID, 10), nil, nil)
	h := a.History(t, g.ID)
	for _, x := range h {
		if x.MessageID == m.MessageID {
			t.Fatal("deleted message still listed")
		}
	}
	a.Owner(t, http.MethodDelete, "/api/v1/chats/"+strconv.FormatInt(g.ID, 10)+"/members/"+strconv.FormatInt(alice, 10), nil, nil)
}

func TestEventsStreamDeliversNewMessages(t *testing.T) {
	a := testapp.New(t)
	c := a.Private(t, "BotFather")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, a.Server.URL+"/api/v1/events", nil)
	req.Header.Set("Authorization", "Bearer "+a.Host)
	res, err := a.Server.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("content type %q", ct)
	}
	sc := bufio.NewScanner(res.Body)
	ready := false
	for sc.Scan() {
		line := sc.Text()
		if line == "event: ready" && !ready {
			ready = true
			go a.Say(t, c.ID, "/help")
		}
		if strings.HasPrefix(line, "data:") && strings.Contains(line, "/help") {
			return
		}
	}
	t.Fatalf("no message event (ready=%v): %v", ready, sc.Err())
}
