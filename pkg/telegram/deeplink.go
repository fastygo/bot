package telegram

import (
	"net/url"
	"strings"

	"github.com/fastygo/bot/pkg/engine"
)

// DeepLink builds https://t.me/<bot>?start=<payload>.
func DeepLink(botUsername, payload string) string {
	botUsername = strings.TrimPrefix(strings.TrimSpace(botUsername), "@")
	u := url.URL{
		Scheme: "https",
		Host:   "t.me",
		Path:   "/" + botUsername,
	}
	q := url.Values{}
	if payload != "" {
		q.Set("start", payload)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// OnStart extracts the /start payload from a message text.
func OnStart(text string) (payload string, ok bool) {
	cmd, payload, _ := engine.ParseCommand(text)
	if cmd != "start" {
		return "", false
	}
	return payload, true
}
