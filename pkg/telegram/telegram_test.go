package telegram

import (
	"context"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/syncgate"
	"github.com/go-telegram/bot/models"
)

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
