package engine

import (
	"context"
	"regexp"
	"testing"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/commands"
)

func TestBot_Reply(t *testing.T) {
	b := New(func(ctx context.Context, c *Context) error {
		c.Reply("hello", &botapi.InlineKeyboardMarkup{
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
			Date:      1700000000,
			Chat:      botapi.Chat{ID: 42, Type: "private"},
			From:      &botapi.User{ID: 7, FirstName: "Ann"},
			Text:      "/start",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 {
		t.Fatalf("unexpected replies: %+v", out)
	}
	sm, ok := out[0].(*botapi.SendMessage)
	if !ok || sm.Text != "hello" || sm.ChatID.Int64() != 42 {
		t.Fatalf("unexpected method: %#v", out[0])
	}
}

func TestRouter(t *testing.T) {
	reg := commands.DefaultCatalog()
	r := NewRouter(reg)
	var saw string
	r.Command("start", func(_ context.Context, c *Context) error {
		saw = "start:" + CommandPayload(c.Text)
		c.Reply("welcome", nil)
		return nil
	})
	r.Callback("ok", func(_ context.Context, c *Context) error {
		saw = "cb:" + c.Data
		c.AnswerCallback("ok", false)
		return nil
	})
	r.Regex(regexp.MustCompile(`^ping$`), func(_ context.Context, c *Context) error {
		saw = "re"
		c.Reply("pong", nil)
		return nil
	})
	r.Text(func(_ context.Context, c *Context) error {
		saw = "text:" + c.Text
		c.Reply("echo "+c.Text, nil)
		return nil
	})
	r.InlineQuery(func(_ context.Context, c *Context) error {
		saw = "iq:" + c.Query
		return nil
	})
	r.Fallback(func(_ context.Context, c *Context) error {
		saw = "fb"
		return nil
	})
	bot := r.Bot()

	_, err := bot.Handle(context.Background(), botapi.Update{
		Message: &botapi.Message{Chat: botapi.Chat{ID: 1}, Text: "/start@bot token-1"},
	})
	if err != nil || saw != "start:token-1" {
		t.Fatalf("command %q %v", saw, err)
	}

	_, err = bot.Handle(context.Background(), botapi.Update{
		CallbackQuery: &botapi.CallbackQuery{ID: "c1", Data: "ok:1", From: botapi.User{ID: 1}},
	})
	if err != nil || saw != "cb:ok:1" {
		t.Fatalf("callback %q %v", saw, err)
	}

	_, err = bot.Handle(context.Background(), botapi.Update{
		Message: &botapi.Message{Chat: botapi.Chat{ID: 1}, Text: "ping"},
	})
	if err != nil || saw != "re" {
		t.Fatalf("regex %q %v", saw, err)
	}

	_, err = bot.Handle(context.Background(), botapi.Update{
		Message: &botapi.Message{Chat: botapi.Chat{ID: 1}, Text: "hello"},
	})
	if err != nil || saw != "text:hello" {
		t.Fatalf("text %q %v", saw, err)
	}

	_, err = bot.Handle(context.Background(), botapi.Update{
		InlineQuery: &botapi.InlineQuery{ID: "q", From: botapi.User{ID: 1}, Query: "x"},
	})
	if err != nil || saw != "iq:x" {
		t.Fatalf("inline %q %v", saw, err)
	}

	_, err = bot.Handle(context.Background(), botapi.Update{
		MyChatMember: &botapi.ChatMemberUpdated{},
	})
	if err != nil || saw != "fb" {
		t.Fatalf("fallback %q %v", saw, err)
	}
}

func TestRouterMiddleware(t *testing.T) {
	r := NewRouter(nil)
	var order []string
	r.Use(func(next Handler) Handler {
		return func(ctx context.Context, c *Context) error {
			order = append(order, "mw")
			return next(ctx, c)
		}
	})
	r.Command("help", func(_ context.Context, c *Context) error {
		order = append(order, "h")
		return nil
	})
	_, err := r.Bot().Handle(context.Background(), botapi.Update{
		Message: &botapi.Message{Text: "/help"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(order) != 2 || order[0] != "mw" || order[1] != "h" {
		t.Fatalf("%v", order)
	}
}

func TestParseCommand(t *testing.T) {
	cmd, payload, mention := ParseCommand("/start@example_bot payload here")
	if cmd != "start" || payload != "payload here" || mention != "example_bot" {
		t.Fatalf("%q %q %q", cmd, payload, mention)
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
	got := c.Methods()
	if len(got) != 2 {
		t.Fatalf("replies = %+v", got)
	}
	edit, ok := got[0].(*botapi.EditMessageText)
	if !ok || edit.InlineMessageID != "inline-1" || edit.ChatID.Int64() != 0 {
		t.Fatalf("edit = %+v", got[0])
	}
	ans, ok := got[1].(*botapi.AnswerCallbackQuery)
	if !ok || ans.CallbackQueryID != "cb" {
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
	c.AnswerInline([]botapi.InlineQueryResult{botapi.InlineQueryResultArticle{
		Type:                "article",
		ID:                  "1",
		Title:               "Cat",
		InputMessageContent: botapi.InputTextMessageContent{MessageText: "A cat"},
	}})
	got := c.Methods()
	if len(got) != 1 {
		t.Fatalf("answer inline: %+v", got)
	}
	aq, ok := got[0].(*botapi.AnswerInlineQuery)
	if !ok || aq.InlineQueryID != "iq" {
		t.Fatalf("answer inline: %+v", got)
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
			Chat:          botapi.Chat{ID: 5, Type: "private"},
			From:          botapi.User{ID: 8, FirstName: "A"},
			NewChatMember: botapi.ChatMember{Status: "kicked"},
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
	sm, ok := out[0].(*botapi.SendMessage)
	if !ok || sm.ParseMode != botapi.ParseModeHTML || sm.Text != "<b>x&lt;y</b>" {
		t.Fatalf("unexpected: %+v", out)
	}
}

func TestStartPayload(t *testing.T) {
	cases := []struct {
		text    string
		payload string
		ok      bool
	}{
		{"/start ab_c", "ab_c", true},
		{"/start@MyBot tok", "tok", true},
		{"/start", "", true},
		{"/help x", "", false},
		{"hello", "", false},
	}
	for _, tc := range cases {
		p, ok := StartPayload(tc.text)
		if p != tc.payload || ok != tc.ok {
			t.Fatalf("%q: got %q %v", tc.text, p, ok)
		}
	}
}
