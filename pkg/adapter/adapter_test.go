package adapter

import (
	"context"
	"testing"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/syncgate"
)

func TestNilGateAllows(t *testing.T) {
	a := New(PWA)
	bot := engine.New(func(ctx context.Context, c *engine.Context) error {
		c.Reply("ok", nil)
		return nil
	})
	out, err := a.HandleUpdate(context.Background(), bot, nil, botapi.Update{
		Message: &botapi.Message{Chat: botapi.Chat{ID: 1}, Text: "hi"},
	})
	if err != nil || len(out) != 1 {
		t.Fatalf("nil gate should allow: %v %v", out, err)
	}
}

func TestBlocksUntilSynced(t *testing.T) {
	a := New(PWA)
	g := syncgate.New(syncgate.State{})
	bot := engine.New(func(ctx context.Context, c *engine.Context) error {
		c.Reply("ok", nil)
		return nil
	})
	_, err := a.HandleUpdate(context.Background(), bot, g, botapi.Update{
		Message: &botapi.Message{Chat: botapi.Chat{ID: 1}, Text: "hi"},
	})
	if err == nil {
		t.Fatal("expected session denied")
	}
	_ = g.ObserveRemote(syncgate.Tip{Seq: 1, Hash: "x", Verified: true})
	out, err := a.HandleUpdate(context.Background(), bot, g, botapi.Update{
		Message: &botapi.Message{Chat: botapi.Chat{ID: 1}, Text: "hi"},
	})
	if err != nil || len(out) != 1 {
		t.Fatalf("got %v %v", out, err)
	}
}
