package link

import (
	"github.com/fastygo/bot/pkg/identity"
)

// Binding is one provider mapping for an internal user.
type Binding struct {
	Provider   string `json:"provider"`
	ExternalID string `json:"external_id"`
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
