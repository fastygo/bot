package delivery

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/identity"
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
	last []botapi.Method
	err  error
}

func (f *fakeSender) Send(_ context.Context, methods []botapi.Method) error {
	f.last = methods
	return f.err
}

type stubTelegram struct {
	send   *fakeSender
	ident  link.Store
	active func(int64) bool
}

func (s *stubTelegram) Name() Name { return Telegram }
func (s *stubTelegram) Capabilities() Capability {
	return CapText | CapMarkup | CapMedia | CapHTML
}
func (s *stubTelegram) Available(_ context.Context, userID string) bool {
	id, ok, err := s.ident.ByInternal(userID)
	if err != nil || !ok {
		return false
	}
	if s.active != nil && !s.active(id) {
		return false
	}
	return s.send != nil
}
func (s *stubTelegram) Send(ctx context.Context, userID string, msg Message) error {
	id, ok, err := s.ident.ByInternal(userID)
	if err != nil || !ok {
		return err
	}
	return s.send.Send(ctx, ToMethods(msg, id))
}

func TestDegradeDropsMedia(t *testing.T) {
	msg := Message{Text: "", Photo: &botapi.OutgoingPhoto{Caption: "cap", FileID: "x"}, Markup: &botapi.InlineKeyboardMarkup{}}
	got := Degrade(msg, CapText)
	if got.Photo != nil || got.Markup != nil || got.Text != "cap" {
		t.Fatalf("%+v", got)
	}
}

func testSSEAuth(t *testing.T, user identity.UserID) (*identity.Authenticator, string) {
	t.Helper()
	a, err := identity.NewAuthenticator([]byte("sse-test-secret"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	tok, _, err := a.Issue(identity.Identity{UserID: user, ChatID: identity.MinLocalID})
	if err != nil {
		t.Fatal(err)
	}
	return a, tok
}

func authedSSERequest(path, token string) *http.Request {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.AddCookie(&http.Cookie{Name: identity.CookieName, Value: token})
	return req
}

func TestRouterFallbackSSEThenTelegram(t *testing.T) {
	auth, tok := testSSEAuth(t, "u1")
	hub := NewSSEHub().WithAuth(auth)
	ident := link.NewMemoryStore()
	_ = ident.LinkTelegram("u1", 11)
	sender := &fakeSender{}
	tg := &stubTelegram{send: sender, ident: ident}
	r := NewRouter(hub, tg)
	r.Presence = StaticPresence{SSE: map[string]bool{}}
	if err := r.Deliver(context.Background(), "u1", Message{Text: "hi"}); err != nil {
		t.Fatal(err)
	}
	sm, ok := sender.last[0].(*botapi.SendMessage)
	if !ok || sm.Text != "hi" {
		t.Fatalf("expected telegram fallback, got %+v", sender.last)
	}

	// Connect SSE and prefer it.
	rr := flushRecorder{httptest.NewRecorder()}
	req := authedSSERequest("/", tok)
	ctx, cancel := context.WithCancel(req.Context())
	req = req.WithContext(ctx)
	done := make(chan struct{})
	go func() {
		hub.ServeHTTP(rr, req)
		close(done)
	}()
	waitConnected(t, hub, "u1")
	r.Presence = StaticPresence{SSE: map[string]bool{"u1": true}}
	sender.last = nil
	if err := r.Deliver(context.Background(), "u1", Message{Text: "sse-hi"}); err != nil {
		t.Fatal(err)
	}
	cancel()
	<-done
	if sender.last != nil {
		t.Fatal("telegram should not be used when SSE is connected")
	}
}

func TestSSEResumeLastEventID(t *testing.T) {
	auth, tok := testSSEAuth(t, "u")
	hub := NewSSEHub().WithAuth(auth)
	if err := hub.Send(context.Background(), "u", Message{Text: "one"}); err != nil {
		t.Fatal(err)
	}
	if err := hub.Send(context.Background(), "u", Message{Text: "two"}); err != nil {
		t.Fatal(err)
	}
	rr := flushRecorder{httptest.NewRecorder()}
	req := authedSSERequest("/", tok)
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
	if !strings.Contains(body, `"text":"two"`) || strings.Contains(body, `"text":"one"`) {
		t.Fatalf("resume body %q", body)
	}
	if !strings.Contains(body, "id: 2") {
		t.Fatalf("missing id: %q", body)
	}
}

func TestWebPushEncryptRoundTripAndHTTP(t *testing.T) {
	recv, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	p256dh := recv.PublicKey().Bytes()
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

func TestSSERejectsQueryUser(t *testing.T) {
	hub := NewSSEHub().WithAuth(mustAuth(t))
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/?user=attacker", nil)
	hub.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("status %d", rr.Code)
	}
}

func mustAuth(t *testing.T) *identity.Authenticator {
	t.Helper()
	a, err := identity.NewAuthenticator([]byte("sse-test-secret"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// decryptPushForTest reverses encryptPush with the receiver private key.
func decryptPushForTest(local *ecdh.PrivateKey, authSecret, body []byte) ([]byte, error) {
	if len(body) < 16+4+1+65 {
		return nil, errors.New("short")
	}
	salt := body[:16]
	idlen := int(body[20])
	serverPub := body[21 : 21+idlen]
	ciphertext := body[21+idlen:]
	server, err := ecdh.P256().NewPublicKey(serverPub)
	if err != nil {
		return nil, err
	}
	shared, err := local.ECDH(server)
	if err != nil {
		return nil, err
	}
	localPub := local.PublicKey().Bytes()
	ikm, err := hkdf.Key(sha256.New, shared, authSecret, infoWebPush(localPub, serverPub), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return nil, err
	}
	if len(plain) == 0 || plain[len(plain)-1] != 0x02 {
		return nil, errors.New("padding")
	}
	return plain[:len(plain)-1], nil
}
