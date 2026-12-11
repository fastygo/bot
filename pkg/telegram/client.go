package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/core"
	tgbot "github.com/go-telegram/bot"
)

const defaultAPI = "https://api.telegram.org"

// API is an HTTP Bot API client. It implements core.UpdateSource and
// core.Sender so the same bot can target api.telegram.org or pkg/local
// by changing ServerURL. Do retries 429 retry_after and transient network
// errors. When a Method holds bytes or an io.Reader, the body is multipart
// (retry-safe: readers are buffered before the first attempt). Tokens in
// transport errors are redacted.
type API struct {
	token       string
	serverURL   string
	http        *http.Client
	offset      int64
	pollTimeout int
	limit       int
	allowed     []string
}

// APIOption configures an API.
type APIOption func(*API)

// WithServerURL points the client at another Bot API server (e.g. pkg/local or a local telegram-bot-api).
func WithServerURL(u string) APIOption {
	return func(c *API) { c.serverURL = strings.TrimRight(u, "/") }
}

// WithHTTPClient sets the HTTP client.
func WithHTTPClient(h *http.Client) APIOption {
	return func(c *API) { c.http = h }
}

// WithPollTimeout sets the getUpdates long-poll timeout in seconds.
func WithPollTimeout(seconds int) APIOption {
	return func(c *API) { c.pollTimeout = seconds }
}

// WithAllowedUpdates sets allowed_updates for getUpdates.
func WithAllowedUpdates(kinds ...string) APIOption {
	return func(c *API) { c.allowed = append([]string(nil), kinds...) }
}

// NewAPI returns a Bot API HTTP client for token.
func NewAPI(token string, opts ...APIOption) (*API, error) {
	if strings.TrimSpace(token) == "" {
		return nil, fmt.Errorf("telegram: empty token")
	}
	c := &API{
		token:       token,
		serverURL:   defaultAPI,
		http:        &http.Client{Timeout: 90 * time.Second},
		pollTimeout: 25,
		limit:       100,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	if c.http == nil {
		c.http = http.DefaultClient
	}
	return c, nil
}

func (c *API) endpoint(method string) string {
	return c.serverURL + "/bot" + c.token + "/" + method
}

// Do calls method m, retrying 429 and transient network errors.
func (c *API) Do(ctx context.Context, m botapi.Method) (json.RawMessage, error) {
	if m == nil {
		return nil, fmt.Errorf("telegram: nil method")
	}
	if err := botapi.BufferFiles(m); err != nil {
		return nil, err
	}
	var result json.RawMessage
	err := callAPI(ctx, func() error {
		raw, err := c.doOnce(ctx, m)
		result = raw
		return err
	})
	return result, err
}

func (c *API) doOnce(ctx context.Context, m botapi.Method) (json.RawMessage, error) {
	ct, body, err := botapi.EncodeMethod(m)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(m.MethodName()), bytes.NewReader(body))
	if err != nil {
		return nil, redactError(err, c.token)
	}
	req.Header.Set("Content-Type", ct)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, redactError(err, c.token)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, redactError(err, c.token)
	}
	var env botapi.Response
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, redactError(fmt.Errorf("telegram: decode %s: %w", m.MethodName(), err), c.token)
	}
	if !env.OK {
		return nil, botapi.ErrFromResponse(m.MethodName(), env)
	}
	return env.Result, nil
}

// Updates long-polls getUpdates and advances the offset.
func (c *API) Updates(ctx context.Context) ([]botapi.Update, error) {
	raw, err := c.Do(ctx, &botapi.GetUpdates{
		Offset:         c.offset,
		Limit:          c.limit,
		Timeout:        c.pollTimeout,
		AllowedUpdates: c.allowed,
	})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	var updates []botapi.Update
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &updates); err != nil {
			return nil, err
		}
	}
	for _, u := range updates {
		if u.UpdateID >= c.offset {
			c.offset = u.UpdateID + 1
		}
	}
	return updates, nil
}

var (
	_ core.UpdateSource = (*API)(nil)
	_ core.Sender       = (*API)(nil)
)

// Channel is a core.Sender that delivers Methods over Bot API HTTP.
type Channel struct{ *API }

// NewChannel wraps c as a core.Sender.
func NewChannel(c *API) *Channel { return &Channel{API: c} }

// WebhookHandler parses Bot API Update JSON. When secret is non-empty, the
// X-Telegram-Bot-Api-Secret-Token header must match (401 otherwise).
func (c *API) WebhookHandler(handler core.UpdateHandler, secret string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !secretOK(r.Header.Get("X-Telegram-Bot-Api-Secret-Token"), secret) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		defer r.Body.Close()
		var u botapi.Update
		if err := json.NewDecoder(r.Body).Decode(&u); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if handler != nil {
			if err := handler(r.Context(), u); err != nil {
				http.Error(w, "handler error", http.StatusInternalServerError)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
	})
}

// NewGoTelegramBot constructs github.com/go-telegram/bot pointed at a custom
// server URL (pkg/local or a local Bot API server). Prefer API / Client for
// engine sessions; this helper is for callers that still want the library.
func NewGoTelegramBot(token, serverURL string, opts ...tgbot.Option) (*tgbot.Bot, error) {
	all := []tgbot.Option{tgbot.WithServerURL(strings.TrimRight(serverURL, "/"))}
	all = append(all, opts...)
	return tgbot.New(token, all...)
}
