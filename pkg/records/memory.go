package records

import (
	"context"
	"sort"
	"sync"
	"time"
)

// Memory is an in-process RecordStore for tests and demos.
type Memory struct {
	mu   sync.Mutex
	data map[string]map[string]map[string]Record // tenant → collection → id
}

// NewMemory returns an empty memory store.
func NewMemory() *Memory {
	return &Memory{data: make(map[string]map[string]map[string]Record)}
}

// Capabilities implements Store.
func (m *Memory) Capabilities() []Capability {
	return []Capability{CapQuery}
}

// Close implements Store.
func (m *Memory) Close() error { return nil }

// Get implements Store.
func (m *Memory) Get(_ context.Context, tenant, collection, id string) (Record, error) {
	if err := validateKeys(tenant, collection, id); err != nil {
		return Record{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.data[tenant][collection][id]
	if !ok {
		return Record{}, ErrNotFound
	}
	return cloneRecord(rec), nil
}

// Upsert implements Store.
func (m *Memory) Upsert(_ context.Context, tenant, collection string, rec Record) (Record, error) {
	if tenant == "" || collection == "" {
		return Record{}, ErrInvalidInput
	}
	payload, err := ensurePayload(rec.Payload)
	if err != nil {
		return Record{}, err
	}
	now := time.Now().UTC()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data[tenant] == nil {
		m.data[tenant] = make(map[string]map[string]Record)
	}
	if m.data[tenant][collection] == nil {
		m.data[tenant][collection] = make(map[string]Record)
	}
	id := rec.ID
	if id == "" {
		id = newID()
	}
	existing, ok := m.data[tenant][collection][id]
	out := Record{
		ID:        id,
		Payload:   append([]byte(nil), payload...),
		CreatedAt: now,
		UpdatedAt: now,
	}
	if ok {
		out.CreatedAt = existing.CreatedAt
	}
	m.data[tenant][collection][id] = out
	return cloneRecord(out), nil
}

// Delete implements Store.
func (m *Memory) Delete(_ context.Context, tenant, collection, id string) error {
	if err := validateKeys(tenant, collection, id); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	col := m.data[tenant][collection]
	if col == nil {
		return ErrNotFound
	}
	if _, ok := col[id]; !ok {
		return ErrNotFound
	}
	delete(col, id)
	return nil
}

// List implements Store.
func (m *Memory) List(_ context.Context, tenant, collection string, q Query) (Page, error) {
	if tenant == "" || collection == "" {
		return Page{}, ErrInvalidInput
	}
	limit := normalizeLimit(q.Limit)
	m.mu.Lock()
	defer m.mu.Unlock()
	col := m.data[tenant][collection]
	all := make([]Record, 0, len(col))
	for _, rec := range col {
		if !matchEq(rec.Payload, q.Eq) {
			continue
		}
		all = append(all, cloneRecord(rec))
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].UpdatedAt.Equal(all[j].UpdatedAt) {
			return all[i].ID > all[j].ID
		}
		return all[i].UpdatedAt.After(all[j].UpdatedAt)
	})
	start := 0
	if q.After != "" {
		for i, rec := range all {
			if rec.ID == q.After {
				start = i + 1
				break
			}
		}
	}
	if start > len(all) {
		start = len(all)
	}
	end := start + limit
	if end > len(all) {
		end = len(all)
	}
	page := Page{Records: all[start:end]}
	if end < len(all) && len(page.Records) > 0 {
		page.Next = page.Records[len(page.Records)-1].ID
	}
	return page, nil
}

func cloneRecord(rec Record) Record {
	out := rec
	if rec.Payload != nil {
		out.Payload = append([]byte(nil), rec.Payload...)
	}
	return out
}
