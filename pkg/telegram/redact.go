package telegram

import "regexp"

// botTokenPattern matches Telegram bot tokens (digits:secret) so they are never
// written to logs even if a wrapped error still contains one.
var botTokenPattern = regexp.MustCompile(`\d{6,}:[A-Za-z0-9_-]{20,}`)

func redactSecrets(s string) string {
	return botTokenPattern.ReplaceAllString(s, "***")
}
