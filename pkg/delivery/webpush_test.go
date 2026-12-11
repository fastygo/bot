//go:build webpush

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
)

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
