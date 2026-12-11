package telegram

import (
	"net/url"
	"strings"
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
