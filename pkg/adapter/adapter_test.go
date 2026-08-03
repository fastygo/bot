package adapter

import (
	"context"
	"testing"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/syncgate"
)

func TestPWA_BlocksUntilSynced(t *testing.T) {
	a := NewPWA()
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
