// Command minimal runs one update through an engine.Bot in-process, with no
// network and no Telegram, and prints the Bot API methods the bot returns.
//
//	go run ./examples/minimal
package main

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/fastygo/bot/pkg/adapter"
	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
)

func main() {
	bot := engine.New(func(ctx context.Context, c *engine.Context) error {
		c.Reply("Echo: "+c.Text, &botapi.InlineKeyboardMarkup{
			InlineKeyboard: [][]botapi.InlineKeyboardButton{
				{{Text: "Save", CallbackData: "save"}},
			},
		})
		return nil
	})

	// nil gate: embedding apps without blind sync run immediately.
	a := adapter.New(adapter.PWA)
	out, err := a.HandleUpdate(context.Background(), bot, nil, botapi.Update{
		Message: &botapi.Message{
			Chat: botapi.Chat{ID: 1, Type: botapi.ChatTypePrivate},
			Text: "hello",
			From: &botapi.User{ID: 1, FirstName: "Demo"},
			Date: 1700000000,
		},
	})
	if err != nil {
		panic(err)
	}
	for _, m := range out {
		body, err := json.Marshal(m)
		if err != nil {
			panic(err)
		}
		fmt.Printf("%s %s\n", m.MethodName(), body)
	}
}
