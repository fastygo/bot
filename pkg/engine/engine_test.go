package engine

import (
	"context"
	"testing"

	"github.com/fastygo/bot/pkg/botapi"
)

func TestBot_Reply(t *testing.T) {
	b := New(func(ctx context.Context, c *Context) error {
		c.Reply("hello", &botapi.ReplyMarkup{
			InlineKeyboard: [][]botapi.InlineKeyboardButton{
				{{Text: "OK", CallbackData: "ok"}},
			},
		})
		return nil
	})

	out, err := b.Handle(context.Background(), botapi.Update{
		UpdateID: 1,
		Message: &botapi.Message{
			MessageID: 1,
			Chat:      botapi.Chat{ID: 42, Type: "private"},
			From:      &botapi.User{ID: 7, FirstName: "Ann"},
			Text:      "/start",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].Text != "hello" || out[0].ChatID != 42 {
		t.Fatalf("unexpected replies: %+v", out)
	}
}
