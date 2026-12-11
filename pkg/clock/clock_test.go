package clock

import (
	"context"
	"testing"
	"time"
)

func TestFakeSleepAndAdvance(t *testing.T) {
	f := NewFake(time.Unix(1000, 0))
	if f.Now().Unix() != 1000 {
		t.Fatalf("now = %s", f.Now())
	}
	done := make(chan error, 1)
	go func() {
		done <- f.Sleep(context.Background(), time.Second)
	}()
	select {
	case <-done:
		t.Fatal("sleep returned before Advance")
	case <-time.After(20 * time.Millisecond):
	}
	f.Advance(time.Second)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("sleep did not wake")
	}
}

func TestFakeSleepCanceled(t *testing.T) {
	f := NewFake(time.Time{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := f.Sleep(ctx, time.Hour); err == nil {
		t.Fatal("expected canceled sleep")
	}
}

func TestRealSleepZero(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Real().Sleep(ctx, 0); err == nil {
		t.Fatal("expected ctx err")
	}
}
