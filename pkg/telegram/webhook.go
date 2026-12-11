package telegram

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/syncgate"
	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
)

const maxWebhookBody = 1 << 20 // 1 MiB

// HTTPHandler serves Telegram webhook updates without StartWebhook.
// The secret token is compared in constant time. When Options.AsyncWebhook is
// set, the handler acks 200 immediately and processes on a bounded worker pool
// (backpressure waits on the request context; 503 if the pool is shutting down).
func (c *Client) HTTPHandler() http.Handler {
	return webhookHTTPHandler(c.bot, c.opts.WebhookSecretToken, c.pool)
}

func webhookHTTPHandler(bot *tgbot.Bot, secret string, pool *workerPool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !secretOK(r.Header.Get("X-Telegram-Bot-Api-Secret-Token"), secret) {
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
		update := &models.Update{}
		if err := json.Unmarshal(body, update); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if pool != nil {
			if err := pool.enqueue(r.Context(), update); err != nil {
				http.Error(w, "service unavailable", http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		bot.ProcessUpdate(r.Context(), update)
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
	return setWebhook(ctx, c.bot, cfg, c.opts)
}

// DeleteWebhook removes the bot webhook. Long polling can then be used.
func (c *Client) DeleteWebhook(ctx context.Context, dropPending bool) error {
	return deleteWebhook(ctx, c.bot, dropPending)
}

// GetWebhookInfo returns the current webhook status from Telegram.
func (c *Client) GetWebhookInfo(ctx context.Context) (*botapi.WebhookInfo, error) {
	return getWebhookInfo(ctx, c.bot)
}

// SetWebhook registers a webhook using a short-lived Bot API client.
func SetWebhook(ctx context.Context, token string, cfg botapi.WebhookConfig) error {
	bot, err := webhookAPIBot(token, Options{SkipGetMe: true})
	if err != nil {
		return err
	}
	return setWebhook(ctx, bot, cfg, Options{})
}

// DeleteWebhook removes a webhook using a short-lived Bot API client.
func DeleteWebhook(ctx context.Context, token string, dropPending bool) error {
	bot, err := webhookAPIBot(token, Options{SkipGetMe: true})
	if err != nil {
		return err
	}
	return deleteWebhook(ctx, bot, dropPending)
}

// GetWebhookInfo fetches webhook status using a short-lived Bot API client.
func GetWebhookInfo(ctx context.Context, token string) (*botapi.WebhookInfo, error) {
	bot, err := webhookAPIBot(token, Options{SkipGetMe: true})
	if err != nil {
		return nil, err
	}
	return getWebhookInfo(ctx, bot)
}

func webhookAPIBot(token string, opts Options) (*tgbot.Bot, error) {
	opts.SkipGetMe = true
	return newBot(token, New(nil, nil), opts)
}

func setWebhook(ctx context.Context, bot *tgbot.Bot, cfg botapi.WebhookConfig, opts Options) error {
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
	params := &tgbot.SetWebhookParams{
		URL:                cfg.URL,
		IPAddress:          cfg.IPAddress,
		MaxConnections:     cfg.MaxConnections,
		AllowedUpdates:     allowed,
		DropPendingUpdates: cfg.DropPendingUpdates,
		SecretToken:        secret,
	}
	return callAPI(ctx, func() error {
		_, err := bot.SetWebhook(ctx, params)
		return err
	})
}

func deleteWebhook(ctx context.Context, bot *tgbot.Bot, dropPending bool) error {
	params := &tgbot.DeleteWebhookParams{DropPendingUpdates: dropPending}
	return callAPI(ctx, func() error {
		_, err := bot.DeleteWebhook(ctx, params)
		return err
	})
}

func getWebhookInfo(ctx context.Context, bot *tgbot.Bot) (*botapi.WebhookInfo, error) {
	var info *models.WebhookInfo
	err := callAPI(ctx, func() error {
		got, err := bot.GetWebhookInfo(ctx)
		if err != nil {
			return err
		}
		info = got
		return nil
	})
	if err != nil {
		return nil, err
	}
	if info == nil {
		return &botapi.WebhookInfo{}, nil
	}
	return &botapi.WebhookInfo{
		URL:                  info.URL,
		HasCustomCertificate: info.HasCustomCertificate,
		PendingUpdateCount:   info.PendingUpdateCount,
		IPAddress:            info.IPAddress,
		LastErrorDate:        int64(info.LastErrorDate),
		LastErrorMessage:     info.LastErrorMessage,
		MaxConnections:       info.MaxConnections,
		AllowedUpdates:       append([]string(nil), info.AllowedUpdates...),
	}, nil
}
