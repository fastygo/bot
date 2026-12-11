// Package syncgate refuses to start a bot session until remote tip is applied.
package syncgate

import (
	"errors"
	"fmt"
	"sync"
)

var (
	ErrNotSynced     = errors.New("syncgate: remote tip not synced")
	ErrRollback      = errors.New("syncgate: remote seq rollback rejected")
	ErrSessionDenied = errors.New("syncgate: session start denied")
)

// Tip is the signed remote head metadata (ciphertext identity only).
type Tip struct {
	Seq      uint64
	Hash     string
	Verified bool
}

// State tracks local applied tip.
type State struct {
	LocalSeq  uint64
	LocalHash string
	Synced    bool
}

// Gate enforces "no session until synced". A nil *Gate is treated by adapters
// as "no gate" (sessions allowed). Methods are safe for concurrent use.
type Gate struct {
	mu    sync.RWMutex
	state State
}

// New returns a gate for the local state.
func New(local State) *Gate {
	return &Gate{state: local}
}

// State returns a snapshot of the gate state.
func (g *Gate) State() State {
	if g == nil {
		return State{}
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.state
}

// ObserveRemote records a verified remote tip and updates sync flag.
func (g *Gate) ObserveRemote(tip Tip) error {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !tip.Verified {
		g.state.Synced = false
		return fmt.Errorf("%w: tip not verified", ErrNotSynced)
	}
	if tip.Seq < g.state.LocalSeq {
		g.state.Synced = false
		return fmt.Errorf("%w: remote=%d local=%d", ErrRollback, tip.Seq, g.state.LocalSeq)
	}
	if tip.Seq == g.state.LocalSeq && tip.Hash != "" && g.state.LocalHash != "" && tip.Hash != g.state.LocalHash {
		g.state.Synced = false
		return fmt.Errorf("%w: hash mismatch at seq %d", ErrNotSynced, tip.Seq)
	}
	g.state.LocalSeq = tip.Seq
	g.state.LocalHash = tip.Hash
	g.state.Synced = true
	return nil
}

// MarkDirty forces resync before the next session.
func (g *Gate) MarkDirty() {
	if g == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	g.state.Synced = false
}

// EnsureSynced must pass before starting a session / handling live turns.
func (g *Gate) EnsureSynced() error {
	if g == nil {
		return nil
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	if !g.state.Synced {
		return ErrSessionDenied
	}
	return nil
}

// CanStartSession is the boolean form of EnsureSynced.
func (g *Gate) CanStartSession() bool {
	return g.EnsureSynced() == nil
}
