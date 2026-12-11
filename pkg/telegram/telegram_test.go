package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/syncgate"
	"github.com/go-telegram/bot/models"
)

func TestMapUpdateNil(t *testing.T) {
	got := MapUpdate(nil)
	if got.UpdateID != 0 || got.Message != nil || got.CallbackQuery != nil {
		t.Fatalf("expected empty update, got %#v", got)
	}
}

func TestMapUpdateMessage(t *testing.T) {
	update := &models.Update{
		ID: 42,
		Message: &models.Message{
			ID:   7,
			Date: 1_700_000_000,
			Chat: models.Chat{ID: 99, Type: models.ChatTypePrivate, Title: "ignored"},
			From: &models.User{ID: 11, FirstName: "Ada", Username: "ada"},
			Text: "hello",
		},
	}

	got := MapUpdate(update)
	if got.UpdateID != 42 || got.Message == nil {
		t.Fatalf("unexpected update: %#v", got)
	}
	if got.Message.MessageID != 7 || got.Message.Chat.ID != 99 || got.Message.Text != "hello" {
		t.Fatalf("unexpected message: %#v", got.Message)
	}
	if got.Message.From == nil || got.Message.From.Username != "ada" {
		t.Fatalf("unexpected sender: %#v", got.Message.From)
	}
	if !got.Message.Date.Equal(time.Unix(1_700_000_000, 0)) {
		t.Fatalf("unexpected date: %s", got.Message.Date)
	}
}

func TestMapUpdateMessageMedia(t *testing.T) {
	update := &models.Update{
		ID: 50,
		Message: &models.Message{
			ID:      9,
			Date:    1_700_000_010,
			Chat:    models.Chat{ID: 3, Type: models.ChatTypePrivate},
			Caption: "a cat",
			Photo: []models.PhotoSize{
				{FileID: "p-small", FileUniqueID: "u1", Width: 10, Height: 10, FileSize: 12},
				{FileID: "p-large", FileUniqueID: "u2", Width: 100, Height: 80, FileSize: 200},
			},
			Document: &models.Document{FileID: "doc-1", FileName: "a.pdf", MimeType: "application/pdf", FileSize: 44},
			Video:    &models.Video{FileID: "vid-1", Width: 320, Height: 240, Duration: 5, MimeType: "video/mp4", FileSize: 99},
			Audio:    &models.Audio{FileID: "aud-1", Duration: 3, Title: "song", FileSize: 11},
			Voice:    &models.Voice{FileID: "voi-1", Duration: 2, MimeType: "audio/ogg", FileSize: 8},
		},
	}

	got := MapUpdate(update)
	if got.Message == nil {
		t.Fatal("expected message")
	}
	if got.Message.Caption != "a cat" {
		t.Fatalf("caption: %q", got.Message.Caption)
	}
	if len(got.Message.Photo) != 2 || got.Message.Photo[1].FileID != "p-large" || got.Message.Photo[1].FileSize != 200 {
		t.Fatalf("photo: %#v", got.Message.Photo)
	}
	if got.Message.Document == nil || got.Message.Document.FileName != "a.pdf" {
		t.Fatalf("document: %#v", got.Message.Document)
	}
	if got.Message.Video == nil || got.Message.Video.Duration != 5 {
		t.Fatalf("video: %#v", got.Message.Video)
	}
	if got.Message.Audio == nil || got.Message.Audio.Title != "song" {
		t.Fatalf("audio: %#v", got.Message.Audio)
	}
	if got.Message.Voice == nil || got.Message.Voice.FileID != "voi-1" {
		t.Fatalf("voice: %#v", got.Message.Voice)
	}
}

func TestMapUpdateCallbackQuery(t *testing.T) {
	update := &models.Update{
		ID: 43,
		CallbackQuery: &models.CallbackQuery{
			ID:   "callback-id",
			From: models.User{ID: 12, FirstName: "Grace"},
			Data: "settings",
			Message: models.MaybeInaccessibleMessage{
				Message: &models.Message{
					ID:   8,
					Date: 1_700_000_001,
					Chat: models.Chat{ID: 100, Type: models.ChatTypePrivate},
				},
			},
		},
	}

	got := MapUpdate(update)
	if got.CallbackQuery == nil {
		t.Fatal("expected callback query")
	}
	if got.CallbackQuery.ID != "callback-id" || got.CallbackQuery.Data != "settings" {
		t.Fatalf("unexpected callback: %#v", got.CallbackQuery)
	}
	if got.CallbackQuery.From.ID != 12 || got.CallbackQuery.Message == nil || got.CallbackQuery.Message.Chat.ID != 100 {
		t.Fatalf("unexpected callback mapping: %#v", got.CallbackQuery)
	}
}

func TestMapUpdateCallbackQueryInlineMessage(t *testing.T) {
	got := MapUpdate(&models.Update{
		ID: 44,
		CallbackQuery: &models.CallbackQuery{
			ID:              "inline-cb",
			From:            models.User{ID: 5, FirstName: "Lin"},
			Data:            "pick",
			InlineMessageID: "AQAD-inline-1",
		},
	})
	if got.CallbackQuery == nil {
		t.Fatal("expected callback query")
	}
	if got.CallbackQuery.Message != nil {
		t.Fatalf("expected no chat message, got %#v", got.CallbackQuery.Message)
	}
	if got.CallbackQuery.InlineMessageID != "AQAD-inline-1" {
		t.Fatalf("inline_message_id: %#v", got.CallbackQuery)
	}
}

func TestMapUpdateCallbackQueryInaccessibleMessage(t *testing.T) {
	got := MapUpdate(&models.Update{
		CallbackQuery: &models.CallbackQuery{
			ID:   "gone",
			From: models.User{ID: 1},
			Data: "x",
			Message: models.MaybeInaccessibleMessage{
				InaccessibleMessage: &models.InaccessibleMessage{
					Chat:      models.Chat{ID: 77, Type: models.ChatTypePrivate},
					MessageID: 15,
				},
			},
		},
	})
	if got.CallbackQuery == nil || got.CallbackQuery.Message == nil {
		t.Fatal("expected mapped inaccessible message")
	}
	if got.CallbackQuery.Message.Chat.ID != 77 || got.CallbackQuery.Message.MessageID != 15 {
		t.Fatalf("unexpected inaccessible mapping: %#v", got.CallbackQuery.Message)
	}
}

func TestMapReplyMarkupInlineAndWebApp(t *testing.T) {
	got := mapReplyMarkup(&botapi.ReplyMarkup{
		InlineKeyboard: [][]botapi.InlineKeyboardButton{
			{
				{Text: "A", CallbackData: "a"},
				{Text: "App", WebApp: &botapi.WebAppInfo{URL: "https://example"}},
			},
		},
	})
	mk, ok := got.(*models.InlineKeyboardMarkup)
	if !ok || len(mk.InlineKeyboard) != 1 || len(mk.InlineKeyboard[0]) != 2 {
		t.Fatalf("markup: %#v", got)
	}
	if mk.InlineKeyboard[0][1].WebApp == nil || mk.InlineKeyboard[0][1].WebApp.URL != "https://example" {
		t.Fatalf("web app: %#v", mk.InlineKeyboard[0][1])
	}
}

func TestTransportBlocksBeforeHandlingUntilSynced(t *testing.T) {
	handled := false
	engineBot := engine.New(func(_ context.Context, _ *engine.Context) error {
		handled = true
		return nil
	})
	transport := New(syncgate.New(syncgate.State{}), engineBot)

	err := transport.Process(context.Background(), nil, &models.Update{
		Message: &models.Message{Chat: models.Chat{ID: 1, Type: models.ChatTypePrivate}, Text: "hello"},
	})
	if err == nil {
		t.Fatal("expected unsynced transport to reject the update")
	}
	if handled {
		t.Fatal("engine handled update before synchronization")
	}
}

func TestTransportHandlerRecoversFromPanic(t *testing.T) {
	engineBot := engine.New(func(_ context.Context, _ *engine.Context) error {
		panic("boom")
	})
	gate := syncgate.New(syncgate.State{})
	if err := gate.ObserveRemote(syncgate.Tip{Seq: 1, Hash: "x", Verified: true}); err != nil {
		t.Fatal(err)
	}
	transport := New(gate, engineBot)
	transport.handler(context.Background(), nil, &models.Update{ID: 9, Message: &models.Message{Text: "hi"}})
}

func TestWebhookHandlerSecretAndJSON(t *testing.T) {
	gate := syncedGate(t)
	engineBot := engine.New(func(context.Context, *engine.Context) error { return nil })
	h, err := WebhookHandler("1:test-token", gate, engineBot, WithSkipGetMe(), WithWebhookSecretToken("s3cret"))
	if err != nil {
		t.Fatal(err)
	}

	body, _ := json.Marshal(models.Update{ID: 1, Message: &models.Message{Text: "hi", Chat: models.Chat{ID: 1}}})

	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("missing secret: status %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader(body))
	req.Header.Set("X-Telegram-Bot-Api-Secret-Token", "s3cret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid secret: status %d body %s", rec.Code, rec.Body.String())
	}

	req = httptest.NewRequest(http.MethodPost, "/", bytes.NewReader([]byte("not-json")))
	req.Header.Set("X-Telegram-Bot-Api-Secret-Token", "s3cret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json: status %d", rec.Code)
	}
}

func TestRedactSecretsStripsBotToken(t *testing.T) {
	in := `error do request for method sendMessage, Post "https://api.telegram.org/bot123456:AASECRETTOKENVALUEHERE00/sendMessage": EOF`
	out := redactSecrets(in)
	if out == in {
		t.Fatal("expected token to be redacted")
	}
	if bytes.Contains([]byte(out), []byte("AASECRETTOKENVALUEHERE00")) {
		t.Fatalf("token leaked: %s", out)
	}
}

func TestRunPollingNilContext(t *testing.T) {
	err := RunPolling(nil, "1:test", syncgate.New(syncgate.State{}), engine.New(func(context.Context, *engine.Context) error { return nil }))
	if err == nil {
		t.Fatal("expected nil context error")
	}
}

func TestRunPollingReturnsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- RunPolling(ctx, "1:test-token", syncedGate(t), engine.New(func(context.Context, *engine.Context) error {
			return nil
		}), WithSkipGetMe())
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("RunPolling did not return after cancel")
	}
}

func TestApplyOptionsDefaults(t *testing.T) {
	cfg := applyOptions(nil)
	if len(cfg.allowedUpdates) != 3 || cfg.workers != 1 {
		t.Fatalf("%#v", cfg)
	}
	cfg = applyOptions([]Option{WithWorkers(0), WithAllowedUpdates()})
	if cfg.workers != 1 {
		t.Fatalf("workers: %d", cfg.workers)
	}
	if cfg.allowedUpdates != nil && len(cfg.allowedUpdates) != 0 {
		t.Fatalf("empty allowed updates should stick, got %#v", cfg.allowedUpdates)
	}
}

func syncedGate(t *testing.T) *syncgate.Gate {
	t.Helper()
	g := syncgate.New(syncgate.State{})
	if err := g.ObserveRemote(syncgate.Tip{Seq: 1, Hash: "x", Verified: true}); err != nil {
		t.Fatal(err)
	}
	return g
}
