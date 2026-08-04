// Package records is the industry RecordStore port (ADR 002).
// Surfaces never import drivers; templates talk only to Store.
package records

import (
	"context"
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrNotFound      = errors.New("records: not found")
	ErrInvalidInput  = errors.New("records: invalid input")
	ErrNotSupported  = errors.New("records: capability not supported")
	ErrUnknownDriver = errors.New("records: unknown driver")
)

// DefaultLimit is used when Query.Limit is zero.
const DefaultLimit = 50

// MaxLimit caps a single List page.
const MaxLimit = 200

// Record is one JSON-shaped row in a named collection.
type Record struct {
	ID        string          `json:"id"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

// Query is an intentionally small filter subset (not arbitrary SQL).
type Query struct {
	// Eq matches payload object string fields (JSON keys).
	Eq map[string]string
	// Limit is page size (default DefaultLimit, max MaxLimit).
	Limit int
	// After is an opaque cursor from a previous Page.Next.
	After string
}

// Page is one List result.
type Page struct {
	Records []Record `json:"records"`
	Next    string   `json:"next,omitempty"`
}

// Capability describes what a driver can honestly do.
type Capability string

const (
	CapQuery        Capability = "query"
	CapTransactions Capability = "transactions"
	CapDurable      Capability = "durable"
)

// Store is the primary industry CRUD port (ADR 002).
type Store interface {
	Capabilities() []Capability
	Get(ctx context.Context, tenant, collection, id string) (Record, error)
	Upsert(ctx context.Context, tenant, collection string, rec Record) (Record, error)
	Delete(ctx context.Context, tenant, collection, id string) error
	List(ctx context.Context, tenant, collection string, q Query) (Page, error)
	Close() error
}

// HasCapability reports whether store advertises cap.
func HasCapability(store Store, cap Capability) bool {
	if store == nil {
		return false
	}
	for _, c := range store.Capabilities() {
		if c == cap {
			return true
		}
	}
	return false
}

func normalizeLimit(n int) int {
	if n <= 0 {
		return DefaultLimit
	}
	if n > MaxLimit {
		return MaxLimit
	}
	return n
}

func validateKeys(tenant, collection, id string) error {
	if tenant == "" || collection == "" || id == "" {
		return ErrInvalidInput
	}
	return nil
}

func ensurePayload(raw json.RawMessage) (json.RawMessage, error) {
	if len(raw) == 0 {
		return json.RawMessage(`{}`), nil
	}
	if !json.Valid(raw) {
		return nil, ErrInvalidInput
	}
	return raw, nil
}

func payloadStringField(raw json.RawMessage, key string) (string, bool) {
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", false
	}
	v, ok := obj[key]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

func matchEq(raw json.RawMessage, eq map[string]string) bool {
	if len(eq) == 0 {
		return true
	}
	for k, want := range eq {
		got, ok := payloadStringField(raw, k)
		if !ok || got != want {
			return false
		}
	}
	return true
}
