package telegram

import (
	"errors"

	tgbot "github.com/go-telegram/bot"
)

func isForbidden(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, tgbot.ErrorForbidden)
}
