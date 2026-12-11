package runtime

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/fastygo/bot/pkg/adapter"
	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
)

type mem struct {
	updates []botapi.Update
	sent    []botapi.Method
}

func (m *mem) Updates(ctx context.Context) ([]botapi.Update, error) {
	u := m.updates
	m.updates = nil
	if u == nil {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return u, nil
}

func (m *mem) Do(_ context.Context, method botapi.Method) (json.RawMessage, error) {
	m.sent = append(m.sent, method)
	return []byte("true"), nil
}

func TestRuntimeHandle(t *testing.T) {
	src := &mem{updates: []botapi.Update{{
		UpdateID: 1,
		Message:  &botapi.Message{Chat: botapi.Chat{ID: 3}, Text: "hi", Date: 1},
	}}}
	bot := engine.New(func(_ context.Context, c *engine.Context) error {
		c.Reply("ok", nil)
		return nil
	})
	rt := New(Config{Bot: bot, Source: src, Sender: src, Adapter: adapter.New(adapter.Local)})
	if err := rt.Handle(context.Background(), src.updates[0]); err != nil {
		t.Fatal(err)
	}
	if len(src.sent) != 1 || src.sent[0].MethodName() != "sendMessage" {
		t.Fatalf("%+v", src.sent)
	}
}

func TestRuntimeDedupHook(t *testing.T) {
	n := 0
	dedup := 0
	bot := engine.New(func(context.Context, *engine.Context) error {
		n++
		return nil
	})
	rt := New(Config{
		Bot:     bot,
		Sender:  &mem{},
		Adapter: adapter.New(adapter.Local),
		OnDedup: func(botapi.Update) { dedup++ },
	})
	u := botapi.Update{UpdateID: 4, Message: &botapi.Message{Chat: botapi.Chat{ID: 1}, Text: "x", Date: 1}}
	if err := rt.Handle(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if err := rt.Handle(context.Background(), u); err != nil {
		t.Fatal(err)
	}
	if n != 1 || dedup != 1 {
		t.Fatalf("n=%d dedup=%d", n, dedup)
	}
}
