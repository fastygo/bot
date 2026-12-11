package delivery

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/link"
)

type flushRecorder struct{ *httptest.ResponseRecorder }

func (flushRecorder) Flush() {}

func waitConnected(t *testing.T, hub *SSEHub, user string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if hub.Available(context.Background(), user) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("sse not connected")
}

type fakeSender struct {
	last []botapi.OutgoingMessage
	err  error
}

func (f *fakeSender) Send(_ context.Context, msgs []botapi.OutgoingMessage) error {
	f.last = msgs
	return f.err
}

func TestDegradeDropsMedia(t *testing.T) {
	msg := Message{Text: "", Photo: &botapi.OutgoingPhoto{Caption: "cap", FileID: "x"}, Markup: &botapi.ReplyMarkup{}}
	got := Degrade(msg, CapText)
	if got.Photo != nil || got.Markup != nil || got.Text != "cap" {
		t.Fatalf("%+v", got)
	}
}

func TestRouterFallbackSSEThenTelegram(t *testing.T) {
	hub := NewSSEHub()
	ident := link.NewMemoryStore()
	_ = ident.Link("u1", 11)
	tg := &TelegramChannel{SendTo: &fakeSender{}, Identity: ident}
	r := NewRouter(hub, tg)
	r.Presence = StaticPresence{SSE: map[string]bool{}}
	if err := r.Deliver(context.Background(), "u1", Message{Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	if tg.SendTo.(*fakeSender).last[0].Text != "hi" {
		t.Fatalf("expected telegram fallback, got %+v", tg.SendTo.(*fakeSender).last)
	}

	// Connect SSE and prefer it.
	rr := flushRecorder{httptest.NewRecorder()}
	req := httptest.NewRequest(http.MethodGet, "/?user=u1", nil)
	ctx, cancel := context.WithCancel(req.Context())
	req = req.WithContext(ctx)
	done := make(chan struct{})
	go func() {
		hub.ServeHTTP(rr, req)
		close(done)
	}()
	waitConnected(t, hub, "u1")
	r.Presence = StaticPresence{SSE: map[string]bool{"u1": true}}
	tg.SendTo.(*fakeSender).last = nil
	if err := r.Deliver(context.Background(), "u1", Message{Text: "sse-hi"}); err != nil {
		t.Fatal(err)
	}
	cancel()
	<-done
	if tg.SendTo.(*fakeSender).last != nil {
		t.Fatal("telegram should not be used when SSE is connected")
	}
}

func TestSSEResumeLastEventID(t *testing.T) {
	hub := NewSSEHub()
	if err := hub.Send(context.Background(), "u", Message{Text: "one"}); err != nil {
		t.Fatal(err)
	}
	if err := hub.Send(context.Background(), "u", Message{Text: "two"}); err != nil {
		t.Fatal(err)
	}
	rr := flushRecorder{httptest.NewRecorder()}
	req := httptest.NewRequest(http.MethodGet, "/?user=u", nil)
	req.Header.Set("Last-Event-ID", "1")
	ctx, cancel := context.WithCancel(req.Context())
	req = req.WithContext(ctx)
	done := make(chan struct{})
	go func() {
		hub.ServeHTTP(rr, req)
		close(done)
	}()
	waitConnected(t, hub, "u")
	cancel()
	<-done
	body := rr.Body.String()
	if !strings.Contains(body, "two") || strings.Contains(body, `"Text":"one"`) {
		t.Fatalf("resume body %q", body)
	}
	if !strings.Contains(body, "id: 2") {
		t.Fatalf("missing id: %q", body)
	}
}

func TestWebPushEncryptRoundTripAndHTTP(t *testing.T) {
	curve := elliptic.P256()
	recv, err := ecdsa.GenerateKey(curve, rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	p256dh := elliptic.Marshal(curve, recv.PublicKey.X, recv.PublicKey.Y)
	sub := PushSubscription{Endpoint: "http://unused"}
	sub.Keys.P256dh = base64.RawURLEncoding.EncodeToString(p256dh)
	sub.Keys.Auth = base64.RawURLEncoding.EncodeToString(auth)
	cipher, err := encryptPush(sub, []byte("hello"))
	if err != nil {
		t.Fatal(err)
	}
	plain, err := decryptPushForTest(recv, auth, cipher)
	if err != nil {
		t.Fatal(err)
	}
	if string(plain) != "hello" {
		t.Fatalf("plain %q", plain)
	}

	vapid, err := GenerateVAPIDKeys("mailto:ops@example.com")
	if err != nil {
		t.Fatal(err)
	}
	var gotAuth, encoding string
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		encoding = r.Header.Get("Content-Encoding")
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	sub.Endpoint = srv.URL
	store := NewMemoryPushStore()
	store.Set("u", sub)
	ch := &WebPushChannel{Store: store, VAPID: vapid, Client: srv.Client()}
	if !ch.Available(context.Background(), "u") {
		t.Fatal("available")
	}
	if err := ch.Send(context.Background(), "u", Message{Title: "t", Text: "b"}); err != nil {
		t.Fatal(err)
	}
	if encoding != "aes128gcm" || !strings.HasPrefix(gotAuth, "vapid t=") {
		t.Fatalf("enc=%s auth=%s", encoding, gotAuth)
	}
	if len(body) < 40 {
		t.Fatalf("body %d", len(body))
	}
	var payload map[string]string
	_ = json.Unmarshal([]byte(`{"title":"t","body":"b"}`), &payload)
}

func TestTelegramChannelUsesIdentity(t *testing.T) {
	ident := link.NewMemoryStore()
	_ = ident.Link("alice", 77)
	s := &fakeSender{}
	ch := &TelegramChannel{SendTo: s, Identity: ident, Active: func(id int64) bool { return id == 77 }}
	if !ch.Available(context.Background(), "alice") {
		t.Fatal("available")
	}
	if err := ch.Send(context.Background(), "alice", Message{Text: "yo"}); err != nil {
		t.Fatal(err)
	}
	if s.last[0].ChatID != 77 || s.last[0].Text != "yo" {
		t.Fatalf("%+v", s.last)
	}
}
