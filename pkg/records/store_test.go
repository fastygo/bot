package records

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMemoryStoreContract(t *testing.T) {
	runStoreContract(t, NewMemory())
}

func TestSQLiteStoreContract(t *testing.T) {
	path := filepath.Join(t.TempDir(), "records.db")
	store, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	runStoreContract(t, store)
	if !HasCapability(store, CapDurable) {
		t.Fatal("sqlite should be durable")
	}
}

func TestPostgresStoreContract(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("BOT_RECORDS_TEST_DSN"))
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("DATABASE_URL"))
	}
	if dsn == "" {
		t.Skip("set BOT_RECORDS_TEST_DSN (or DATABASE_URL) to run Postgres RecordStore tests")
	}
	store, err := OpenPostgres(dsn)
	if err != nil {
		t.Fatalf("open postgres: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	runStoreContract(t, store)
	if !HasCapability(store, CapDurable) {
		t.Fatal("postgres should be durable")
	}
}

func TestOpenDrivers(t *testing.T) {
	mem, err := Open("memory", "")
	if err != nil {
		t.Fatal(err)
	}
	_ = mem.Close()

	path := filepath.Join(t.TempDir(), "x.db")
	sqlStore, err := Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_ = sqlStore.Close()

	_, err = Open("postgres", "")
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty postgres dsn err = %v, want ErrInvalidInput", err)
	}

	_, err = Open("airtable", "")
	if !errors.Is(err, ErrUnknownDriver) {
		t.Fatalf("err = %v, want ErrUnknownDriver", err)
	}
}

func runStoreContract(t *testing.T, store Store) {
	t.Helper()
	ctx := context.Background()
	tenant := "t1-contract"
	col := "notes"

	_, err := store.Get(ctx, tenant, col, "missing")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("get missing: %v", err)
	}

	rec, err := store.Upsert(ctx, tenant, col, Record{
		Payload: json.RawMessage(`{"text":"hello","tag":"a"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if rec.ID == "" || string(rec.Payload) == "" {
		t.Fatalf("upsert = %#v", rec)
	}

	got, err := store.Get(ctx, tenant, col, rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != rec.ID {
		t.Fatalf("get id = %q", got.ID)
	}

	_, err = store.Upsert(ctx, tenant, col, Record{
		Payload: json.RawMessage(`{"text":"other","tag":"b"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	page, err := store.List(ctx, tenant, col, Query{Eq: map[string]string{"tag": "a"}, Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Records) != 1 || page.Records[0].ID != rec.ID {
		t.Fatalf("eq list = %#v", page)
	}

	for i := 0; i < 3; i++ {
		_, err := store.Upsert(ctx, tenant, col, Record{
			Payload: json.RawMessage(`{"text":"p","tag":"page"}`),
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	p1, err := store.List(ctx, tenant, col, Query{Eq: map[string]string{"tag": "page"}, Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(p1.Records) != 2 || p1.Next == "" {
		t.Fatalf("page1 = %#v", p1)
	}
	p2, err := store.List(ctx, tenant, col, Query{Eq: map[string]string{"tag": "page"}, Limit: 2, After: p1.Next})
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.Records) < 1 {
		t.Fatalf("page2 = %#v", p2)
	}

	if err := store.Delete(ctx, tenant, col, rec.ID); err != nil {
		t.Fatal(err)
	}
	_, err = store.Get(ctx, tenant, col, rec.ID)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("after delete: %v", err)
	}

	if !HasCapability(store, CapQuery) {
		t.Fatal("expected query capability")
	}
}
