package local_test

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/identity"
	"github.com/fastygo/bot/pkg/local"
	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// TestGoTelegramBotTalksToLocalHub proves github.com/go-telegram/bot can
// target pkg/local via WithServerURL using a <digits>:<secret> token.
func TestGoTelegramBotTalksToLocalHub(t *testing.T) {
	const token = "123456:AA-local-gotg-secret"
	hub := local.NewHub(local.WithBot(local.BotInfo{
		Token:     token,
		Username:  "gotgbot",
		FirstName: "GoTgBot",
	}))
	ident, err := hub.RegisterUser("Ada", "", "ada")
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(hub.BotAPI())
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	b, err := tgbot.New(token, tgbot.WithServerURL(srv.URL))
	if err != nil {
		t.Fatalf("go-telegram/bot New (getMe) against pkg/local: %v", err)
	}
	me, err := b.GetMe(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !me.IsBot || me.Username != "gotgbot" {
		t.Fatalf("getMe %+v", me)
	}

	msg, err := b.SendMessage(ctx, &tgbot.SendMessageParams{
		ChatID: ident.ChatID,
		Text:   "hello from go-telegram/bot",
		ReplyMarkup: &models.InlineKeyboardMarkup{
			InlineKeyboard: [][]models.InlineKeyboardButton{
				{{Text: "OK", CallbackData: "ok"}},
			},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Text != "hello from go-telegram/bot" || msg.ID == 0 {
		t.Fatalf("sendMessage %+v", msg)
	}
	if msg.Date == 0 {
		t.Fatal("date must be unix seconds, not zero")
	}

	got, err := b.GetWebhookInfo(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got.URL != "" {
		t.Fatalf("webhook url %q", got.URL)
	}

	src := &local.Source{Hub: hub, Token: token, Timeout: 2}
	_, _ = hub.UserMessage(token, ident, "from user")
	updates, err := src.Updates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) == 0 || updates[0].Message == nil {
		t.Fatalf("expected user update, got %+v", updates)
	}
	if !identity.IsLocalID(ident.ChatID) {
		t.Fatalf("local chat id %d", ident.ChatID)
	}
}
