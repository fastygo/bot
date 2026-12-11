package telegram

import (
	"sync"
	"time"
)

// RecipientStatus is the deliverability of a chat.
type RecipientStatus int

const (
	RecipientActive   RecipientStatus = iota
	RecipientInactive                 // blocked, kicked, left, or 403 Forbidden
)

func (s RecipientStatus) String() string {
	if s == RecipientInactive {
		return "inactive"
	}
	return "active"
}

// Recipient is one chat the bot has talked to.
type Recipient struct {
	ChatID    int64
	UserID    int64
	Kind      ChatKind
	Status    RecipientStatus
	Reason    string
	UpdatedAt time.Time
}

// RecipientStore is a pluggable destination status map. Implementations must
// be safe for concurrent use. Do not log tokens here.
type RecipientStore interface {
	Get(chatID int64) (Recipient, bool)
	Set(Recipient)
}

// MemoryRecipients is an in-process store.
type MemoryRecipients struct {
	mu   sync.Mutex
	byID map[int64]Recipient
}

func NewMemoryRecipients() *MemoryRecipients {
	return &MemoryRecipients{byID: make(map[int64]Recipient)}
}

func (s *MemoryRecipients) Get(chatID int64) (Recipient, bool) {
	if s == nil {
		return Recipient{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.byID[chatID]
	return r, ok
}

func (s *MemoryRecipients) Set(r Recipient) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byID[r.ChatID] = r
}

func (s *MemoryRecipients) Inactive(chatID int64) bool {
	r, ok := s.Get(chatID)
	return ok && r.Status == RecipientInactive
}

func KindFromChatType(t string) ChatKind {
	switch t {
	case "group", "supergroup":
		return ChatGroup
	case "channel":
		return ChatChannel
	default:
		return ChatPrivate
	}
}
