package local_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/identity"
	"github.com/fastygo/bot/pkg/local"
	"github.com/fastygo/bot/pkg/telegram"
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

func TestGoTelegramBotUploadsToLocalHub(t *testing.T) {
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
		t.Fatal(err)
	}
	msg, err := b.SendPhoto(ctx, &tgbot.SendPhotoParams{
		ChatID: ident.ChatID,
		Photo: &models.InputFileUpload{
			Filename: "hi.png",
			Data:     bytes.NewReader([]byte("PNGDATA")),
		},
		Caption: "from gotg",
	})
	if err != nil {
		t.Fatal(err)
	}
	if msg.Caption != "from gotg" || len(msg.Photo) == 0 || msg.Photo[0].FileID == "" {
		t.Fatalf("sendPhoto %+v", msg)
	}

	file, err := b.GetFile(ctx, &tgbot.GetFileParams{FileID: msg.Photo[0].FileID})
	if err != nil {
		t.Fatal(err)
	}
	if file.FilePath == "" {
		t.Fatalf("getFile %+v", file)
	}
	dres, err := http.Get(srv.URL + "/file/bot" + token + "/" + file.FilePath)
	if err != nil {
		t.Fatal(err)
	}
	defer dres.Body.Close()
	got, _ := io.ReadAll(dres.Body)
	if dres.StatusCode != 200 || string(got) != "PNGDATA" {
		t.Fatalf("download %d %q", dres.StatusCode, got)
	}

	api, err := telegram.NewAPI(token, telegram.WithServerURL(srv.URL))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := api.Do(ctx, &botapi.SendDocument{
		ChatID:   botapi.NewChatID(ident.ChatID),
		Document: botapi.FileBytes("note.txt", []byte("NOTE")),
	})
	if err != nil {
		t.Fatal(err)
	}
	var doc botapi.Message
	if err := json.Unmarshal(raw, &doc); err != nil || doc.Document == nil || doc.Document.FileID == "" {
		t.Fatalf("telegram.API upload %v %+v", err, doc)
	}
}
