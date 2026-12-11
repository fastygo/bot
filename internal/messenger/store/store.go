// Package store is the messenger.Store on the application database (Laravel Go db, SQLite by default). Tables:
// contracts/db/0002_messenger.sql.
package store

import (
	"context"
	"encoding/json"
	"time"

	"go.laravel.com/db"

	"github.com/fastygo/bot/internal/messenger"
	"github.com/fastygo/bot/pkg/botapi"
)

const timeFormat = "2006-01-02T15:04:05.000000Z"

func ts(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(timeFormat)
}

func parse(s string) time.Time {
	t, _ := time.Parse(timeFormat, s)
	return t
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// SQL implements messenger.Store with the db carried by ctx.
type SQL struct{}

var _ messenger.Store = SQL{}

func (SQL) InTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if db.InTransaction(ctx) {
		return fn(ctx)
	}
	return db.Transaction(ctx, fn)
}

type userRow struct {
	ID        int64  `db:"id"`
	Username  string `db:"username"`
	FirstName string `db:"first_name"`
	LastName  string `db:"last_name"`
	IsBot     int    `db:"is_bot"`
	CreatedAt string `db:"created_at"`
}

const userCols = "id, username, first_name, last_name, is_bot, created_at"

func (r userRow) user() messenger.User {
	return messenger.User{ID: r.ID, Username: r.Username, FirstName: r.FirstName, LastName: r.LastName, IsBot: r.IsBot == 1, CreatedAt: parse(r.CreatedAt)}
}

func oneUser(ctx context.Context, q string, args ...any) (messenger.User, bool, error) {
	rows, err := db.Select[userRow](ctx, q, args...)
	if err != nil || len(rows) == 0 {
		return messenger.User{}, false, err
	}
	return rows[0].user(), true, nil
}

func (SQL) InsertUser(ctx context.Context, u messenger.User) (messenger.User, error) {
	err := (SQL{}).InTx(ctx, func(ctx context.Context) error {
		if u.ID == 0 {
			next, err := db.SelectOne[int64](ctx, "SELECT COALESCE(MAX(id), 100) + 1 FROM msg_users")
			if err != nil {
				return err
			}
			u.ID = next
		}
		_, err := db.Exec(ctx, "INSERT INTO msg_users ("+userCols+") VALUES (?, ?, ?, ?, ?, ?)",
			u.ID, u.Username, u.FirstName, u.LastName, b2i(u.IsBot), ts(u.CreatedAt))
		return err
	})
	return u, err
}

func (SQL) User(ctx context.Context, id int64) (messenger.User, bool, error) {
	return oneUser(ctx, "SELECT "+userCols+" FROM msg_users WHERE id = ?", id)
}

func (SQL) UserByUsername(ctx context.Context, username string) (messenger.User, bool, error) {
	return oneUser(ctx, "SELECT "+userCols+" FROM msg_users WHERE username = ? COLLATE NOCASE", username)
}

func (SQL) Users(ctx context.Context) ([]messenger.User, error) {
	rows, err := db.Select[userRow](ctx, "SELECT "+userCols+" FROM msg_users ORDER BY is_bot, id")
	out := make([]messenger.User, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.user())
	}
	return out, err
}

func (SQL) RenameUser(ctx context.Context, id int64, firstName string) error {
	_, err := db.Exec(ctx, "UPDATE msg_users SET first_name = ? WHERE id = ?", firstName, id)
	return err
}

func (SQL) DeleteUser(ctx context.Context, id int64) error {
	_, err := db.Exec(ctx, "DELETE FROM msg_users WHERE id = ?", id)
	return err
}

type chatRow struct {
	ID            int64  `db:"id"`
	Type          string `db:"type"`
	Title         string `db:"title"`
	CreatedBy     int64  `db:"created_by"`
	CreatedAt     string `db:"created_at"`
	LastMessageID int64  `db:"last_message_id"`
	ReplyKeyboard string `db:"reply_keyboard"`
}

const chatCols = "c.id, c.type, c.title, c.created_by, c.created_at, c.last_message_id, c.reply_keyboard"

func (r chatRow) chat() messenger.Chat {
	return messenger.Chat{ID: r.ID, Type: r.Type, Title: r.Title, CreatedBy: r.CreatedBy, CreatedAt: parse(r.CreatedAt), LastMessageID: r.LastMessageID, ReplyKeyboard: r.ReplyKeyboard}
}

func (SQL) InsertChat(ctx context.Context, c messenger.Chat, members []messenger.Member) (messenger.Chat, error) {
	err := (SQL{}).InTx(ctx, func(ctx context.Context) error {
		q := "SELECT COALESCE(MAX(id), 1000000) + 1 FROM msg_chats WHERE id > 0"
		if c.Type == messenger.ChatGroup {
			q = "SELECT COALESCE(MIN(id), -1000000000000) - 1 FROM msg_chats WHERE id < 0"
		}
		id, err := db.SelectOne[int64](ctx, q)
		if err != nil {
			return err
		}
		c.ID = id
		if _, err := db.Exec(ctx, "INSERT INTO msg_chats (id, type, title, created_by, created_at) VALUES (?, ?, ?, ?, ?)",
			c.ID, c.Type, c.Title, c.CreatedBy, ts(c.CreatedAt)); err != nil {
			return err
		}
		for _, m := range members {
			m.ChatID = c.ID
			if err := (SQL{}).UpsertMember(ctx, m); err != nil {
				return err
			}
		}
		return nil
	})
	return c, err
}

func oneChat(ctx context.Context, q string, args ...any) (messenger.Chat, bool, error) {
	rows, err := db.Select[chatRow](ctx, q, args...)
	if err != nil || len(rows) == 0 {
		return messenger.Chat{}, false, err
	}
	return rows[0].chat(), true, nil
}

func (SQL) Chat(ctx context.Context, id int64) (messenger.Chat, bool, error) {
	return oneChat(ctx, "SELECT "+chatCols+" FROM msg_chats c WHERE c.id = ?", id)
}

func (SQL) PrivateChat(ctx context.Context, a, b int64) (messenger.Chat, bool, error) {
	return oneChat(ctx, "SELECT "+chatCols+" FROM msg_chats c "+
		"JOIN msg_members ma ON ma.chat_id = c.id AND ma.user_id = ? "+
		"JOIN msg_members mb ON mb.chat_id = c.id AND mb.user_id = ? WHERE c.type = 'private' LIMIT 1", a, b)
}

func (SQL) ChatsOf(ctx context.Context, userID int64) ([]messenger.Chat, error) {
	rows, err := db.Select[chatRow](ctx, "SELECT "+chatCols+" FROM msg_chats c JOIN msg_members m ON m.chat_id = c.id AND m.user_id = ? "+
		"LEFT JOIN msg_messages lm ON lm.chat_id = c.id AND lm.id = c.last_message_id "+
		"ORDER BY COALESCE(lm.created_at, c.created_at) DESC", userID)
	out := make([]messenger.Chat, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.chat())
	}
	return out, err
}

func (SQL) SetChatTitle(ctx context.Context, id int64, title string) error {
	_, err := db.Exec(ctx, "UPDATE msg_chats SET title = ? WHERE id = ?", title, id)
	return err
}

func (SQL) SetReplyKeyboard(ctx context.Context, id int64, raw string) error {
	_, err := db.Exec(ctx, "UPDATE msg_chats SET reply_keyboard = ? WHERE id = ?", raw, id)
	return err
}

type memberRow struct {
	ChatID   int64  `db:"chat_id"`
	UserID   int64  `db:"user_id"`
	Role     string `db:"role"`
	JoinedAt string `db:"joined_at"`
}

func (r memberRow) member() messenger.Member {
	return messenger.Member{ChatID: r.ChatID, UserID: r.UserID, Role: r.Role, JoinedAt: parse(r.JoinedAt)}
}

func (SQL) Members(ctx context.Context, chatID int64) ([]messenger.Member, error) {
	rows, err := db.Select[memberRow](ctx, "SELECT chat_id, user_id, role, joined_at FROM msg_members WHERE chat_id = ? ORDER BY joined_at, user_id", chatID)
	out := make([]messenger.Member, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.member())
	}
	return out, err
}

func (SQL) Member(ctx context.Context, chatID, userID int64) (messenger.Member, bool, error) {
	rows, err := db.Select[memberRow](ctx, "SELECT chat_id, user_id, role, joined_at FROM msg_members WHERE chat_id = ? AND user_id = ?", chatID, userID)
	if err != nil || len(rows) == 0 {
		return messenger.Member{}, false, err
	}
	return rows[0].member(), true, nil
}

func (SQL) UpsertMember(ctx context.Context, m messenger.Member) error {
	_, err := db.Exec(ctx, "INSERT INTO msg_members (chat_id, user_id, role, joined_at) VALUES (?, ?, ?, ?) "+
		"ON CONFLICT (chat_id, user_id) DO UPDATE SET role = excluded.role", m.ChatID, m.UserID, m.Role, ts(m.JoinedAt))
	return err
}

func (SQL) DeleteMember(ctx context.Context, chatID, userID int64) error {
	_, err := db.Exec(ctx, "DELETE FROM msg_members WHERE chat_id = ? AND user_id = ?", chatID, userID)
	return err
}

type messageRow struct {
	ChatID       int64  `db:"chat_id"`
	ID           int64  `db:"id"`
	FromID       int64  `db:"from_id"`
	Text         string `db:"text"`
	Entities     string `db:"entities"`
	ReplyToID    int64  `db:"reply_to_id"`
	ViaBotID     int64  `db:"via_bot_id"`
	InlineMarkup string `db:"inline_markup"`
	Service      string `db:"service"`
	ServiceUser  int64  `db:"service_user"`
	CreatedAt    string `db:"created_at"`
	EditedAt     string `db:"edited_at"`
}

const messageCols = "chat_id, id, from_id, text, entities, reply_to_id, via_bot_id, inline_markup, service, service_user, created_at, edited_at"

func (r messageRow) message() messenger.Message {
	m := messenger.Message{ChatID: r.ChatID, ID: r.ID, FromID: r.FromID, Text: r.Text, ReplyToID: r.ReplyToID, ViaBotID: r.ViaBotID,
		Service: r.Service, ServiceUser: r.ServiceUser, CreatedAt: parse(r.CreatedAt), EditedAt: parse(r.EditedAt)}
	if r.Entities != "" {
		_ = json.Unmarshal([]byte(r.Entities), &m.Entities)
	}
	if r.InlineMarkup != "" {
		var mk botapi.InlineKeyboardMarkup
		if json.Unmarshal([]byte(r.InlineMarkup), &mk) == nil {
			m.InlineMarkup = &mk
		}
	}
	return m
}

func encode(m messenger.Message) (entities, markup string) {
	if len(m.Entities) > 0 {
		b, _ := json.Marshal(m.Entities)
		entities = string(b)
	}
	if m.InlineMarkup != nil {
		b, _ := json.Marshal(m.InlineMarkup)
		markup = string(b)
	}
	return
}

func (SQL) InsertMessage(ctx context.Context, m messenger.Message) (messenger.Message, error) {
	err := (SQL{}).InTx(ctx, func(ctx context.Context) error {
		next, err := db.SelectOne[int64](ctx, "SELECT last_message_id + 1 FROM msg_chats WHERE id = ?", m.ChatID)
		if err != nil {
			return err
		}
		m.ID = next
		ents, mk := encode(m)
		if _, err := db.Exec(ctx, "INSERT INTO msg_messages ("+messageCols+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
			m.ChatID, m.ID, m.FromID, m.Text, ents, m.ReplyToID, m.ViaBotID, mk, m.Service, m.ServiceUser, ts(m.CreatedAt), ts(m.EditedAt)); err != nil {
			return err
		}
		_, err = db.Exec(ctx, "UPDATE msg_chats SET last_message_id = ? WHERE id = ?", m.ID, m.ChatID)
		return err
	})
	return m, err
}

func (SQL) Message(ctx context.Context, chatID, id int64) (messenger.Message, bool, error) {
	rows, err := db.Select[messageRow](ctx, "SELECT "+messageCols+" FROM msg_messages WHERE chat_id = ? AND id = ?", chatID, id)
	if err != nil || len(rows) == 0 {
		return messenger.Message{}, false, err
	}
	return rows[0].message(), true, nil
}

func (SQL) UpdateMessage(ctx context.Context, m messenger.Message) error {
	ents, mk := encode(m)
	_, err := db.Exec(ctx, "UPDATE msg_messages SET text = ?, entities = ?, inline_markup = ?, edited_at = ? WHERE chat_id = ? AND id = ?",
		m.Text, ents, mk, ts(m.EditedAt), m.ChatID, m.ID)
	return err
}

func (SQL) DeleteMessage(ctx context.Context, chatID, id int64) (bool, error) {
	res, err := db.Exec(ctx, "DELETE FROM msg_messages WHERE chat_id = ? AND id = ?", chatID, id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (SQL) Messages(ctx context.Context, chatID, before int64, limit int) ([]messenger.Message, error) {
	if before <= 0 {
		before = 1 << 62
	}
	rows, err := db.Select[messageRow](ctx, "SELECT "+messageCols+" FROM msg_messages WHERE chat_id = ? AND id < ? ORDER BY id DESC LIMIT ?", chatID, before, limit)
	out := make([]messenger.Message, len(rows))
	for i, r := range rows {
		out[len(rows)-1-i] = r.message()
	}
	return out, err
}

type botRow struct {
	UserID        int64  `db:"user_id"`
	OwnerID       int64  `db:"owner_id"`
	TokenHash     string `db:"token_hash"`
	Description   string `db:"description"`
	About         string `db:"about"`
	Commands      string `db:"commands"`
	WebhookURL    string `db:"webhook_url"`
	WebhookSecret string `db:"webhook_secret"`
	WebhookError  string `db:"webhook_error"`
	System        int    `db:"system"`
	CreatedAt     string `db:"created_at"`
}

const botCols = "user_id, owner_id, token_hash, description, about, commands, webhook_url, webhook_secret, webhook_error, system, created_at"

func (r botRow) bot() messenger.Bot {
	b := messenger.Bot{UserID: r.UserID, OwnerID: r.OwnerID, TokenHash: r.TokenHash, Description: r.Description, About: r.About,
		WebhookURL: r.WebhookURL, WebhookSecret: r.WebhookSecret, WebhookError: r.WebhookError, System: r.System == 1, CreatedAt: parse(r.CreatedAt)}
	_ = json.Unmarshal([]byte(r.Commands), &b.Commands)
	return b
}

func cmds(b messenger.Bot) string {
	if b.Commands == nil {
		return "[]"
	}
	raw, _ := json.Marshal(b.Commands)
	return string(raw)
}

func (SQL) InsertBot(ctx context.Context, b messenger.Bot) error {
	_, err := db.Exec(ctx, "INSERT INTO msg_bots ("+botCols+") VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)",
		b.UserID, b.OwnerID, b.TokenHash, b.Description, b.About, cmds(b), b.WebhookURL, b.WebhookSecret, b.WebhookError, b2i(b.System), ts(b.CreatedAt))
	if err == nil {
		_, err = db.Exec(ctx, "INSERT INTO msg_bot_counters (bot_id, last_update_id) VALUES (?, 0)", b.UserID)
	}
	return err
}

func botsWhere(ctx context.Context, where string, args ...any) ([]messenger.Bot, error) {
	rows, err := db.Select[botRow](ctx, "SELECT "+botCols+" FROM msg_bots WHERE "+where+" ORDER BY user_id", args...)
	out := make([]messenger.Bot, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.bot())
	}
	return out, err
}

func (SQL) Bot(ctx context.Context, userID int64) (messenger.Bot, bool, error) {
	bs, err := botsWhere(ctx, "user_id = ?", userID)
	if err != nil || len(bs) == 0 {
		return messenger.Bot{}, false, err
	}
	return bs[0], true, nil
}

func (SQL) BotsOf(ctx context.Context, ownerID int64) ([]messenger.Bot, error) {
	return botsWhere(ctx, "owner_id = ? AND system = 0", ownerID)
}

func (SQL) WebhookBots(ctx context.Context) ([]messenger.Bot, error) {
	return botsWhere(ctx, "webhook_url <> ''")
}

func (SQL) UpdateBot(ctx context.Context, b messenger.Bot) error {
	_, err := db.Exec(ctx, "UPDATE msg_bots SET token_hash = ?, description = ?, about = ?, commands = ?, webhook_url = ?, webhook_secret = ?, webhook_error = ? WHERE user_id = ?",
		b.TokenHash, b.Description, b.About, cmds(b), b.WebhookURL, b.WebhookSecret, b.WebhookError, b.UserID)
	return err
}

func (SQL) EnqueueUpdate(ctx context.Context, botID int64, u botapi.Update) (int64, error) {
	var id int64
	err := (SQL{}).InTx(ctx, func(ctx context.Context) error {
		if _, err := db.Exec(ctx, "INSERT OR IGNORE INTO msg_bot_counters (bot_id, last_update_id) VALUES (?, 0)", botID); err != nil {
			return err
		}
		if _, err := db.Exec(ctx, "UPDATE msg_bot_counters SET last_update_id = last_update_id + 1 WHERE bot_id = ?", botID); err != nil {
			return err
		}
		n, err := db.SelectOne[int64](ctx, "SELECT last_update_id FROM msg_bot_counters WHERE bot_id = ?", botID)
		if err != nil {
			return err
		}
		id, u.UpdateID = n, n
		raw, err := json.Marshal(u)
		if err != nil {
			return err
		}
		_, err = db.Exec(ctx, "INSERT INTO msg_bot_updates (bot_id, update_id, kind, payload, created_at) VALUES (?, ?, ?, ?, ?)",
			botID, id, u.Kind(), string(raw), ts(time.Now()))
		return err
	})
	return id, err
}

type updateRow struct {
	ID      int64  `db:"update_id"`
	Kind    string `db:"kind"`
	Payload string `db:"payload"`
}

func (SQL) PendingUpdates(ctx context.Context, botID int64, limit int) ([]messenger.StoredUpdate, error) {
	rows, err := db.Select[updateRow](ctx, "SELECT update_id, kind, payload FROM msg_bot_updates WHERE bot_id = ? ORDER BY update_id LIMIT ?", botID, limit)
	out := make([]messenger.StoredUpdate, 0, len(rows))
	for _, r := range rows {
		out = append(out, messenger.StoredUpdate{ID: r.ID, Kind: r.Kind, Payload: json.RawMessage(r.Payload)})
	}
	return out, err
}

func (SQL) AckUpdates(ctx context.Context, botID, offset int64) error {
	_, err := db.Exec(ctx, "DELETE FROM msg_bot_updates WHERE bot_id = ? AND update_id < ?", botID, offset)
	return err
}

func (SQL) DeleteUpdate(ctx context.Context, botID, id int64) error {
	_, err := db.Exec(ctx, "DELETE FROM msg_bot_updates WHERE bot_id = ? AND update_id = ?", botID, id)
	return err
}

func (SQL) DeleteAllUpdates(ctx context.Context, botID int64) error {
	_, err := db.Exec(ctx, "DELETE FROM msg_bot_updates WHERE bot_id = ?", botID)
	return err
}

func (SQL) CountUpdates(ctx context.Context, botID int64) (int, error) {
	return db.SelectOne[int](ctx, "SELECT COUNT(*) FROM msg_bot_updates WHERE bot_id = ?", botID)
}
