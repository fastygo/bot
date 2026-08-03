package main

import (
	"context"
	"fmt"

	"github.com/fastygo/bot/pkg/adapter"
	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/syncgate"
)

func main() {
	gate := syncgate.New(syncgate.State{})
	_ = gate.ObserveRemote(syncgate.Tip{Seq: 1, Hash: "demo", Verified: true})

	bot := engine.New(func(ctx context.Context, c *engine.Context) error {
		c.Reply("Synced. Echo: "+c.Text, &botapi.ReplyMarkup{
			InlineKeyboard: [][]botapi.InlineKeyboardButton{
				{{Text: "Save", CallbackData: "save"}},
			},
		})
		return nil
	})

	a := adapter.NewPWA()
	out, err := a.HandleUpdate(context.Background(), bot, gate, botapi.Update{
		Message: &botapi.Message{
			Chat: botapi.Chat{ID: 1, Type: "private"},
			Text: "hello",
			From: &botapi.User{ID: 1, FirstName: "Demo"},
		},
	})
	if err != nil {
		panic(err)
	}
	fmt.Printf("%+v\n", out)
}
