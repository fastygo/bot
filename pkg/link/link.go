// Package link maps internal user ids to Telegram user ids and issues
// one-time deep-link tokens (t.me/<bot>?start=<token>).
package link

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// StartParamMax is the Telegram start parameter length limit.
	StartParamMax = 64
	tokenVersion  = 1
	macLen        = 10
)

var (
	ErrToken = errors.New("link: invalid or expired token")
	ErrUsed  = errors.New("link: token already used")
	ErrLimit = errors.New("link: start payload exceeds 64 characters")
)

// Store maps internal user ids to Telegram user ids and records used tokens.
type Store interface {
	Link(internalID string, telegramUserID int64) error
	Unlink(internalID string) error
	ByInternal(internalID string) (telegramUserID int64, ok bool, err error)
	ByTelegram(telegramUserID int64) (internalID string, ok bool, err error)
	UseNonce(nonce string, exp, now time.Time) (first bool, err error)
}

// MemoryStore is an in-process identity + nonce store.
type MemoryStore struct {
	mu    sync.Mutex
	byInt map[string]int64
	byTg  map[int64]string
	used  map[string]time.Time
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		byInt: make(map[string]int64),
		byTg:  make(map[int64]string),
		used:  make(map[string]time.Time),
	}
}

func (s *MemoryStore) Link(internalID string, telegramUserID int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if prev, ok := s.byInt[internalID]; ok {
		delete(s.byTg, prev)
	}
	if prev, ok := s.byTg[telegramUserID]; ok {
		delete(s.byInt, prev)
	}
	s.byInt[internalID] = telegramUserID
	s.byTg[telegramUserID] = internalID
	return nil
}

func (s *MemoryStore) Unlink(internalID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if tg, ok := s.byInt[internalID]; ok {
		delete(s.byTg, tg)
		delete(s.byInt, internalID)
	}
	return nil
}

func (s *MemoryStore) ByInternal(internalID string) (int64, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.byInt[internalID]
	return id, ok, nil
}

func (s *MemoryStore) ByTelegram(telegramUserID int64) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.byTg[telegramUserID]
	return id, ok, nil
}

func (s *MemoryStore) UseNonce(nonce string, exp, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for n, e := range s.used {
		if !e.After(now) {
			delete(s.used, n)
		}
	}
	if _, ok := s.used[nonce]; ok {
		return false, nil
	}
	s.used[nonce] = exp
	return true, nil
}

// Tokens issues HMAC-signed, one-time start payloads.
type Tokens struct {
	secret []byte
	store  Store
	ttl    time.Duration
}

func NewTokens(secret []byte, store Store, ttl time.Duration) *Tokens {
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	return &Tokens{secret: append([]byte(nil), secret...), store: store, ttl: ttl}
}

// Issue returns a base64url token bound to internalID that fits in 64 chars.
func (t *Tokens) Issue(internalID string, now time.Time) (string, error) {
	id := []byte(internalID)
	if len(id) > 32 {
		return "", ErrLimit
	}
	nonce := make([]byte, 8)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	exp := now.Add(t.ttl).Unix()
	buf := make([]byte, 0, 1+1+len(id)+8+4+macLen)
	buf = append(buf, tokenVersion, byte(len(id)))
	buf = append(buf, id...)
	buf = append(buf, nonce...)
	var expb [4]byte
	binary.BigEndian.PutUint32(expb[:], uint32(exp))
	buf = append(buf, expb[:]...)
	mac := hmac.New(sha256.New, t.secret)
	_, _ = mac.Write(buf)
	buf = append(buf, mac.Sum(nil)[:macLen]...)
	token := base64.RawURLEncoding.EncodeToString(buf)
	if len(token) > StartParamMax {
		return "", ErrLimit
	}
	return token, nil
}

// Consume validates token, marks the nonce used, and returns the internal id.
func (t *Tokens) Consume(token string, now time.Time) (string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(raw) < 1+1+8+4+macLen {
		return "", ErrToken
	}
	if raw[0] != tokenVersion {
		return "", ErrToken
	}
	idLen := int(raw[1])
	min := 2 + idLen + 8 + 4 + macLen
	if len(raw) != min {
		return "", ErrToken
	}
	body, gotMAC := raw[:len(raw)-macLen], raw[len(raw)-macLen:]
	mac := hmac.New(sha256.New, t.secret)
	_, _ = mac.Write(body)
	if !hmac.Equal(gotMAC, mac.Sum(nil)[:macLen]) {
		return "", ErrToken
	}
	id := string(body[2 : 2+idLen])
	nonce := body[2+idLen : 2+idLen+8]
	exp := time.Unix(int64(binary.BigEndian.Uint32(body[2+idLen+8:2+idLen+12])), 0)
	if !now.Before(exp) {
		return "", ErrToken
	}
	if t.store != nil {
		first, err := t.store.UseNonce(base64.RawURLEncoding.EncodeToString(nonce), exp, now)
		if err != nil {
			return "", err
		}
		if !first {
			return "", ErrUsed
		}
	}
	return id, nil
}

// DeepLink builds https://t.me/<bot>?start=<token>. bot is a username without @.
func DeepLink(botUsername, token string) string {
	botUsername = strings.TrimPrefix(botUsername, "@")
	return fmt.Sprintf("https://t.me/%s?start=%s", botUsername, token)
}

// StartPayload extracts the /start argument. Telegram delivers "/start TOKEN"
// or "/start@bot TOKEN".
func StartPayload(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", false
	}
	fields := strings.Fields(text)
	cmd := fields[0]
	if i := strings.IndexByte(cmd, '@'); i >= 0 {
		cmd = cmd[:i]
	}
	if cmd != "/start" {
		return "", false
	}
	if len(fields) < 2 {
		return "", true
	}
	return fields[1], true
}

func validStartCharset(s string) bool {
	for _, r := range s {
		if r > utf8.RuneSelf {
			return false
		}
		ok := (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-'
		if !ok {
			return false
		}
	}
	return true
}
