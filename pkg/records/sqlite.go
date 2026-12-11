package records

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

// SQLite is a durable RecordStore for single-node BotApp deploys.
type SQLite struct {
	db *sql.DB
}

// OpenSQLite opens (or creates) a SQLite database at path.
func OpenSQLite(path string) (*SQLite, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("%w: empty sqlite path", ErrInvalidInput)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &SQLite{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *SQLite) migrate() error {
	_, err := s.db.Exec(`
CREATE TABLE IF NOT EXISTS records (
  tenant TEXT NOT NULL,
  collection TEXT NOT NULL,
  id TEXT NOT NULL,
  payload TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (tenant, collection, id)
);
CREATE INDEX IF NOT EXISTS idx_records_updated
  ON records (tenant, collection, updated_at DESC, id DESC);
`)
	return err
}

// Capabilities implements Store.
func (s *SQLite) Capabilities() []Capability {
	return []Capability{CapQuery, CapDurable, CapTransactions}
}

// Close implements Store.
func (s *SQLite) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Get implements Store.
func (s *SQLite) Get(ctx context.Context, tenant, collection, id string) (Record, error) {
	if err := validateKeys(tenant, collection, id); err != nil {
		return Record{}, err
	}
	var payload string
	var created, updated int64
	err := s.db.QueryRowContext(ctx, `
SELECT payload, created_at, updated_at FROM records
WHERE tenant = ? AND collection = ? AND id = ?`, tenant, collection, id,
	).Scan(&payload, &created, &updated)
	if err == sql.ErrNoRows {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, err
	}
	return Record{
		ID:        id,
		Payload:   []byte(payload),
		CreatedAt: time.UnixMilli(created).UTC(),
		UpdatedAt: time.UnixMilli(updated).UTC(),
	}, nil
}

// Upsert implements Store.
func (s *SQLite) Upsert(ctx context.Context, tenant, collection string, rec Record) (Record, error) {
	if tenant == "" || collection == "" {
		return Record{}, ErrInvalidInput
	}
	payload, err := ensurePayload(rec.Payload)
	if err != nil {
		return Record{}, err
	}
	id := rec.ID
	if id == "" {
		id = newID()
	}
	now := time.Now().UTC()
	existing, err := s.Get(ctx, tenant, collection, id)
	created := now
	if err == nil {
		created = existing.CreatedAt
	} else if err != ErrNotFound {
		return Record{}, err
	}
	_, err = s.db.ExecContext(ctx, `
INSERT INTO records (tenant, collection, id, payload, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(tenant, collection, id) DO UPDATE SET
  payload = excluded.payload,
  updated_at = excluded.updated_at
`, tenant, collection, id, string(payload), created.UnixMilli(), now.UnixMilli())
	if err != nil {
		return Record{}, err
	}
	return Record{
		ID:        id,
		Payload:   append([]byte(nil), payload...),
		CreatedAt: created,
		UpdatedAt: now,
	}, nil
}

// Delete implements Store.
func (s *SQLite) Delete(ctx context.Context, tenant, collection, id string) error {
	if err := validateKeys(tenant, collection, id); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `
DELETE FROM records WHERE tenant = ? AND collection = ? AND id = ?`,
		tenant, collection, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

// List implements Store.
func (s *SQLite) List(ctx context.Context, tenant, collection string, q Query) (Page, error) {
	if tenant == "" || collection == "" {
		return Page{}, ErrInvalidInput
	}
	limit := normalizeLimit(q.Limit)
	args := []any{tenant, collection}
	var b strings.Builder
	b.WriteString(`SELECT id, payload, created_at, updated_at FROM records WHERE tenant = ? AND collection = ?`)
	for key, val := range q.Eq {
		// json_extract for string payload fields; key must be simple identifier.
		if !safeJSONKey(key) {
			return Page{}, fmt.Errorf("%w: bad eq key", ErrInvalidInput)
		}
		b.WriteString(` AND json_extract(payload, '$.`)
		b.WriteString(key)
		b.WriteString(`') = ?`)
		args = append(args, val)
	}
	if q.After != "" {
		var afterUpdated int64
		err := s.db.QueryRowContext(ctx, `
SELECT updated_at FROM records WHERE tenant = ? AND collection = ? AND id = ?`,
			tenant, collection, q.After).Scan(&afterUpdated)
		if err == sql.ErrNoRows {
			// Unknown cursor → start from beginning.
		} else if err != nil {
			return Page{}, err
		} else {
			b.WriteString(` AND (updated_at < ? OR (updated_at = ? AND id < ?))`)
			args = append(args, afterUpdated, afterUpdated, q.After)
		}
	}
	b.WriteString(` ORDER BY updated_at DESC, id DESC LIMIT ?`)
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()

	var out []Record
	for rows.Next() {
		var id, payload string
		var created, updated int64
		if err := rows.Scan(&id, &payload, &created, &updated); err != nil {
			return Page{}, err
		}
		out = append(out, Record{
			ID:        id,
			Payload:   []byte(payload),
			CreatedAt: time.UnixMilli(created).UTC(),
			UpdatedAt: time.UnixMilli(updated).UTC(),
		})
	}
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	page := Page{}
	if len(out) > limit {
		page.Records = out[:limit]
		page.Next = page.Records[len(page.Records)-1].ID
	} else {
		page.Records = out
	}
	return page, nil
}

func safeJSONKey(key string) bool {
	if key == "" {
		return false
	}
	for _, r := range key {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			continue
		}
		return false
	}
	return true
}
