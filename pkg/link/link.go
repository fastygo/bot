// Package link maps an internal identity onto provider-specific external IDs
// and issues one-time /start tokens. Telegram deep links (t.me) live in
// pkg/telegram.
package link

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/fastygo/bot/pkg/identity"
)

const (
	// StartParamMax is the Telegram start parameter length limit.
	StartParamMax = 64
	tokenVersion  = 1
	macLen        = 10
)

var (
	ErrToken        = errors.New("link: invalid or expired token")
	ErrUsed         = errors.New("link: token already used")
	ErrLimit        = errors.New("link: start payload exceeds 64 characters")
	ErrNotFound     = errors.New("link: not found")
	ErrTokenUsed    = errors.New("link: start token already used")
	ErrTokenExpired = errors.New("link: start token expired")
	ErrEmpty        = errors.New("link: empty id")
)

// Store maps internal user ids to provider-specific external ids and records used tokens.
type Store interface {
	Link(internalID string, provider, externalID string) error
	Unlink(internalID string) error
	Resolve(provider, externalID string) (internalID string, ok bool, err error)
	ByInternal(internalID string) (telegramUserID int64, ok bool, err error)
	ByTelegram(telegramUserID int64) (internalID string, ok bool, err error)
	UseNonce(nonce string, exp, now time.Time) (first bool, err error)
}

// MemoryStore is an in-process identity + nonce store.
type MemoryStore struct {
	mu         sync.Mutex
	byKey      map[string]string            // provider\x00external -> internal
	byIntProv  map[string]map[string]string // internal -> provider -> external
	identities map[identity.UserID]identity.Identity
	bindings   map[identity.UserID][]Binding
	tokens     map[string]startToken
	used       map[string]time.Time
}

// NewMemoryStore returns an in-memory Store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		byKey:      make(map[string]string),
		byIntProv:  make(map[string]map[string]string),
		identities: make(map[identity.UserID]identity.Identity),
		bindings:   make(map[identity.UserID][]Binding),
		tokens:     make(map[string]startToken),
		used:       make(map[string]time.Time),
	}
}

// NewStore is an alias for NewMemoryStore.
func NewStore() *MemoryStore { return NewMemoryStore() }

func bindKey(provider, externalID string) string {
	return identity.CanonicalProvider(provider) + "\x00" + externalID
}

// Link binds (provider, externalID) to internalID.
func (s *MemoryStore) Link(internalID string, provider, externalID string) error {
	if internalID == "" || provider == "" || externalID == "" {
		return ErrEmpty
	}
	provider = identity.CanonicalProvider(provider)
	s.mu.Lock()
	defer s.mu.Unlock()
	uid := identity.UserID(internalID)
	if _, ok := s.identities[uid]; !ok {
		s.identities[uid] = identity.Identity{UserID: uid}
	}
	s.byKey[bindKey(provider, externalID)] = internalID
	if s.byIntProv[internalID] == nil {
		s.byIntProv[internalID] = make(map[string]string)
	}
	s.byIntProv[internalID][provider] = externalID
	list := s.bindings[uid]
	replaced := false
	for i, b := range list {
		if b.Provider == provider {
			list[i] = Binding{Provider: provider, ExternalID: externalID}
			replaced = true
			break
		}
	}
	if !replaced {
		list = append(list, Binding{Provider: provider, ExternalID: externalID})
	}
	s.bindings[uid] = list
	return nil
}

// Unlink removes every binding of internalID.
func (s *MemoryStore) Unlink(internalID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for prov, ext := range s.byIntProv[internalID] {
		delete(s.byKey, bindKey(prov, ext))
	}
	delete(s.byIntProv, internalID)
	uid := identity.UserID(internalID)
	delete(s.bindings, uid)
	return nil
}

// Resolve returns the internal id bound to (provider, externalID).
func (s *MemoryStore) Resolve(provider, externalID string) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.byKey[bindKey(provider, externalID)]
	return id, ok, nil
}

// ByInternal returns the Telegram user id bound to internalID.
func (s *MemoryStore) ByInternal(internalID string) (int64, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ext, ok := s.byIntProv[internalID][identity.ProviderTelegram]
	if !ok {
		return 0, false, nil
	}
	n, err := strconv.ParseInt(ext, 10, 64)
	if err != nil {
		return 0, false, nil
	}
	return n, true, nil
}

// ByTelegram returns the internal id bound to a Telegram user id.
func (s *MemoryStore) ByTelegram(telegramUserID int64) (string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.byKey[bindKey(identity.ProviderTelegram, strconv.FormatInt(telegramUserID, 10))]
	return id, ok, nil
}

// LinkTelegram binds internalID to a numeric Telegram user id.
func (s *MemoryStore) LinkTelegram(internalID string, telegramUserID int64) error {
	return s.Link(internalID, identity.ProviderTelegram, strconv.FormatInt(telegramUserID, 10))
}

// UseNonce records nonce until exp and reports whether it was unused.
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

// NewTokens returns a one-time link token issuer signed with secret.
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
