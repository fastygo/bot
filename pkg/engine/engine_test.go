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

func TestNewContext_InlineCallbackHasNoChatID(t *testing.T) {
	c := NewContext(botapi.Update{
		CallbackQuery: &botapi.CallbackQuery{
			ID:              "cb",
			From:            botapi.User{ID: 9, FirstName: "Ada"},
			Data:            "pick",
			InlineMessageID: "inline-1",
		},
	})
	if c.ChatID != 0 {
		t.Fatalf("ChatID = %d, want 0 for inline callback", c.ChatID)
	}
	if c.InlineMessageID != "inline-1" || c.Data != "pick" || c.From == nil || c.From.ID != 9 {
		t.Fatalf("unexpected context: %+v", c)
	}

	c.EditText("updated", nil)
	c.AnswerCallback("ok", false)
	got := c.Replies()
	if len(got) != 2 {
		t.Fatalf("replies = %+v", got)
	}
	if got[0].Kind != botapi.OutgoingEditMessageKind || got[0].InlineMessageID != "inline-1" || got[0].ChatID != 0 {
		t.Fatalf("edit = %+v", got[0])
	}
	if got[1].Kind != botapi.OutgoingAnswerCallbackKind || got[1].CallbackQueryID != "cb" {
		t.Fatalf("answer = %+v", got[1])
	}
}

func TestNewContext_InlineQueryAndChosenResult(t *testing.T) {
	c := NewContext(botapi.Update{
		InlineQuery: &botapi.InlineQuery{
			ID:    "iq",
			From:  botapi.User{ID: 3, FirstName: "Lin"},
			Query: "cats",
		},
	})
	if c.InlineQueryID != "iq" || c.Text != "cats" || c.From.ID != 3 {
		t.Fatalf("inline query context: %+v", c)
	}
	c.AnswerInline([]botapi.InlineQueryResult{botapi.InlineArticle("1", "Cat", "A cat")})
	if got := c.Replies(); len(got) != 1 || got[0].InlineQueryID != "iq" {
		t.Fatalf("answer inline: %+v", c.Replies())
	}

	chosen := NewContext(botapi.Update{
		ChosenInlineResult: &botapi.ChosenInlineResult{
			ResultID:        "1",
			From:            botapi.User{ID: 3, FirstName: "Lin"},
			InlineMessageID: "im-9",
			Query:           "cats",
		},
	})
	if chosen.InlineMessageID != "im-9" || chosen.Text != "cats" {
		t.Fatalf("chosen: %+v", chosen)
	}
}

func TestNewContext_MyChatMember(t *testing.T) {
	c := NewContext(botapi.Update{
		MyChatMember: &botapi.ChatMemberUpdated{
			Chat:      botapi.Chat{ID: 5, Type: "private"},
			From:      botapi.User{ID: 8, FirstName: "A"},
			NewStatus: "kicked",
		},
	})
	if c.ChatID != 5 || c.From == nil || c.From.ID != 8 {
		t.Fatalf("%+v", c)
	}
}

func TestReplyHTMLAndCaptionFallback(t *testing.T) {
	b := New(func(_ context.Context, c *Context) error {
		c.ReplyHTML("<b>"+botapi.EscapeHTML(c.Text)+"</b>", nil)
		return nil
	})
	out, err := b.Handle(context.Background(), botapi.Update{
		Message: &botapi.Message{
			Chat:    botapi.Chat{ID: 1},
			Caption: "x<y",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || out[0].ParseMode != botapi.ParseModeHTML || out[0].Text != "<b>x&lt;y</b>" {
		t.Fatalf("unexpected: %+v", out)
	}
}
