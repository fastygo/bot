package reliability

import (
	"errors"
	"sync"
	"time"
)

// ErrRecipientInactive is returned by Pipeline.Send when the chat is marked
// inactive (blocked the bot, kicked, etc.).
var ErrRecipientInactive = errors.New("reliability: recipient inactive")

// InactiveStore remembers chats that should not be sent to.
type InactiveStore struct {
	mu   sync.Mutex
	when map[int64]time.Time
}

// NewInactiveStore returns an in-memory InactiveStore.
func NewInactiveStore() *InactiveStore {
	return &InactiveStore{when: make(map[int64]time.Time)}
}

// Mark records chatID as inactive (blocked or kicked).
func (s *InactiveStore) Mark(chatID int64) {
	if s == nil || chatID == 0 {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.when[chatID] = time.Now()
}

// Clear marks chatID as active again.
func (s *InactiveStore) Clear(chatID int64) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.when, chatID)
}

// IsInactive reports whether chatID is marked inactive.
func (s *InactiveStore) IsInactive(chatID int64) bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.when[chatID]
	return ok
}

// When returns the time chatID was marked inactive.
func (s *InactiveStore) When(chatID int64) (time.Time, bool) {
	if s == nil {
		return time.Time{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.when[chatID]
	return t, ok
}
