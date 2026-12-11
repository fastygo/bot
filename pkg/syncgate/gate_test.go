package syncgate

import (
	"sync"
	"testing"
)

func TestGate_NoSessionUntilSynced(t *testing.T) {
	g := New(State{})
	if g.CanStartSession() {
		t.Fatal("expected blocked before sync")
	}
	if err := g.ObserveRemote(Tip{Seq: 1, Hash: "a", Verified: true}); err != nil {
		t.Fatal(err)
	}
	if !g.CanStartSession() {
		t.Fatal("expected allow after sync")
	}
}

func TestGate_RejectRollback(t *testing.T) {
	g := New(State{LocalSeq: 3, LocalHash: "c", Synced: true})
	err := g.ObserveRemote(Tip{Seq: 2, Hash: "b", Verified: true})
	if err == nil {
		t.Fatal("expected rollback error")
	}
	if g.CanStartSession() {
		t.Fatal("expected blocked after failed observe")
	}
}

func TestGate_NilIsOptional(t *testing.T) {
	var g *Gate
	if err := g.EnsureSynced(); err != nil {
		t.Fatalf("nil gate: %v", err)
	}
	if !g.CanStartSession() {
		t.Fatal("nil gate should allow")
	}
}

func TestGateRace(t *testing.T) {
	g := New(State{})
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_ = g.ObserveRemote(Tip{Seq: uint64(i % 4), Hash: "h", Verified: true})
			_ = g.EnsureSynced()
			_ = g.State()
			g.MarkDirty()
			_ = g.CanStartSession()
			_ = g.ObserveRemote(Tip{Seq: 10, Hash: "z", Verified: true})
		}(i)
	}
	wg.Wait()
}
