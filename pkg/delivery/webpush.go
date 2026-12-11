//go:build webpush

// Web Push is frozen: it is compiled only with -tags webpush, is not wired
// into the examples, and has not been tested against live push services.

package delivery

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// PushSubscription is a browser Push API subscription (keys are base64url).
type PushSubscription struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// PushStore is a pluggable Web Push subscription map.
type PushStore interface {
	Get(userID string) (PushSubscription, bool)
	Set(userID string, sub PushSubscription)
	Delete(userID string)
}

// MemoryPushStore is an in-process subscription map.
type MemoryPushStore struct {
	mu   sync.Mutex
	byID map[string]PushSubscription
}

// NewMemoryPushStore returns an in-memory PushStore.
func NewMemoryPushStore() *MemoryPushStore {
	return &MemoryPushStore{byID: make(map[string]PushSubscription)}
}

// Get returns the subscription stored for userID.
func (s *MemoryPushStore) Get(userID string) (PushSubscription, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.byID[userID]
	return v, ok
}

// Set stores the subscription for userID.
func (s *MemoryPushStore) Set(userID string, sub PushSubscription) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byID[userID] = sub
}

// Delete removes the subscription for userID.
func (s *MemoryPushStore) Delete(userID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byID, userID)
}

// VAPIDKeys holds the application server identification key (never log the private key).
type VAPIDKeys struct {
	Private *ecdsa.PrivateKey
	Subject string // mailto: or https: URL
}

// GenerateVAPIDKeys creates a P-256 key pair.
func GenerateVAPIDKeys(subject string) (*VAPIDKeys, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	return &VAPIDKeys{Private: priv, Subject: subject}, nil
}

// PublicUncompressed returns the uncompressed P-256 public key (applicationServerKey).
func (k *VAPIDKeys) PublicUncompressed() []byte {
	pub, err := k.Private.PublicKey.ECDH()
	if err != nil {
		return nil
	}
	return pub.Bytes()
}

// WebPushChannel sends RFC 8291 notifications authenticated with VAPID (RFC 8292).
type WebPushChannel struct {
	Store  PushStore
	VAPID  *VAPIDKeys
	Client *http.Client
	TTL    int
	now    func() time.Time
	httpDo func(*http.Request) (*http.Response, error)
}

// Name implements Channel.
func (c *WebPushChannel) Name() Name { return WebPush }

// Capabilities implements Channel (text only).
func (c *WebPushChannel) Capabilities() Capability { return CapText }

// Available reports whether userID has a push subscription.
func (c *WebPushChannel) Available(_ context.Context, userID string) bool {
	if c.Store == nil || c.VAPID == nil {
		return false
	}
	_, ok := c.Store.Get(userID)
	return ok
}

// Send encrypts msg (RFC 8291) and posts it to the push service with a VAPID JWT.
func (c *WebPushChannel) Send(ctx context.Context, userID string, msg Message) error {
	sub, ok := c.Store.Get(userID)
	if !ok {
		return errors.New("delivery: no web push subscription")
	}
	body := msg.Text
	if body == "" {
		body = msg.Title
	}
	payload, _ := json.Marshal(map[string]string{"title": msg.Title, "body": body})
	return c.Push(ctx, sub, payload)
}

func (c *WebPushChannel) client() *http.Client {
	if c.Client != nil {
		return c.Client
	}
	return http.DefaultClient
}

func (c *WebPushChannel) nowTime() time.Time {
	if c.now != nil {
		return c.now()
	}
	return time.Now()
}

// Push encrypts payload and POSTs it to the subscription endpoint.
func (c *WebPushChannel) Push(ctx context.Context, sub PushSubscription, payload []byte) error {
	if c.VAPID == nil || c.VAPID.Private == nil {
		return errors.New("delivery: vapid keys required")
	}
	ciphertext, err := encryptPush(sub, payload)
	if err != nil {
		return err
	}
	aud, err := audience(sub.Endpoint)
	if err != nil {
		return err
	}
	jwt, err := vapidJWT(c.VAPID, aud, c.nowTime())
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(ciphertext))
	if err != nil {
		return err
	}
	ttl := c.TTL
	if ttl == 0 {
		ttl = 60
	}
	pub := base64.RawURLEncoding.EncodeToString(c.VAPID.PublicUncompressed())
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", fmt.Sprintf("%d", ttl))
	req.Header.Set("Authorization", "vapid t="+jwt+", k="+pub)
	req.Header.Set("Urgency", "normal")

	do := c.httpDo
	if do == nil {
		do = c.client().Do
	}
	resp, err := do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		return fmt.Errorf("delivery: web push status %d", resp.StatusCode)
	}
	return nil
}

func audience(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	return u.Scheme + "://" + u.Host, nil
}

func vapidJWT(keys *VAPIDKeys, aud string, now time.Time) (string, error) {
	header, _ := json.Marshal(map[string]string{"typ": "JWT", "alg": "ES256"})
	claims, _ := json.Marshal(map[string]any{
		"aud": aud,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": keys.Subject,
	})
	enc := base64.RawURLEncoding.EncodeToString
	unsigned := enc(header) + "." + enc(claims)
	sum := sha256.Sum256([]byte(unsigned))
	r, s, err := ecdsa.Sign(rand.Reader, keys.Private, sum[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return unsigned + "." + enc(sig), nil
}

func encryptPush(sub PushSubscription, plaintext []byte) ([]byte, error) {
	userPublic, err := decodeKey(sub.Keys.P256dh)
	if err != nil {
		return nil, err
	}
	authSecret, err := decodeKey(sub.Keys.Auth)
	if err != nil {
		return nil, err
	}
	if len(userPublic) != 65 || userPublic[0] != 0x04 {
		return nil, errors.New("delivery: p256dh must be uncompressed P-256")
	}
	curve := ecdh.P256()
	user, err := curve.NewPublicKey(userPublic)
	if err != nil {
		return nil, errors.New("delivery: invalid p256dh")
	}
	local, err := curve.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	localPub := local.PublicKey().Bytes()
	shared, err := local.ECDH(user)
	if err != nil {
		return nil, err
	}

	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}

	ikm, err := hkdf.Key(sha256.New, shared, authSecret, infoWebPush(userPublic, localPub), 32)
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
	record := append(append([]byte{}, plaintext...), 0x02)
	ciphertext := gcm.Seal(nil, nonce, record, nil)

	rs := uint32(4096)
	out := make([]byte, 0, 16+4+1+len(localPub)+len(ciphertext))
	out = append(out, salt...)
	var rsBuf [4]byte
	binary.BigEndian.PutUint32(rsBuf[:], rs)
	out = append(out, rsBuf[:]...)
	out = append(out, byte(len(localPub)))
	out = append(out, localPub...)
	out = append(out, ciphertext...)
	return out, nil
}

func infoWebPush(clientPub, serverPub []byte) string {
	var b strings.Builder
	b.WriteString("WebPush: info\x00")
	b.Write(clientPub)
	b.Write(serverPub)
	return b.String()
}

func decodeKey(s string) ([]byte, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, errors.New("delivery: empty key")
	}
	if strings.HasSuffix(s, "=") {
		return base64.URLEncoding.DecodeString(s)
	}
	return base64.RawURLEncoding.DecodeString(s)
}
