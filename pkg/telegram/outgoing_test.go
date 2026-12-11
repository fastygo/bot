package telegram

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

type fakeAPI struct {
	messages  []*tgbot.SendMessageParams
	photos    []*tgbot.SendPhotoParams
	documents []*tgbot.SendDocumentParams
	videos    []*tgbot.SendVideoParams
	callbacks []*tgbot.AnswerCallbackQueryParams
	edits     []*tgbot.EditMessageTextParams
	actions   []*tgbot.SendChatActionParams

	err      error
	failOnce error
	calls    int
}

func (f *fakeAPI) fail() error {
	f.calls++
	if f.failOnce != nil {
		err := f.failOnce
		f.failOnce = nil
		return err
	}
	return f.err
}

func (f *fakeAPI) SendMessage(_ context.Context, params *tgbot.SendMessageParams) (*models.Message, error) {
	if err := f.fail(); err != nil {
		return nil, err
	}
	f.messages = append(f.messages, params)
	return &models.Message{}, nil
}

func (f *fakeAPI) SendPhoto(_ context.Context, params *tgbot.SendPhotoParams) (*models.Message, error) {
	if err := f.fail(); err != nil {
		return nil, err
	}
	f.photos = append(f.photos, params)
	return &models.Message{}, nil
}

func (f *fakeAPI) SendDocument(_ context.Context, params *tgbot.SendDocumentParams) (*models.Message, error) {
	if err := f.fail(); err != nil {
		return nil, err
	}
	f.documents = append(f.documents, params)
	return &models.Message{}, nil
}

func (f *fakeAPI) SendVideo(_ context.Context, params *tgbot.SendVideoParams) (*models.Message, error) {
	if err := f.fail(); err != nil {
		return nil, err
	}
	f.videos = append(f.videos, params)
	return &models.Message{}, nil
}

func (f *fakeAPI) AnswerCallbackQuery(_ context.Context, params *tgbot.AnswerCallbackQueryParams) (bool, error) {
	if err := f.fail(); err != nil {
		return false, err
	}
	f.callbacks = append(f.callbacks, params)
	return true, nil
}

func (f *fakeAPI) EditMessageText(_ context.Context, params *tgbot.EditMessageTextParams) (*models.Message, error) {
	if err := f.fail(); err != nil {
		return nil, err
	}
	f.edits = append(f.edits, params)
	return &models.Message{}, nil
}

func (f *fakeAPI) SendChatAction(_ context.Context, params *tgbot.SendChatActionParams) (bool, error) {
	if err := f.fail(); err != nil {
		return false, err
	}
	f.actions = append(f.actions, params)
	return true, nil
}

func TestApplyOutgoingKindsAndParseMode(t *testing.T) {
	api := &fakeAPI{}
	err := applyOutgoing(context.Background(), api, []botapi.OutgoingMessage{
		{Kind: botapi.OutgoingMessageKind, ChatID: 1, Text: "<b>hi</b>", ParseMode: botapi.ParseModeHTML},
		botapi.SendPhoto(2, botapi.OutgoingPhoto{FileID: "file-photo", Caption: "cap"}, nil),
		botapi.SendDocument(3, botapi.OutgoingDocument{URL: "https://ex/a.pdf"}, nil),
		botapi.SendVideo(4, botapi.OutgoingVideo{FileID: "file-vid"}, nil),
		botapi.AnswerCallbackQuery("cbq", "ok", true),
		botapi.EditMessageText(5, 9, "edited", nil),
		botapi.EditInlineMessageText("inline-1", "inline-text", nil),
		botapi.SendChatAction(6, "typing"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(api.messages) != 1 || api.messages[0].ParseMode != models.ParseModeHTML {
		t.Fatalf("messages: %#v", api.messages)
	}
	if len(api.photos) != 1 {
		t.Fatalf("photos: %#v", api.photos)
	}
	file, _ := api.photos[0].Photo.(*models.InputFileString)
	if file == nil || file.Data != "file-photo" || api.photos[0].Caption != "cap" {
		t.Fatalf("photo params: %#v", api.photos[0])
	}
	if len(api.documents) != 1 {
		t.Fatal("expected document")
	}
	doc, _ := api.documents[0].Document.(*models.InputFileString)
	if doc == nil || doc.Data != "https://ex/a.pdf" {
		t.Fatalf("document: %#v", api.documents[0])
	}
	if len(api.videos) != 1 {
		t.Fatal("expected video")
	}
	if len(api.callbacks) != 1 || !api.callbacks[0].ShowAlert {
		t.Fatalf("callbacks: %#v", api.callbacks)
	}
	if len(api.edits) != 2 {
		t.Fatalf("edits: %#v", api.edits)
	}
	if api.edits[0].InlineMessageID != "" || api.edits[0].MessageID != 9 {
		t.Fatalf("chat edit: %#v", api.edits[0])
	}
	if api.edits[1].InlineMessageID != "inline-1" || api.edits[1].ChatID != nil {
		t.Fatalf("inline edit: %#v", api.edits[1])
	}
	if len(api.actions) != 1 {
		t.Fatal("expected chat action")
	}
}

func TestApplyOutgoingUnsupportedAndMissingMedia(t *testing.T) {
	api := &fakeAPI{}
	if err := applyOutgoing(context.Background(), api, []botapi.OutgoingMessage{{Kind: "nope"}}); err == nil {
		t.Fatal("expected unsupported kind")
	}
	if err := applyOutgoing(context.Background(), api, []botapi.OutgoingMessage{{Kind: botapi.OutgoingPhotoKind}}); err == nil {
		t.Fatal("expected missing photo")
	}
	if err := applyOutgoing(context.Background(), api, []botapi.OutgoingMessage{
		{Kind: botapi.OutgoingPhotoKind, Photo: &botapi.OutgoingPhoto{}},
	}); err == nil {
		t.Fatal("expected missing file_id or url")
	}
}

func TestApplyOutgoingNilBot(t *testing.T) {
	if err := ApplyOutgoing(context.Background(), nil, nil); err != nil {
		t.Fatalf("empty outgoing should skip nil bot: %v", err)
	}
	if err := ApplyOutgoing(context.Background(), nil, []botapi.OutgoingMessage{{Text: "x"}}); err == nil {
		t.Fatal("expected nil bot error")
	}
}

func TestApplyOutgoingRetriesTooManyRequestsThenSucceeds(t *testing.T) {
	api := &fakeAPI{failOnce: &tgbot.TooManyRequestsError{Message: "slow down", RetryAfter: 0}}
	if err := applyOutgoing(context.Background(), api, []botapi.OutgoingMessage{
		{Kind: botapi.OutgoingMessageKind, ChatID: 1, Text: "hi"},
	}); err != nil {
		t.Fatal(err)
	}
	if api.calls != 2 || len(api.messages) != 1 {
		t.Fatalf("calls=%d messages=%d", api.calls, len(api.messages))
	}
}

func TestApplyOutgoingRetriesNetworkError(t *testing.T) {
	api := &fakeAPI{failOnce: &net.DNSError{Err: "temporary failure", IsTemporary: true}}
	if err := applyOutgoing(context.Background(), api, []botapi.OutgoingMessage{
		{Kind: botapi.OutgoingMessageKind, ChatID: 1, Text: "hi"},
	}); err != nil {
		t.Fatal(err)
	}
	if api.calls != 2 {
		t.Fatalf("calls=%d", api.calls)
	}
}

func TestApplyOutgoingDoesNotRetryBadRequest(t *testing.T) {
	api := &fakeAPI{err: tgbot.ErrorBadRequest}
	err := applyOutgoing(context.Background(), api, []botapi.OutgoingMessage{
		{Kind: botapi.OutgoingMessageKind, ChatID: 1, Text: "hi"},
	})
	if !errors.Is(err, tgbot.ErrorBadRequest) {
		t.Fatalf("got %v", err)
	}
	if api.calls != 1 {
		t.Fatalf("calls=%d", api.calls)
	}
}

func TestApplyOutgoingHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	api := &fakeAPI{err: &tgbot.TooManyRequestsError{RetryAfter: 1}}
	err := applyOutgoing(ctx, api, []botapi.OutgoingMessage{
		{Kind: botapi.OutgoingMessageKind, ChatID: 1, Text: "hi"},
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestRetryWaitCapsRetryAfter(t *testing.T) {
	d := retryWait(&tgbot.TooManyRequestsError{RetryAfter: 10_000}, 0)
	if d != maxRetryAfter {
		t.Fatalf("got %s", d)
	}
	if retryWait(&tgbot.TooManyRequestsError{RetryAfter: 3}, 0) != 3*time.Second {
		t.Fatal("expected 3s")
	}
}
