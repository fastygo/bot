package telegram

import (
	"context"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/clock"
)

func TestNewPolicyGroupCapFakeClock(t *testing.T) {
	clk := clock.NewFake(time.Time{})
	p := NewPolicyWithClock(clk)
	ctx := context.Background()
	key := "chat:-100123"

	waitImmediate(t, p.Wait, ctx, key)
	for i := 1; i < 20; i++ {
		waitAdvance(t, p.Wait, clk, ctx, key, time.Second)
	}

	done := make(chan error, 1)
	go func() { done <- p.Wait(ctx, key) }()
	select {
	case err := <-done:
		t.Fatalf("21st group message should wait, got %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	clk.Advance(time.Second) // per-chat 1/s
	select {
	case err := <-done:
		t.Fatalf("21st should still wait on 20/min group cap, got %v", err)
	case <-time.After(30 * time.Millisecond):
	}
	clk.Advance(40 * time.Second) // first message was at t0; window ends at t0+60
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("group window did not release")
	}
}

func TestNewPolicyPrivateChatNoGroupCap(t *testing.T) {
	clk := clock.NewFake(time.Time{})
	p := NewPolicyWithClock(clk)
	ctx := context.Background()
	key := "chat:42"

	waitImmediate(t, p.Wait, ctx, key)
	for i := 1; i < 21; i++ {
		waitAdvance(t, p.Wait, clk, ctx, key, time.Second)
	}
}

func TestIsGroupKey(t *testing.T) {
	if !isGroupKey("chat:-100") || !isGroupKey("-5") {
		t.Fatal("negative ids are groups")
	}
	if isGroupKey("chat:1") || isGroupKey("chat:0") || isGroupKey("_") {
		t.Fatal("private / global keys are not groups")
	}
}

type waitFn func(context.Context, string) error

func waitImmediate(t *testing.T, wait waitFn, ctx context.Context, key string) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- wait(ctx, key) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("expected immediate wait")
	}
}

func waitAdvance(t *testing.T, wait waitFn, clk *clock.Fake, ctx context.Context, key string, d time.Duration) {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- wait(ctx, key) }()
	select {
	case err := <-done:
		t.Fatalf("should wait %s, got %v", d, err)
	case <-time.After(30 * time.Millisecond):
	}
	clk.Advance(d)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatalf("did not wake after advancing %s", d)
	}
}
