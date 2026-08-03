package syncgate

import "testing"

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
