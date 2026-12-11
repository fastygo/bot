// Package messenger is the Telegram-like messenger core (no Telegram): people and bots, private chats and groups,
// messages with replies, edits and deletes, realtime events for clients and a Bot API (Telegram Bot API shape) for
// bots. Plain Go: storage is the Store port, realtime is the in-memory Hub. Adapters (HTTP, CLI, MCP) only call the
// Service methods.
package messenger

import (
	"encoding/json"
	"errors"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
)

// Fixed ids. BotFather is the built-in system bot; the owner is the person the host token stands for.
const (
	BotFatherID       int64  = 1
	BotFatherUsername string = "BotFather"
	OwnerID           int64  = 100
	OwnerUsername     string = "owner"
)

// Chat types.
const (
	ChatPrivate = "private"
	ChatGroup   = "group"
)

// Member roles.
const (
	RoleCreator = "creator"
	RoleAdmin   = "administrator"
	RoleMember  = "member"
)

// Service message kinds.
const (
	ServiceGroupCreated = "group_created"
	ServiceMemberAdded  = "member_added"
	ServiceMemberLeft   = "member_left"
	ServiceTitleChanged = "title_changed"
)

// Errors. Adapters map them to HTTP statuses / Bot API error codes; every message is safe to show.
var (
	ErrNotFound     = errors.New("not found")
	ErrForbidden    = errors.New("forbidden")
	ErrInvalid      = errors.New("bad request")
	ErrConflict     = errors.New("conflict")
	ErrUnauthorized = errors.New("unauthorized")
)

// Error wraps one of the sentinel errors with a human message (Telegram-style description).
type Error struct {
	Kind    error
	Message string
}

func (e *Error) Error() string { return e.Message }
func (e *Error) Unwrap() error { return e.Kind }

func errorf(kind error, msg string) error { return &Error{Kind: kind, Message: msg} }

// User is a person or a bot.
type User struct {
	ID        int64
	Username  string
	FirstName string
	LastName  string
	IsBot     bool
	CreatedAt time.Time
}

// Chat is a private chat (two members) or a group.
type Chat struct {
	ID            int64
	Type          string
	Title         string
	CreatedBy     int64
	CreatedAt     time.Time
	LastMessageID int64
	// ReplyKeyboard is the raw ReplyKeyboardMarkup the last bot message set ("" when none).
	ReplyKeyboard string
}

// Member is a chat membership.
type Member struct {
	ChatID   int64
	UserID   int64
	Role     string
	JoinedAt time.Time
}

// Message is a stored message. Ids count per chat (Telegram-like).
type Message struct {
	ChatID       int64
	ID           int64
	FromID       int64
	Text         string
	Entities     []botapi.MessageEntity
	ReplyToID    int64
	ViaBotID     int64
	InlineMarkup *botapi.InlineKeyboardMarkup
	Service      string
	ServiceUser  int64
	CreatedAt    time.Time
	EditedAt     time.Time
	// Reveal is never stored: the full text of a sealed message, for the live event only.
	Reveal string
}

// Bot is a bot account owned by a person. The token is never stored, only its hash.
type Bot struct {
	UserID        int64
	OwnerID       int64
	TokenHash     string
	Description   string
	About         string
	Commands      []botapi.BotCommand
	WebhookURL    string
	WebhookSecret string
	WebhookError  string
	System        bool
	CreatedAt     time.Time
}

// StoredUpdate is a queued update for a bot.
type StoredUpdate struct {
	ID      int64
	Kind    string
	Payload json.RawMessage
}

// MaxTextLength is Telegram's message text limit (in UTF-16 code units; checked in runes here, close enough).
const MaxTextLength = 4096
