package telegram

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const (
	maxAPIAttempts = 4
	maxRetryAfter  = 5 * time.Minute
)

// telegramAPI is the subset of *tgbot.Bot used by ApplyOutgoing.
type telegramAPI interface {
	SendMessage(ctx context.Context, params *tgbot.SendMessageParams) (*models.Message, error)
	SendPhoto(ctx context.Context, params *tgbot.SendPhotoParams) (*models.Message, error)
	SendDocument(ctx context.Context, params *tgbot.SendDocumentParams) (*models.Message, error)
	SendVideo(ctx context.Context, params *tgbot.SendVideoParams) (*models.Message, error)
	AnswerCallbackQuery(ctx context.Context, params *tgbot.AnswerCallbackQueryParams) (bool, error)
	EditMessageText(ctx context.Context, params *tgbot.EditMessageTextParams) (*models.Message, error)
	SendChatAction(ctx context.Context, params *tgbot.SendChatActionParams) (bool, error)
}

// ApplyOutgoing performs the corresponding Telegram API calls for portable replies.
func ApplyOutgoing(ctx context.Context, bot *tgbot.Bot, outgoing []botapi.OutgoingMessage) error {
	if len(outgoing) == 0 {
		return nil
	}
	if bot == nil {
		return fmt.Errorf("telegram: nil bot")
	}
	return applyOutgoing(ctx, bot, outgoing)
}

func applyOutgoing(ctx context.Context, api telegramAPI, outgoing []botapi.OutgoingMessage) error {
	for _, out := range outgoing {
		if err := applyOne(ctx, api, out); err != nil {
			return err
		}
	}
	return nil
}

func applyOne(ctx context.Context, api telegramAPI, out botapi.OutgoingMessage) error {
	kind := out.Kind
	if kind == "" {
		kind = botapi.OutgoingMessageKind
	}
	parseMode := models.ParseMode(out.ParseMode)
	markup := mapReplyMarkup(out.ReplyMarkup)

	switch kind {
	case botapi.OutgoingMessageKind:
		return withRetry(ctx, func() error {
			_, err := api.SendMessage(ctx, &tgbot.SendMessageParams{
				ChatID:      int64(out.ChatID),
				Text:        out.Text,
				ParseMode:   parseMode,
				ReplyMarkup: markup,
			})
			return err
		})
	case botapi.OutgoingPhotoKind:
		file, err := inputFile(out.Photo)
		if err != nil {
			return err
		}
		caption := out.Text
		if out.Photo != nil && out.Photo.Caption != "" {
			caption = out.Photo.Caption
		}
		return withRetry(ctx, func() error {
			_, err := api.SendPhoto(ctx, &tgbot.SendPhotoParams{
				ChatID:      int64(out.ChatID),
				Photo:       file,
				Caption:     caption,
				ParseMode:   parseMode,
				ReplyMarkup: markup,
			})
			return err
		})
	case botapi.OutgoingDocumentKind:
		file, err := inputFileFrom(out.Document)
		if err != nil {
			return err
		}
		caption := out.Text
		if out.Document != nil && out.Document.Caption != "" {
			caption = out.Document.Caption
		}
		return withRetry(ctx, func() error {
			_, err := api.SendDocument(ctx, &tgbot.SendDocumentParams{
				ChatID:      int64(out.ChatID),
				Document:    file,
				Caption:     caption,
				ParseMode:   parseMode,
				ReplyMarkup: markup,
			})
			return err
		})
	case botapi.OutgoingVideoKind:
		file, err := inputFileFromVideo(out.Video)
		if err != nil {
			return err
		}
		caption := out.Text
		if out.Video != nil && out.Video.Caption != "" {
			caption = out.Video.Caption
		}
		return withRetry(ctx, func() error {
			_, err := api.SendVideo(ctx, &tgbot.SendVideoParams{
				ChatID:      int64(out.ChatID),
				Video:       file,
				Caption:     caption,
				ParseMode:   parseMode,
				ReplyMarkup: markup,
			})
			return err
		})
	case botapi.OutgoingAnswerCallbackKind:
		return withRetry(ctx, func() error {
			_, err := api.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{
				CallbackQueryID: out.CallbackQueryID,
				Text:            out.Text,
				ShowAlert:       out.ShowAlert,
			})
			return err
		})
	case botapi.OutgoingEditMessageKind:
		params := &tgbot.EditMessageTextParams{
			Text:        out.Text,
			ParseMode:   parseMode,
			ReplyMarkup: markup,
		}
		if out.InlineMessageID != "" {
			params.InlineMessageID = out.InlineMessageID
		} else {
			params.ChatID = int64(out.ChatID)
			params.MessageID = int(out.MessageID)
		}
		return withRetry(ctx, func() error {
			_, err := api.EditMessageText(ctx, params)
			return err
		})
	case botapi.OutgoingChatActionKind:
		return withRetry(ctx, func() error {
			_, err := api.SendChatAction(ctx, &tgbot.SendChatActionParams{
				ChatID: int64(out.ChatID),
				Action: models.ChatAction(out.ChatAction),
			})
			return err
		})
	default:
		return fmt.Errorf("telegram: unsupported outgoing kind %q", kind)
	}
}

func inputFile(photo *botapi.OutgoingPhoto) (models.InputFile, error) {
	if photo == nil {
		return nil, fmt.Errorf("telegram: photo payload is required")
	}
	return fileIDOrURL(photo.FileID, photo.URL)
}

func inputFileFrom(doc *botapi.OutgoingDocument) (models.InputFile, error) {
	if doc == nil {
		return nil, fmt.Errorf("telegram: document payload is required")
	}
	return fileIDOrURL(doc.FileID, doc.URL)
}

func inputFileFromVideo(video *botapi.OutgoingVideo) (models.InputFile, error) {
	if video == nil {
		return nil, fmt.Errorf("telegram: video payload is required")
	}
	return fileIDOrURL(video.FileID, video.URL)
}

func fileIDOrURL(fileID, url string) (models.InputFile, error) {
	switch {
	case fileID != "":
		return &models.InputFileString{Data: fileID}, nil
	case url != "":
		return &models.InputFileString{Data: url}, nil
	default:
		return nil, fmt.Errorf("telegram: missing file_id or url")
	}
}

func withRetry(ctx context.Context, fn func() error) error {
	var err error
	for attempt := 0; attempt < maxAPIAttempts; attempt++ {
		if err = ctx.Err(); err != nil {
			return err
		}
		err = fn()
		if err == nil {
			return nil
		}
		if !isRetryable(err) || attempt == maxAPIAttempts-1 {
			return err
		}
		wait := retryWait(err, attempt)
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return err
}

func isRetryable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var tooMany *tgbot.TooManyRequestsError
	if errors.As(err, &tooMany) {
		return true
	}
	if errors.Is(err, tgbot.ErrorTooManyRequests) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "connection reset") ||
		strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "i/o timeout") ||
		strings.Contains(msg, "TLS handshake timeout") ||
		strings.Contains(msg, "temporary") ||
		strings.Contains(msg, "EOF")
}

func retryWait(err error, attempt int) time.Duration {
	var tooMany *tgbot.TooManyRequestsError
	if errors.As(err, &tooMany) && tooMany.RetryAfter > 0 {
		d := time.Duration(tooMany.RetryAfter) * time.Second
		if d > maxRetryAfter {
			return maxRetryAfter
		}
		return d
	}
	d := 100 * time.Millisecond * time.Duration(1<<attempt)
	if d > 5*time.Second {
		return 5 * time.Second
	}
	return d
}
