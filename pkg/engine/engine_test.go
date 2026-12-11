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

func TestNewContextCallbackInlineMessage(t *testing.T) {
	c := NewContext(botapi.Update{
		CallbackQuery: &botapi.CallbackQuery{
			ID:              "cb",
			From:            botapi.User{ID: 9, FirstName: "A"},
			Data:            "pick",
			InlineMessageID: "inline-9",
		},
	})
	if c.ChatID != 0 {
		t.Fatalf("chat id should stay unset, got %d", c.ChatID)
	}
	if c.InlineMessageID != "inline-9" || c.Data != "pick" || c.From == nil || c.From.ID != 9 {
		t.Fatalf("%#v", c)
	}

	c.AnswerCallback("ok", false)
	c.EditMessage("next", nil)
	replies := c.Replies()
	if len(replies) != 2 {
		t.Fatalf("replies: %+v", replies)
	}
	if replies[0].Kind != botapi.OutgoingAnswerCallbackKind || replies[0].CallbackQueryID != "cb" {
		t.Fatalf("answer: %+v", replies[0])
	}
	if replies[1].Kind != botapi.OutgoingEditMessageKind || replies[1].InlineMessageID != "inline-9" {
		t.Fatalf("edit: %+v", replies[1])
	}
}

func TestNewContextCallbackChatMessage(t *testing.T) {
	c := NewContext(botapi.Update{
		CallbackQuery: &botapi.CallbackQuery{
			ID:   "cb",
			From: botapi.User{ID: 1},
			Data: "x",
			Message: &botapi.Message{
				MessageID: 4,
				Chat:      botapi.Chat{ID: 88},
			},
		},
	})
	if c.ChatID != 88 {
		t.Fatalf("chat id %d", c.ChatID)
	}
	c.EditMessage("updated", nil)
	replies := c.Replies()
	if len(replies) != 1 || replies[0].ChatID != 88 || replies[0].MessageID != 4 || replies[0].InlineMessageID != "" {
		t.Fatalf("%+v", replies)
	}
}

func TestNewContextCaptionFallback(t *testing.T) {
	c := NewContext(botapi.Update{
		Message: &botapi.Message{
			Chat:    botapi.Chat{ID: 1},
			Caption: "photo caption",
		},
	})
	if c.Text != "photo caption" {
		t.Fatalf("text=%q", c.Text)
	}
}
