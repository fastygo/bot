// Package identity defines the portable user key used by every transport.
//
// Numeric ChatID / User.ID values allocated by the local hub occupy
// [MinLocalID, MaxLocalID). See the constants below.
package identity

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
)

// Provider names.
const (
	ProviderLocal    = "local"
	ProviderTelegram = "telegram"
	ProviderWebApp   = "webapp" // Telegram Mini App; same id space as telegram
)

// CanonicalProvider maps webapp onto telegram because Mini App initData
// identifies the same Telegram user.
func CanonicalProvider(provider string) string {
	if provider == ProviderWebApp {
		return ProviderTelegram
	}
	return provider
}

// Local numeric IDs (botapi.User.ID and private Chat.ID) are allocated from:
//
//	[MinLocalID, MaxLocalID) = [1<<52, 1<<53)
//
//	MinLocalID = 4_503_599_627_370_496
//	MaxLocalID = 9_007_199_254_740_992  (exclusive)
//
// Why this range:
//   - Telegram user IDs have historically been < 2^52 (the JavaScript safe-
//     integer split Telegram documented for identifiers). Real Telegram
//     group/supergroup/channel IDs are negative (often -100…).
//   - Every integer in this range is exactly representable in IEEE-754
//     doubles, so PWA clients may keep chat_id as a JSON number.
//   - 2^52 values is enough for a local hub. Collision with a future
//     Telegram-assigned user id in this range is vanishingly unlikely;
//     link.Store binds by (provider, externalID) regardless, so a migrate
//     to real Telegram never reuses a local ChatID as a Telegram id.
const (
	MinLocalID int64 = 1 << 52
	MaxLocalID int64 = 1 << 53
)

// IsLocalID reports whether id was allocated from the local range.
func IsLocalID(id int64) bool {
	return id >= MinLocalID && id < MaxLocalID
}

// UserID is an opaque internal identifier, stable across transports.
type UserID string

// NewUserID returns a 128-bit hex internal id.
func NewUserID() UserID {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic("identity: entropy: " + err.Error())
	}
	return UserID(hex.EncodeToString(b[:]))
}

// Identity is the portable user: opaque UserID plus the numeric ChatID
// used as botapi.User.ID / Chat.ID on the local transport.
type Identity struct {
	UserID    UserID
	ChatID    int64
	FirstName string
	LastName  string
	Username  string
}

// Allocator hands out local numeric IDs from [MinLocalID, MaxLocalID).
type Allocator struct {
	mu   sync.Mutex
	next int64
}

// NewAllocator starts at MinLocalID, or at start if start is inside the range.
func NewAllocator(start int64) *Allocator {
	if start < MinLocalID || start >= MaxLocalID {
		start = MinLocalID
	}
	return &Allocator{next: start}
}

// Next returns the next local numeric id.
func (a *Allocator) Next() (int64, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.next < MinLocalID {
		a.next = MinLocalID
	}
	if a.next >= MaxLocalID {
		return 0, fmt.Errorf("identity: local id space exhausted")
	}
	id := a.next
	a.next++
	return id, nil
}

// Peek returns the next id without consuming it.
func (a *Allocator) Peek() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.next
}
