package records

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// Postgres is a durable RecordStore for shared control-plane databases.
type Postgres struct {
	db *sql.DB
}

// OpenPostgres opens a Postgres database (DSN = libpq / URL string).
func OpenPostgres(dsn string) (*Postgres, error) {
	if strings.TrimSpace(dsn) == "" {
		return nil, fmt.Errorf("%w: empty postgres dsn", ErrInvalidInput)
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetConnMaxLifetime(time.Hour)
	s := &Postgres{db: db}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Postgres) migrate(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS bot_records (
  tenant TEXT NOT NULL,
  collection TEXT NOT NULL,
  id TEXT NOT NULL,
  payload JSONB NOT NULL,
  created_at BIGINT NOT NULL,
  updated_at BIGINT NOT NULL,
  PRIMARY KEY (tenant, collection, id)
);
CREATE INDEX IF NOT EXISTS idx_bot_records_updated
  ON bot_records (tenant, collection, updated_at DESC, id DESC);
`)
	return err
}

// Capabilities implements Store.
func (s *Postgres) Capabilities() []Capability {
	return []Capability{CapQuery, CapDurable, CapTransactions}
}

// Close implements Store.
func (s *Postgres) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Get implements Store.
func (s *Postgres) Get(ctx context.Context, tenant, collection, id string) (Record, error) {
	if err := validateKeys(tenant, collection, id); err != nil {
		return Record{}, err
	}
	var payload []byte
	var created, updated int64
	err := s.db.QueryRowContext(ctx, `
SELECT payload, created_at, updated_at FROM bot_records
WHERE tenant = $1 AND collection = $2 AND id = $3`, tenant, collection, id,
	).Scan(&payload, &created, &updated)
	if err == sql.ErrNoRows {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, err
	}
	return Record{
		ID:        id,
		Payload:   append([]byte(nil), payload...),
		CreatedAt: time.UnixMilli(created).UTC(),
		UpdatedAt: time.UnixMilli(updated).UTC(),
	}, nil
}

// Upsert implements Store.
func (s *Postgres) Upsert(ctx context.Context, tenant, collection string, rec Record) (Record, error) {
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
INSERT INTO bot_records (tenant, collection, id, payload, created_at, updated_at)
VALUES ($1, $2, $3, $4::jsonb, $5, $6)
ON CONFLICT (tenant, collection, id) DO UPDATE SET
  payload = EXCLUDED.payload,
  updated_at = EXCLUDED.updated_at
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
func (s *Postgres) Delete(ctx context.Context, tenant, collection, id string) error {
	if err := validateKeys(tenant, collection, id); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `
DELETE FROM bot_records WHERE tenant = $1 AND collection = $2 AND id = $3`,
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
func (s *Postgres) List(ctx context.Context, tenant, collection string, q Query) (Page, error) {
	if tenant == "" || collection == "" {
		return Page{}, ErrInvalidInput
	}
	limit := normalizeLimit(q.Limit)
	args := []any{tenant, collection}
	argN := 3
	var b strings.Builder
	b.WriteString(`SELECT id, payload, created_at, updated_at FROM bot_records WHERE tenant = $1 AND collection = $2`)
	for key, val := range q.Eq {
		if !safeJSONKey(key) {
			return Page{}, fmt.Errorf("%w: bad eq key", ErrInvalidInput)
		}
		fmt.Fprintf(&b, ` AND payload->>'%s' = $%d`, key, argN)
		args = append(args, val)
		argN++
	}
	if q.After != "" {
		var afterUpdated int64
		err := s.db.QueryRowContext(ctx, `
SELECT updated_at FROM bot_records WHERE tenant = $1 AND collection = $2 AND id = $3`,
			tenant, collection, q.After).Scan(&afterUpdated)
		if err == sql.ErrNoRows {
			// Unknown cursor → start from beginning.
		} else if err != nil {
			return Page{}, err
		} else {
			fmt.Fprintf(&b, ` AND (updated_at < $%d OR (updated_at = $%d AND id < $%d))`, argN, argN+1, argN+2)
			args = append(args, afterUpdated, afterUpdated, q.After)
			argN += 3
		}
	}
	fmt.Fprintf(&b, ` ORDER BY updated_at DESC, id DESC LIMIT $%d`, argN)
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, b.String(), args...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()

	var out []Record
	for rows.Next() {
		var id string
		var payload []byte
		var created, updated int64
		if err := rows.Scan(&id, &payload, &created, &updated); err != nil {
			return Page{}, err
		}
		out = append(out, Record{
			ID:        id,
			Payload:   append([]byte(nil), payload...),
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
