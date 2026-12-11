package messenger

import (
	"context"

	"github.com/fastygo/bot/pkg/botapi"
)

// Store is the messenger's storage port. The SQL implementation lives in messenger/store. Every method takes the
// caller's ctx (it carries the database connection or transaction).
type Store interface {
	// InTx runs fn in one transaction.
	InTx(ctx context.Context, fn func(ctx context.Context) error) error

	InsertUser(ctx context.Context, u User) (User, error)
	User(ctx context.Context, id int64) (User, bool, error)
	UserByUsername(ctx context.Context, username string) (User, bool, error)
	Users(ctx context.Context) ([]User, error)
	RenameUser(ctx context.Context, id int64, firstName string) error
	DeleteUser(ctx context.Context, id int64) error

	// InsertChat allocates the id (positive for private chats, negative for groups) and adds the members.
	InsertChat(ctx context.Context, c Chat, members []Member) (Chat, error)
	Chat(ctx context.Context, id int64) (Chat, bool, error)
	PrivateChat(ctx context.Context, a, b int64) (Chat, bool, error)
	ChatsOf(ctx context.Context, userID int64) ([]Chat, error)
	SetChatTitle(ctx context.Context, id int64, title string) error
	SetReplyKeyboard(ctx context.Context, id int64, raw string) error
	Members(ctx context.Context, chatID int64) ([]Member, error)
	Member(ctx context.Context, chatID, userID int64) (Member, bool, error)
	UpsertMember(ctx context.Context, m Member) error
	DeleteMember(ctx context.Context, chatID, userID int64) error

	// InsertMessage allocates the per-chat id and moves the chat's last_message_id.
	InsertMessage(ctx context.Context, m Message) (Message, error)
	Message(ctx context.Context, chatID, id int64) (Message, bool, error)
	UpdateMessage(ctx context.Context, m Message) error
	DeleteMessage(ctx context.Context, chatID, id int64) (bool, error)
	// Messages returns up to limit messages with id < before (0 = newest), oldest first.
	Messages(ctx context.Context, chatID, before int64, limit int) ([]Message, error)

	InsertBot(ctx context.Context, b Bot) error
	Bot(ctx context.Context, userID int64) (Bot, bool, error)
	BotsOf(ctx context.Context, ownerID int64) ([]Bot, error)
	UpdateBot(ctx context.Context, b Bot) error

	// EnqueueUpdate allocates the bot's next update_id, sets it on u and stores it.
	EnqueueUpdate(ctx context.Context, botID int64, u botapi.Update) (int64, error)
	PendingUpdates(ctx context.Context, botID int64, limit int) ([]StoredUpdate, error)
	// AckUpdates deletes the bot's updates with id < offset.
	AckUpdates(ctx context.Context, botID, offset int64) error
	DeleteUpdate(ctx context.Context, botID, id int64) error
	DeleteAllUpdates(ctx context.Context, botID int64) error
	CountUpdates(ctx context.Context, botID int64) (int, error)
	// WebhookBots lists bots with a webhook URL (to resume delivery after a restart).
	WebhookBots(ctx context.Context) ([]Bot, error)
}
