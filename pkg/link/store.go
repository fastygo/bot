package link

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/fastygo/bot/pkg/identity"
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

// PutIdentity records the portable identity (ChatID, names) for internal.
func (s *MemoryStore) PutIdentity(ident identity.Identity) error {
	if ident.UserID == "" {
		return ErrEmpty
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.identities[ident.UserID] = ident
	return nil
}

// Identity returns the portable identity for an internal UserID.
func (s *MemoryStore) Identity(internal identity.UserID) (identity.Identity, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ident, ok := s.identities[internal]
	return ident, ok
}

// Bindings returns a copy of provider mappings for internal.
func (s *MemoryStore) Bindings(internal identity.UserID) []Binding {
	s.mu.Lock()
	defer s.mu.Unlock()
	src := s.bindings[internal]
	out := make([]Binding, len(src))
	copy(out, src)
	return out
}

// IssueStartToken creates a one-time /start payload bound to internal.
func (s *MemoryStore) IssueStartToken(internal identity.UserID, ttl time.Duration) (string, error) {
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
func (s *MemoryStore) ConsumeStartToken(token string) (identity.UserID, error) {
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
// to the same internal user. Local chat IDs are not rewritten.
func (s *MemoryStore) MigrateTelegram(startToken, telegramUserID string) (identity.Identity, error) {
	internal, err := s.ConsumeStartToken(startToken)
	if err != nil {
		return identity.Identity{}, err
	}
	if err := s.Link(string(internal), identity.ProviderTelegram, telegramUserID); err != nil {
		return identity.Identity{}, err
	}
	ident, ok := s.Identity(internal)
	if !ok {
		ident = identity.Identity{UserID: internal}
	}
	return ident, nil
}
