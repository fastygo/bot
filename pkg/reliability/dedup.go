package reliability

import "sync"

// Deduper remembers recent update_id values and reports duplicates.
// It is transport-neutral: both local and Telegram feeds use it.
type Deduper struct {
	mu    sync.Mutex
	seen  map[int64]struct{}
	order []int64
	cap   int
}

// NewDeduper remembers up to capacity recent update ids (default 4096).
func NewDeduper(capacity int) *Deduper {
	if capacity <= 0 {
		capacity = 4096
	}
	return &Deduper{seen: make(map[int64]struct{}, capacity), cap: capacity}
}

// First reports whether updateID has not been seen before and records it.
// A zero update_id is treated as unique (not recorded) so incomplete
// synthetic updates in tests still run.
func (d *Deduper) First(updateID int64) bool {
	if d == nil || updateID == 0 {
		return true
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if _, ok := d.seen[updateID]; ok {
		return false
	}
	if len(d.order) >= d.cap {
		old := d.order[0]
		d.order = d.order[1:]
		delete(d.seen, old)
	}
	d.seen[updateID] = struct{}{}
	d.order = append(d.order, updateID)
	return true
}
