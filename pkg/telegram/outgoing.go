package telegram

import (
	"bytes"
	"context"
	"fmt"

	"github.com/fastygo/bot/pkg/botapi"
	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

// ApplyOutgoing performs the corresponding Telegram API calls for portable replies.
func ApplyOutgoing(ctx context.Context, bot *tgbot.Bot, outgoing []botapi.OutgoingMessage) error {
	if bot == nil {
		return fmt.Errorf("telegram: bot is nil")
	}
	for _, out := range outgoing {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := applyOne(ctx, bot, out); err != nil {
			return err
		}
	}
	return nil
}

func applyOne(ctx context.Context, bot *tgbot.Bot, out botapi.OutgoingMessage) error {
	kind := out.Kind
	if kind == "" {
		kind = botapi.OutgoingMessageKind
	}
	switch kind {
	case botapi.OutgoingMessageKind:
		params := &tgbot.SendMessageParams{
			ChatID:      int64(out.ChatID),
			Text:        out.Text,
			ParseMode:   models.ParseMode(out.ParseMode),
			Entities:    mapOutgoingEntities(out.Entities),
			ReplyMarkup: mapReplyMarkup(out.ReplyMarkup),
		}
		return callAPI(ctx, func() error {
			_, err := bot.SendMessage(ctx, params)
			return err
		})
	case botapi.OutgoingAnswerCallbackKind:
		params := &tgbot.AnswerCallbackQueryParams{
			CallbackQueryID: out.CallbackQueryID,
			Text:            out.Text,
			ShowAlert:       out.ShowAlert,
		}
		return callAPI(ctx, func() error {
			_, err := bot.AnswerCallbackQuery(ctx, params)
			return err
		})
	case botapi.OutgoingEditMessageKind:
		params := &tgbot.EditMessageTextParams{
			Text:        out.Text,
			ParseMode:   models.ParseMode(out.ParseMode),
			Entities:    mapOutgoingEntities(out.Entities),
			ReplyMarkup: mapReplyMarkup(out.ReplyMarkup),
		}
		if out.InlineMessageID != "" {
			params.InlineMessageID = out.InlineMessageID
		} else {
			params.ChatID = int64(out.ChatID)
			params.MessageID = int(out.MessageID)
		}
		return callAPI(ctx, func() error {
			_, err := bot.EditMessageText(ctx, params)
			return err
		})
	case botapi.OutgoingChatActionKind:
		params := &tgbot.SendChatActionParams{
			ChatID: int64(out.ChatID),
			Action: models.ChatAction(out.ChatAction),
		}
		return callAPI(ctx, func() error {
			_, err := bot.SendChatAction(ctx, params)
			return err
		})
	case botapi.OutgoingPhotoKind:
		file, caption, err := photoInput(out)
		if err != nil {
			return err
		}
		params := &tgbot.SendPhotoParams{
			ChatID:          int64(out.ChatID),
			Photo:           file,
			Caption:         caption,
			ParseMode:       models.ParseMode(out.ParseMode),
			CaptionEntities: mapOutgoingEntities(out.CaptionEntities),
			ReplyMarkup:     mapReplyMarkup(out.ReplyMarkup),
		}
		return callAPI(ctx, func() error {
			params.Photo = cloneInputFile(file)
			_, err := bot.SendPhoto(ctx, params)
			return err
		})
	case botapi.OutgoingDocumentKind:
		file, caption, err := documentInput(out)
		if err != nil {
			return err
		}
		params := &tgbot.SendDocumentParams{
			ChatID:          int64(out.ChatID),
			Document:        file,
			Caption:         caption,
			ParseMode:       models.ParseMode(out.ParseMode),
			CaptionEntities: mapOutgoingEntities(out.CaptionEntities),
			ReplyMarkup:     mapReplyMarkup(out.ReplyMarkup),
		}
		return callAPI(ctx, func() error {
			params.Document = cloneInputFile(file)
			_, err := bot.SendDocument(ctx, params)
			return err
		})
	case botapi.OutgoingVideoKind:
		file, caption, err := videoInput(out)
		if err != nil {
			return err
		}
		params := &tgbot.SendVideoParams{
			ChatID:          int64(out.ChatID),
			Video:           file,
			Caption:         caption,
			ParseMode:       models.ParseMode(out.ParseMode),
			CaptionEntities: mapOutgoingEntities(out.CaptionEntities),
			ReplyMarkup:     mapReplyMarkup(out.ReplyMarkup),
		}
		return callAPI(ctx, func() error {
			params.Video = cloneInputFile(file)
			_, err := bot.SendVideo(ctx, params)
			return err
		})
	case botapi.OutgoingAnswerInlineKind:
		results, err := mapInlineResults(out.InlineResults)
		if err != nil {
			return err
		}
		params := &tgbot.AnswerInlineQueryParams{
			InlineQueryID: out.InlineQueryID,
			Results:       results,
			CacheTime:     out.CacheTime,
			IsPersonal:    out.IsPersonal,
			NextOffset:    out.NextOffset,
			DisableCache:  out.DisableCache,
		}
		return callAPI(ctx, func() error {
			_, err := bot.AnswerInlineQuery(ctx, params)
			return err
		})
	default:
		return fmt.Errorf("telegram: unsupported outgoing kind %q", kind)
	}
}

func photoInput(out botapi.OutgoingMessage) (models.InputFile, string, error) {
	if out.Photo == nil {
		return nil, "", fmt.Errorf("telegram: photo payload is required")
	}
	file, err := inputFile(out.Photo.FileID, out.Photo.URL, out.Photo.Filename, out.Photo.Data)
	if err != nil {
		return nil, "", err
	}
	caption := out.Photo.Caption
	if caption == "" {
		caption = out.Text
	}
	return file, caption, nil
}

func documentInput(out botapi.OutgoingMessage) (models.InputFile, string, error) {
	if out.Document == nil {
		return nil, "", fmt.Errorf("telegram: document payload is required")
	}
	file, err := inputFile(out.Document.FileID, out.Document.URL, out.Document.Filename, out.Document.Data)
	if err != nil {
		return nil, "", err
	}
	caption := out.Document.Caption
	if caption == "" {
		caption = out.Text
	}
	return file, caption, nil
}

func videoInput(out botapi.OutgoingMessage) (models.InputFile, string, error) {
	if out.Video == nil {
		return nil, "", fmt.Errorf("telegram: video payload is required")
	}
	file, err := inputFile(out.Video.FileID, out.Video.URL, out.Video.Filename, out.Video.Data)
	if err != nil {
		return nil, "", err
	}
	caption := out.Video.Caption
	if caption == "" {
		caption = out.Text
	}
	return file, caption, nil
}

func inputFile(fileID, url, filename string, data []byte) (models.InputFile, error) {
	switch {
	case len(data) > 0:
		name := filename
		if name == "" {
			name = "file"
		}
		return &models.InputFileUpload{Filename: name, Data: bytes.NewReader(data)}, nil
	case fileID != "":
		return &models.InputFileString{Data: fileID}, nil
	case url != "":
		return &models.InputFileString{Data: url}, nil
	default:
		return nil, fmt.Errorf("telegram: file requires file_id, url, or upload data")
	}
}

func cloneInputFile(file models.InputFile) models.InputFile {
	v, ok := file.(*models.InputFileUpload)
	if !ok || v == nil {
		return file
	}
	if data, ok := v.Data.(*bytes.Reader); ok {
		clone := *data
		return &models.InputFileUpload{Filename: v.Filename, Data: &clone}
	}
	return v
}

func mapOutgoingEntities(entities []botapi.MessageEntity) []models.MessageEntity {
	if len(entities) == 0 {
		return nil
	}
	out := make([]models.MessageEntity, len(entities))
	for i, entity := range entities {
		out[i] = models.MessageEntity{
			Type:          models.MessageEntityType(entity.Type),
			Offset:        entity.Offset,
			Length:        entity.Length,
			URL:           entity.URL,
			Language:      entity.Language,
			CustomEmojiID: entity.CustomEmojiID,
		}
		if entity.User != nil {
			u := models.User{
				ID:           entity.User.ID,
				IsBot:        entity.User.IsBot,
				FirstName:    entity.User.FirstName,
				LastName:     entity.User.LastName,
				Username:     entity.User.Username,
				LanguageCode: entity.User.LanguageCode,
			}
			out[i].User = &u
		}
	}
	return out
}

func mapReplyMarkup(markup *botapi.ReplyMarkup) models.ReplyMarkup {
	if markup == nil {
		return nil
	}
	if len(markup.InlineKeyboard) > 0 {
		rows := make([][]models.InlineKeyboardButton, len(markup.InlineKeyboard))
		for i, row := range markup.InlineKeyboard {
			rows[i] = make([]models.InlineKeyboardButton, len(row))
			for j, button := range row {
				rows[i][j] = models.InlineKeyboardButton{
					Text:         button.Text,
					CallbackData: button.CallbackData,
					URL:          button.URL,
				}
				if button.WebApp != nil {
					rows[i][j].WebApp = &models.WebAppInfo{URL: button.WebApp.URL}
				}
			}
		}
		return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
	}
	if len(markup.Keyboard) > 0 {
		rows := make([][]models.KeyboardButton, len(markup.Keyboard))
		for i, row := range markup.Keyboard {
			rows[i] = make([]models.KeyboardButton, len(row))
			for j, button := range row {
				rows[i][j] = models.KeyboardButton{Text: button.Text}
				if button.WebApp != nil {
					rows[i][j].WebApp = &models.WebAppInfo{URL: button.WebApp.URL}
				}
			}
		}
		return &models.ReplyKeyboardMarkup{
			Keyboard:        rows,
			ResizeKeyboard:  markup.ResizeKeyboard,
			OneTimeKeyboard: markup.OneTime,
		}
	}
	return nil
}

func mapInlineResults(results []botapi.InlineQueryResult) ([]models.InlineQueryResult, error) {
	out := make([]models.InlineQueryResult, 0, len(results))
	for _, result := range results {
		mapped, err := mapInlineResult(result)
		if err != nil {
			return nil, err
		}
		out = append(out, mapped)
	}
	return out, nil
}

func mapInlineResult(result botapi.InlineQueryResult) (models.InlineQueryResult, error) {
	kind := result.Type
	if kind == "" {
		if result.MessageText != "" {
			kind = "article"
		} else if result.FileID != "" && result.PhotoURL == "" && result.VideoURL == "" && result.DocumentURL == "" {
			kind = "photo"
		} else if result.PhotoURL != "" {
			kind = "photo"
		} else if result.VideoURL != "" {
			kind = "video"
		} else if result.DocumentURL != "" {
			kind = "document"
		}
	}
	switch kind {
	case "article":
		article := &models.InlineQueryResultArticle{
			ID:           result.ID,
			Title:        result.Title,
			Description:  result.Description,
			URL:          result.URL,
			ThumbnailURL: result.ThumbnailURL,
			ReplyMarkup:  mapReplyMarkup(result.ReplyMarkup),
		}
		if result.MessageText != "" {
			article.InputMessageContent = &models.InputTextMessageContent{
				MessageText: result.MessageText,
				ParseMode:   models.ParseMode(result.ParseMode),
			}
		}
		return article, nil
	case "photo":
		if result.FileID != "" {
			return &models.InlineQueryResultCachedPhoto{
				ID:          result.ID,
				PhotoFileID: result.FileID,
				Title:       result.Title,
				Description: result.Description,
				Caption:     result.Caption,
				ParseMode:   models.ParseMode(result.ParseMode),
				ReplyMarkup: mapReplyMarkup(result.ReplyMarkup),
			}, nil
		}
		return &models.InlineQueryResultPhoto{
			ID:           result.ID,
			PhotoURL:     result.PhotoURL,
			ThumbnailURL: result.ThumbnailURL,
			Title:        result.Title,
			Description:  result.Description,
			Caption:      result.Caption,
			ParseMode:    models.ParseMode(result.ParseMode),
			ReplyMarkup:  mapReplyMarkup(result.ReplyMarkup),
		}, nil
	case "video":
		if result.FileID != "" {
			return &models.InlineQueryResultCachedVideo{
				ID:          result.ID,
				VideoFileID: result.FileID,
				Title:       result.Title,
				Description: result.Description,
				Caption:     result.Caption,
				ParseMode:   models.ParseMode(result.ParseMode),
				ReplyMarkup: mapReplyMarkup(result.ReplyMarkup),
			}, nil
		}
		return &models.InlineQueryResultVideo{
			ID:           result.ID,
			VideoURL:     result.VideoURL,
			MimeType:     result.MimeType,
			ThumbnailURL: result.ThumbnailURL,
			Title:        result.Title,
			Description:  result.Description,
			Caption:      result.Caption,
			ParseMode:    models.ParseMode(result.ParseMode),
			ReplyMarkup:  mapReplyMarkup(result.ReplyMarkup),
		}, nil
	case "document":
		if result.FileID != "" {
			return &models.InlineQueryResultCachedDocument{
				ID:             result.ID,
				Title:          result.Title,
				DocumentFileID: result.FileID,
				Description:    result.Description,
				Caption:        result.Caption,
				ParseMode:      models.ParseMode(result.ParseMode),
				ReplyMarkup:    mapReplyMarkup(result.ReplyMarkup),
			}, nil
		}
		return &models.InlineQueryResultDocument{
			ID:           result.ID,
			Title:        result.Title,
			Caption:      result.Caption,
			ParseMode:    models.ParseMode(result.ParseMode),
			DocumentURL:  result.DocumentURL,
			MimeType:     result.MimeType,
			Description:  result.Description,
			ThumbnailURL: result.ThumbnailURL,
			ReplyMarkup:  mapReplyMarkup(result.ReplyMarkup),
		}, nil
	case "gif":
		return &models.InlineQueryResultGif{
			ID:           result.ID,
			GifURL:       result.URL,
			ThumbnailURL: result.ThumbnailURL,
			Title:        result.Title,
			Caption:      result.Caption,
			ParseMode:    models.ParseMode(result.ParseMode),
			ReplyMarkup:  mapReplyMarkup(result.ReplyMarkup),
		}, nil
	default:
		return nil, fmt.Errorf("telegram: unsupported inline result type %q", kind)
	}
}
