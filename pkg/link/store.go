// Package link maps an internal identity onto provider-specific external IDs.
//
//	store.Link(internal, "telegram", "111111111")
//	store.Link(internal, "local", "local-session-key")
//
// Telegram Mini Apps use provider "webapp" which canonicalizes to "telegram"
// (same user id space). Migrating a PWA user to real Telegram is: issue a
// /start token bound to the internal UserID, then Link that internal id to
// ("telegram", telegramUserID). Local chat IDs are not rewritten.
package link

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/fastygo/bot/pkg/identity"
)

var (
	ErrNotFound     = errors.New("link: not found")
	ErrTokenUsed    = errors.New("link: start token already used")
	ErrTokenExpired = errors.New("link: start token expired")
	ErrEmpty        = errors.New("link: empty id")
)

// Binding is one provider mapping for an internal user.
type Binding struct {
	Provider   string `json:"provider"`
	ExternalID string `json:"external_id"`
}

type startToken struct {
	Internal identity.UserID
	Exp      time.Time
	Used     bool
}

// Store is an in-memory identity link table. It is safe for concurrent use.
type Store struct {
	mu         sync.RWMutex
	identities map[identity.UserID]identity.Identity
	byKey      map[string]identity.UserID // provider\x00external -> internal
	bindings   map[identity.UserID][]Binding
	tokens     map[string]startToken
}

func NewStore() *Store {
	return &Store{
		identities: make(map[identity.UserID]identity.Identity),
		byKey:      make(map[string]identity.UserID),
		bindings:   make(map[identity.UserID][]Binding),
		tokens:     make(map[string]startToken),
	}
}

func key(provider, externalID string) string {
	return identity.CanonicalProvider(provider) + "\x00" + externalID
}

// PutIdentity records the portable identity (ChatID, names) for internal.
func (s *Store) PutIdentity(ident identity.Identity) error {
	if ident.UserID == "" {
		return ErrEmpty
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.identities[ident.UserID] = ident
	return nil
}

// Identity returns the portable identity for an internal UserID.
func (s *Store) Identity(internal identity.UserID) (identity.Identity, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ident, ok := s.identities[internal]
	return ident, ok
}

// Link binds internal to (provider, externalID). Existing binding for that
// provider key is replaced. The internal identity must already exist
// (PutIdentity) or a zero Identity is stored.
func (s *Store) Link(internal identity.UserID, provider, externalID string) error {
	if internal == "" || externalID == "" || provider == "" {
		return ErrEmpty
	}
	provider = identity.CanonicalProvider(provider)
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.identities[internal]; !ok {
		s.identities[internal] = identity.Identity{UserID: internal}
	}
	s.byKey[key(provider, externalID)] = internal
	list := s.bindings[internal]
	replaced := false
	for i, b := range list {
		if b.Provider == provider && b.ExternalID == externalID {
			list[i] = Binding{Provider: provider, ExternalID: externalID}
			replaced = true
			break
		}
	}
	if !replaced {
		list = append(list, Binding{Provider: provider, ExternalID: externalID})
	}
	s.bindings[internal] = list
	return nil
}

// Resolve looks up the identity by provider external id.
func (s *Store) Resolve(provider, externalID string) (identity.Identity, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	internal, ok := s.byKey[key(provider, externalID)]
	if !ok {
		return identity.Identity{}, false
	}
	ident, ok := s.identities[internal]
	return ident, ok
}

// Bindings returns a copy of provider mappings for internal.
func (s *Store) Bindings(internal identity.UserID) []Binding {
	s.mu.RLock()
	defer s.mu.RUnlock()
	src := s.bindings[internal]
	out := make([]Binding, len(src))
	copy(out, src)
	return out
}

// IssueStartToken creates a one-time /start payload bound to internal.
// Telegram DeepLink uses this payload; OnStart consumes it with ConsumeStartToken.
func (s *Store) IssueStartToken(internal identity.UserID, ttl time.Duration) (string, error) {
	if internal == "" {
		return "", ErrEmpty
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("link: token entropy: %w", err)
	}
	token := hex.EncodeToString(b[:])
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tokens[token] = startToken{Internal: internal, Exp: time.Now().Add(ttl)}
	return token, nil
}

// ConsumeStartToken returns the internal UserID bound to token and marks it used.
func (s *Store) ConsumeStartToken(token string) (identity.UserID, error) {
	if token == "" {
		return "", ErrEmpty
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.tokens[token]
	if !ok {
		return "", ErrNotFound
	}
	if st.Used {
		return "", ErrTokenUsed
	}
	if !st.Exp.IsZero() && time.Now().After(st.Exp) {
		return "", ErrTokenExpired
	}
	st.Used = true
	s.tokens[token] = st
	return st.Internal, nil
}

// MigrateTelegram consumes a /start token and links the Telegram user id
// (and private chat id, which equals the user id) to the same internal user.
func (s *Store) MigrateTelegram(startToken, telegramUserID string) (identity.Identity, error) {
	internal, err := s.ConsumeStartToken(startToken)
	if err != nil {
		return identity.Identity{}, err
	}
	if err := s.Link(internal, identity.ProviderTelegram, telegramUserID); err != nil {
		return identity.Identity{}, err
	}
	ident, ok := s.Identity(internal)
	if !ok {
		ident = identity.Identity{UserID: internal}
	}
	return ident, nil
}
