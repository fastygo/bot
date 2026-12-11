package telegram

import (
	"sync"
	"time"

	"github.com/fastygo/bot/pkg/clock"
)

// DedupStore records processed update_id values with a TTL.
type DedupStore interface {
	// Seen reports whether updateID was already recorded and records it when new.
	Seen(updateID int64, now time.Time) bool
}

// MemoryDedup is an in-process TTL map. Safe for concurrent use.
type MemoryDedup struct {
	mu      sync.Mutex
	ttl     time.Duration
	seen    map[int64]time.Time
	lastGC  time.Time
	gcEvery time.Duration
}

func NewMemoryDedup(ttl time.Duration) *MemoryDedup {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &MemoryDedup{
		ttl:     ttl,
		seen:    make(map[int64]time.Time),
		gcEvery: time.Minute,
	}
}

func (d *MemoryDedup) Seen(updateID int64, now time.Time) bool {
	if d == nil {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.lastGC.IsZero() || now.Sub(d.lastGC) >= d.gcEvery {
		d.gc(now)
		d.lastGC = now
	}
	exp, ok := d.seen[updateID]
	if ok && exp.After(now) {
		return true
	}
	d.seen[updateID] = now.Add(d.ttl)
	return false
}

func (d *MemoryDedup) gc(now time.Time) {
	for id, exp := range d.seen {
		if !exp.After(now) {
			delete(d.seen, id)
		}
	}
}

func (d *MemoryDedup) Len() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.seen)
}

// clockDedup is unused helper documenting Clock independence of the store.
var _ = clock.Real
