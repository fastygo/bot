package telegram

import (
	"regexp"
	"strings"
)

// botTokenRE matches Bot API tokens (digits:secret) so they are never logged.
var botTokenRE = regexp.MustCompile(`\d{6,}:[A-Za-z0-9_-]{20,}`)

var secretHeaderRE = regexp.MustCompile(`(?i)(authorization|x-telegram-bot-api-secret-token|x-bot-signature|secret[_-]?token)[:=]\s*\S+`)

// Redact strips bot tokens and common secret-bearing fields from log text.
func Redact(msg string, secrets ...string) string {
	for _, s := range secrets {
		if s != "" && strings.Contains(msg, s) {
			msg = strings.ReplaceAll(msg, s, "***")
		}
	}
	msg = botTokenRE.ReplaceAllString(msg, "***")
	msg = secretHeaderRE.ReplaceAllString(msg, "${1}=***")
	return msg
}

func redactToken(msg, token string) string {
	return Redact(msg, token)
}
