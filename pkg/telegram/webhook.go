package telegram

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/core"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/syncgate"
)

const maxWebhookBody = 1 << 20 // 1 MiB

// HTTPHandler serves Telegram webhook updates. The secret token is compared
// in constant time (401 on mismatch). When Options.AsyncWebhook is set, the
// handler acks 200 immediately and processes on a bounded worker pool
// (backpressure waits on the request context; 503 if the pool is shutting down).
func (c *Client) HTTPHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !secretOK(r.Header.Get("X-Telegram-Bot-Api-Secret-Token"), c.opts.WebhookSecretToken) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, maxWebhookBody+1))
		if err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if len(body) > maxWebhookBody {
			http.Error(w, "payload too large", http.StatusRequestEntityTooLarge)
			return
		}
		var u botapi.Update
		if err := json.Unmarshal(body, &u); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if c.pool != nil {
			if err := c.pool.enqueue(r.Context(), u); err != nil {
				http.Error(w, "service unavailable", http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		c.handleUpdate(r.Context(), u)
		w.WriteHeader(http.StatusOK)
	})
}

func secretOK(got, want string) bool {
	if want == "" {
		return true
	}
	if len(got) != len(want) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// Handler is an http.Handler that can drain workers on shutdown.
type Handler struct {
	http.Handler
	client *Client
}

// Shutdown drains the client's workers and send queue until ctx is done.
func (h *Handler) Shutdown(ctx context.Context) error {
	if h == nil || h.client == nil {
		return nil
	}
	return h.client.Shutdown(ctx)
}

// WebhookHandler creates a Telegram webhook handler backed by the shared engine.
func WebhookHandler(token string, gate *syncgate.Gate, engineBot *engine.Bot) (http.Handler, error) {
	return WebhookHandlerWithOptions(token, gate, engineBot, Options{})
}

// WebhookHandlerWithOptions is WebhookHandler with explicit transport options.
func WebhookHandlerWithOptions(token string, gate *syncgate.Gate, engineBot *engine.Bot, opts Options) (http.Handler, error) {
	client, err := NewClient(token, gate, engineBot, opts)
	if err != nil {
		return nil, err
	}
	return &Handler{Handler: client.HTTPHandler(), client: client}, nil
}

// SetWebhook registers the bot webhook with Telegram.
func (c *Client) SetWebhook(ctx context.Context, cfg botapi.WebhookConfig) error {
	return setWebhook(ctx, c.api, cfg, c.opts)
}

// DeleteWebhook removes the bot webhook. Long polling can then be used.
func (c *Client) DeleteWebhook(ctx context.Context, dropPending bool) error {
	return deleteWebhook(ctx, c.api, dropPending)
}

// GetWebhookInfo returns the current webhook status from Telegram.
func (c *Client) GetWebhookInfo(ctx context.Context) (*botapi.WebhookInfo, error) {
	return getWebhookInfo(ctx, c.api)
}

// SetWebhook registers a webhook using a short-lived Bot API client.
func SetWebhook(ctx context.Context, token string, cfg botapi.WebhookConfig) error {
	api, err := NewAPI(token)
	if err != nil {
		return err
	}
	return setWebhook(ctx, api, cfg, Options{})
}

// DeleteWebhook removes a webhook using a short-lived Bot API client.
func DeleteWebhook(ctx context.Context, token string, dropPending bool) error {
	api, err := NewAPI(token)
	if err != nil {
		return err
	}
	return deleteWebhook(ctx, api, dropPending)
}

// GetWebhookInfo fetches webhook status using a short-lived Bot API client.
func GetWebhookInfo(ctx context.Context, token string) (*botapi.WebhookInfo, error) {
	api, err := NewAPI(token)
	if err != nil {
		return nil, err
	}
	return getWebhookInfo(ctx, api)
}

func setWebhook(ctx context.Context, api *API, cfg botapi.WebhookConfig, opts Options) error {
	if cfg.URL == "" {
		return fmt.Errorf("telegram: webhook url is required")
	}
	allowed := cfg.AllowedUpdates
	if allowed == nil {
		allowed = DefaultAllowedUpdates()
	}
	secret := cfg.SecretToken
	if secret == "" {
		secret = opts.WebhookSecretToken
	}
	_, err := api.Do(ctx, &botapi.SetWebhook{
		URL:                cfg.URL,
		IPAddress:          cfg.IPAddress,
		MaxConnections:     cfg.MaxConnections,
		AllowedUpdates:     allowed,
		DropPendingUpdates: cfg.DropPendingUpdates,
		SecretToken:        secret,
	})
	return err
}

func deleteWebhook(ctx context.Context, api *API, dropPending bool) error {
	_, err := api.Do(ctx, &botapi.DeleteWebhook{DropPendingUpdates: dropPending})
	return err
}

func getWebhookInfo(ctx context.Context, api *API) (*botapi.WebhookInfo, error) {
	info, err := core.DoDecode[botapi.WebhookInfo](ctx, api, &botapi.GetWebhookInfo{})
	if err != nil {
		return nil, err
	}
	return &info, nil
}
