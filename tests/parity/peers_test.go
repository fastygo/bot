package parity

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/fastygo/bot/pkg/identity"
	"github.com/fastygo/bot/pkg/local"
	"github.com/fastygo/bot/tests/testapp"
)

// Peer is one Bot API server under test plus the person on the other side of the chat. The parity suite talks to
// URL with Token through github.com/go-telegram/bot, exactly as a bot written for api.telegram.org would; the person
// hooks make the server produce updates (a real-Telegram recording could implement the same interface).
type Peer interface {
	Name() string
	URL() string
	Token() string
	// Person is the chat id, as the bot sees it, of a person who has written to the bot.
	Person() int64
	// Stranger is the id of a person who never wrote to the bot (sendMessage answers 403).
	Stranger() int64
	// Say posts text from the person to the bot (a message update) and returns the message id the bot sees.
	Say(t *testing.T, text string) int64
	// Edit edits the person's message (an edited_message update).
	Edit(t *testing.T, messageID int64, text string)
	// Press presses an inline button under a bot message (a callback_query update). wait returns the answer the
	// person saw; observable is false when the transport has no client that shows answers.
	Press(t *testing.T, messageID int64, data string) (wait func() (text string, observable bool))
	// Inline types an inline query to the bot (an inline_query update). wait reports whether results came back.
	Inline(t *testing.T, query string) (wait func() (answered, observable bool))
	// Member changes the bot's membership in a chat (a my_chat_member update) and returns that chat's id and the new
	// status.
	Member(t *testing.T) (chatID int64, status string)
}

const parityUsername = "parity_bot"

// ---- internal/messenger: the production server (bots.app), through the real HTTP handler -----------------------

type messengerPeer struct {
	a      *testapp.App
	tok    string
	chat   testapp.ChatView
	person int64
}

func newMessengerPeer(t *testing.T) Peer {
	t.Helper()
	a := testapp.New(t)
	p := &messengerPeer{a: a, tok: a.NewBot(t, "Parity", parityUsername)}
	p.chat = a.Private(t, parityUsername)
	var me struct {
		ID int64 `json:"id"`
	}
	a.Owner(t, http.MethodGet, "/api/v1/me", nil, &me)
	if me.ID <= 0 {
		t.Fatalf("messenger: /api/v1/me id %d", me.ID)
	}
	p.person = me.ID
	return p
}

func (p *messengerPeer) Name() string    { return "messenger" }
func (p *messengerPeer) URL() string     { return p.a.Server.URL }
func (p *messengerPeer) Token() string   { return p.tok }
func (p *messengerPeer) Person() int64   { return p.person }
func (p *messengerPeer) Stranger() int64 { return 999999 }

func (p *messengerPeer) Say(t *testing.T, text string) int64 {
	t.Helper()
	return p.a.Say(t, p.chat.ID, text).MessageID
}

func (p *messengerPeer) Edit(t *testing.T, messageID int64, text string) {
	t.Helper()
	p.a.Owner(t, http.MethodPatch, "/api/v1/chats/"+itoa(p.chat.ID)+"/messages/"+itoa(messageID), map[string]any{"text": text}, nil)
}

func (p *messengerPeer) Press(t *testing.T, messageID int64, data string) func() (string, bool) {
	t.Helper()
	done := make(chan string, 1)
	go func() {
		_, raw := p.a.Do(t, http.MethodPost, "/api/v1/chats/"+itoa(p.chat.ID)+"/messages/"+itoa(messageID)+"/callback", p.a.Host, map[string]string{"data": data})
		var ans struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(raw, &ans)
		done <- ans.Text
	}()
	return func() (string, bool) { return <-done, true }
}

func (p *messengerPeer) Inline(t *testing.T, query string) func() (bool, bool) {
	t.Helper()
	done := make(chan bool, 1)
	go func() {
		_, raw := p.a.Do(t, http.MethodPost, "/api/v1/inline", p.a.Host, map[string]any{"chat_id": p.chat.ID, "bot": parityUsername, "query": query})
		var r struct {
			Answered bool `json:"answered"`
		}
		_ = json.Unmarshal(raw, &r)
		done <- r.Answered
	}()
	return func() (bool, bool) { return <-done, true }
}

func (p *messengerPeer) Member(t *testing.T) (int64, string) {
	t.Helper()
	var g testapp.ChatView
	p.a.Owner(t, http.MethodPost, "/api/v1/chats/group", map[string]any{"title": "Parity", "members": []string{parityUsername}}, &g)
	return g.ID, "member"
}

// ---- pkg/local: the in-process hub ------------------------------------------------------------------------------

type localPeer struct {
	hub   *local.Hub
	srv   *httptest.Server
	tok   string
	ident identity.Identity
}

func newLocalPeer(t *testing.T) Peer {
	t.Helper()
	const tok = "4242:AA-parity-local-secret"
	hub := local.NewHub(local.WithBot(local.BotInfo{Token: tok, Username: parityUsername, FirstName: "Parity"}))
	ident, err := hub.RegisterUser("Ada", "", "ada")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(hub.BotAPI())
	t.Cleanup(srv.Close)
	return &localPeer{hub: hub, srv: srv, tok: tok, ident: ident}
}

func (p *localPeer) Name() string    { return "local" }
func (p *localPeer) URL() string     { return p.srv.URL }
func (p *localPeer) Token() string   { return p.tok }
func (p *localPeer) Person() int64   { return p.ident.ChatID }
func (p *localPeer) Stranger() int64 { return p.ident.ChatID + 1000 }

func (p *localPeer) Say(t *testing.T, text string) int64 {
	t.Helper()
	u, err := p.hub.UserMessage(p.tok, p.ident, text)
	if err != nil {
		t.Fatal(err)
	}
	return u.Message.MessageID
}

func (p *localPeer) Edit(t *testing.T, messageID int64, text string) {
	t.Helper()
	if _, err := p.hub.UserEdit(p.tok, p.ident, messageID, text); err != nil {
		t.Fatal(err)
	}
}

func (p *localPeer) Press(t *testing.T, messageID int64, data string) func() (string, bool) {
	t.Helper()
	if _, err := p.hub.UserCallback(p.tok, p.ident, messageID, data); err != nil {
		t.Fatal(err)
	}
	return func() (string, bool) { return "", false }
}

func (p *localPeer) Inline(t *testing.T, query string) func() (bool, bool) {
	t.Helper()
	if _, err := p.hub.UserInlineQuery(p.tok, p.ident, query); err != nil {
		t.Fatal(err)
	}
	return func() (bool, bool) { return false, false }
}

func (p *localPeer) Member(t *testing.T) (int64, string) {
	t.Helper()
	if _, err := p.hub.UserChatMember(p.tok, p.ident, "member"); err != nil {
		t.Fatal(err)
	}
	return p.ident.ChatID, "member"
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// servers are the transports every parity test runs against.
var servers = []struct {
	name string
	new  func(*testing.T) Peer
}{
	{"local", newLocalPeer},
	{"messenger", newMessengerPeer},
}
