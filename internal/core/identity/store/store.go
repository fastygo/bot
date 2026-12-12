// Package store is the identity.Store on the application database (Laravel Go db; SQLite by default), and the
// migrations that create every table from contracts/db.
package store

import (
	"context"
	"io/fs"
	"strings"
	"time"

	"go.laravel.com/db"

	"github.com/fastygo/bot/contracts"
	"github.com/fastygo/bot/internal/core/identity"
)

// TimeFormat is fixed-width UTC, so stored times compare as text.
const TimeFormat = "2006-01-02T15:04:05.000000Z"

func ts(t time.Time) string { return t.UTC().Format(TimeFormat) }

func parse(s string) time.Time {
	t, _ := time.Parse(TimeFormat, s)
	return t
}

// Migrations runs every contracts/db/*.sql file in name order, one migration per file.
func Migrations() []db.Migration {
	names, _ := fs.Glob(contracts.Files, "db/*.sql")
	out := make([]db.Migration, 0, len(names))
	for _, n := range names {
		sql, _ := fs.ReadFile(contracts.Files, n)
		out = append(out, db.Migration{
			Name: strings.TrimSuffix(strings.TrimPrefix(n, "db/"), ".sql"),
			Run: func(ctx context.Context) error {
				_, err := db.Unprepared(ctx, string(sql))
				return err
			},
		})
	}
	return out
}

// SQL implements identity.Store with the db carried by ctx.
type SQL struct{}

var _ identity.Store = SQL{}

func (SQL) ReplaceHostToken(ctx context.Context, hash string, now time.Time) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		for _, q := range []string{"DELETE FROM identity_sessions", "DELETE FROM identity_tickets", "DELETE FROM identity_host_tokens"} {
			if _, err := db.Exec(ctx, q); err != nil {
				return err
			}
		}
		_, err := db.Exec(ctx, "INSERT INTO identity_host_tokens (id, token_hash, created_at) VALUES ('host', ?, ?)", hash, ts(now))
		return err
	})
}

func (SQL) HostTokenHash(ctx context.Context) (string, error) {
	rows, err := db.Select[string](ctx, "SELECT token_hash FROM identity_host_tokens WHERE id = 'host'")
	if err != nil || len(rows) == 0 {
		return "", err
	}
	return rows[0], nil
}

func (SQL) InsertTicket(ctx context.Context, hash string, userID int64, now, expiresAt time.Time) error {
	if _, err := db.Exec(ctx, "DELETE FROM identity_tickets WHERE expires_at <= ?", ts(now)); err != nil {
		return err
	}
	_, err := db.Exec(ctx, "INSERT INTO identity_tickets (ticket_hash, user_id, created_at, expires_at) VALUES (?, ?, ?, ?)",
		hash, userID, ts(now), ts(expiresAt))
	return err
}

func (SQL) ConsumeTicket(ctx context.Context, hash string, now time.Time) (int64, bool, error) {
	rows, err := db.Select[int64](ctx, "SELECT user_id FROM identity_tickets WHERE ticket_hash = ? AND expires_at > ?", hash, ts(now))
	if err != nil {
		return 0, false, err
	}
	res, err := db.Exec(ctx, "DELETE FROM identity_tickets WHERE ticket_hash = ?", hash)
	if err != nil {
		return 0, false, err
	}
	n, err := res.RowsAffected()
	if err != nil || n == 0 || len(rows) == 0 {
		return 0, false, err
	}
	return rows[0], true, nil
}

func (SQL) InsertSession(ctx context.Context, hash string, s identity.Session) error {
	if _, err := db.Exec(ctx, "DELETE FROM identity_sessions WHERE expires_at <= ?", ts(s.CreatedAt)); err != nil {
		return err
	}
	_, err := db.Exec(ctx,
		"INSERT INTO identity_sessions (session_hash, user_id, via, created_at, last_seen_at, expires_at) VALUES (?, ?, ?, ?, ?, ?)",
		hash, s.UserID, string(s.Via), ts(s.CreatedAt), ts(s.LastSeenAt), ts(s.ExpiresAt))
	return err
}

type sessionRow struct {
	UserID     int64  `db:"user_id"`
	Via        string `db:"via"`
	CreatedAt  string `db:"created_at"`
	LastSeenAt string `db:"last_seen_at"`
	ExpiresAt  string `db:"expires_at"`
}

func (SQL) FindSession(ctx context.Context, hash string, now time.Time) (identity.Session, bool, error) {
	rows, err := db.Select[sessionRow](ctx,
		"SELECT user_id, via, created_at, last_seen_at, expires_at FROM identity_sessions WHERE session_hash = ? AND expires_at > ?", hash, ts(now))
	if err != nil || len(rows) == 0 {
		return identity.Session{}, false, err
	}
	r := rows[0]
	return identity.Session{UserID: r.UserID, Via: identity.Via(r.Via), CreatedAt: parse(r.CreatedAt), LastSeenAt: parse(r.LastSeenAt), ExpiresAt: parse(r.ExpiresAt)}, true, nil
}

func (SQL) TouchSession(ctx context.Context, hash string, lastSeenAt, expiresAt time.Time) error {
	_, err := db.Exec(ctx, "UPDATE identity_sessions SET last_seen_at = ?, expires_at = ? WHERE session_hash = ?", ts(lastSeenAt), ts(expiresAt), hash)
	return err
}

func (SQL) DeleteSession(ctx context.Context, hash string) error {
	_, err := db.Exec(ctx, "DELETE FROM identity_sessions WHERE session_hash = ?", hash)
	return err
}

func (SQL) SetPassword(ctx context.Context, username, hash string, now time.Time) error {
	return db.Transaction(ctx, func(ctx context.Context) error {
		if _, err := db.Exec(ctx, "DELETE FROM identity_passwords WHERE username = ?", username); err != nil {
			return err
		}
		_, err := db.Exec(ctx, "INSERT INTO identity_passwords (username, password_hash, created_at) VALUES (?, ?, ?)", username, hash, ts(now))
		return err
	})
}

func (SQL) PasswordHash(ctx context.Context, username string) (string, error) {
	rows, err := db.Select[string](ctx, "SELECT password_hash FROM identity_passwords WHERE username = ?", username)
	if err != nil || len(rows) == 0 {
		return "", err
	}
	return rows[0], nil
}

func (SQL) DeletePassword(ctx context.Context, username string) (bool, error) {
	res, err := db.Exec(ctx, "DELETE FROM identity_passwords WHERE username = ?", username)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
