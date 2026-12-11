// Package botclient is a small Bot API client and bot server: it calls /bot<token>/<method> on the messenger (or any
// Telegram-compatible server) and receives updates by webhook on its own port or by long polling. Plain Go, no
// framework: a bot process needs nothing else.
package botclient

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/fastygo/bot/pkg/botapi"
)

// Client calls Bot API methods.
type Client struct {
	BaseURL string // e.g. http://127.0.0.1:18140
	Token   string
	HTTP    *http.Client
}

// APIError is a refused call.
type APIError struct {
	Method      string
	Code        int
	Description string
}

func (e *APIError) Error() string { return fmt.Sprintf("%s: %d %s", e.Method, e.Code, e.Description) }

var tokenRe = regexp.MustCompile(`(\d+):[A-Za-z0-9_-]{20,}`)

// Redact hides bot tokens in s.
func Redact(s string) string { return tokenRe.ReplaceAllString(s, "$1:***") }

// Call runs method with params (any JSON-marshalable value) and decodes the result into out (may be nil).
func (c *Client) Call(ctx context.Context, method string, params, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	if params == nil {
		body = []byte("{}")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.BaseURL, "/")+"/bot"+c.Token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New(Redact(err.Error()))
	}
	req.Header.Set("Content-Type", "application/json")
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 70 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return errors.New(Redact(err.Error()))
	}
	defer func() { _ = res.Body.Close() }()
	var r botapi.Response
	if err := json.NewDecoder(res.Body).Decode(&r); err != nil {
		return fmt.Errorf("%s: bad answer (HTTP %d)", method, res.StatusCode)
	}
	if !r.OK {
		return &APIError{Method: method, Code: r.ErrorCode, Description: r.Description}
	}
	if out != nil {
		return json.Unmarshal(r.Result, out)
	}
	return nil
}

// Handler handles one update.
type Handler func(ctx context.Context, u botapi.Update)

// Options configure Serve.
type Options struct {
	Port int
	// Mode: "webhook" (default; the messenger posts to http://127.0.0.1:<port>/webhook) or "poll" (getUpdates).
	Mode    string
	Handler Handler
	Log     *slog.Logger
	// Status adds fields to GET /healthz.
	Status func() map[string]any
}

// Serve runs the bot server until ctx ends: GET /healthz on its own port, and updates by webhook or polling.
func Serve(ctx context.Context, c *Client, o Options) error {
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	var me botapi.User
	if err := c.Call(ctx, "getMe", nil, &me); err != nil {
		return fmt.Errorf("getMe: %w", err)
	}
	if o.Mode == "" {
		o.Mode = "webhook"
	}
	var handled atomic.Int64
	secret := randomSecret()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		st := map[string]any{"status": "ok", "bot": me.Username, "bot_id": me.ID, "mode": o.Mode, "updates_handled": handled.Load()}
		if o.Status != nil {
			for k, v := range o.Status() {
				st[k] = v
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(st)
	})
	run := func(u botapi.Update) {
		handled.Add(1)
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Error("handler panic", "update_id", u.UpdateID, "panic", fmt.Sprint(r))
				}
			}()
			o.Handler(context.WithoutCancel(ctx), u)
		}()
	}
	if o.Mode == "webhook" {
		mux.HandleFunc("POST /webhook", func(w http.ResponseWriter, r *http.Request) {
			if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Telegram-Bot-Api-Secret-Token")), []byte(secret)) != 1 {
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			var u botapi.Update
			if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&u); err != nil {
				http.Error(w, "bad update", http.StatusBadRequest)
				return
			}
			run(u)
			w.WriteHeader(http.StatusOK)
		})
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(o.Port)))
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	log.Info("bot server started", "bot", "@"+me.Username, "port", o.Port, "mode", o.Mode)
	defer func() {
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()

	if o.Mode == "webhook" {
		url := "http://127.0.0.1:" + strconv.Itoa(o.Port) + "/webhook"
		if err := c.Call(ctx, "setWebhook", map[string]any{"url": url, "secret_token": secret}, nil); err != nil {
			return fmt.Errorf("setWebhook: %w", err)
		}
		log.Info("webhook set", "url", url)
		<-ctx.Done()
		dctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = c.Call(dctx, "deleteWebhook", map[string]any{}, nil) // queue updates until the next start
		log.Info("bot server stopped")
		return nil
	}

	_ = c.Call(ctx, "deleteWebhook", map[string]any{}, nil)
	var offset int64
	backoff := time.Second
	for ctx.Err() == nil {
		var ups []botapi.Update
		err := c.Call(ctx, "getUpdates", map[string]any{"offset": offset, "timeout": 30}, &ups)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			log.Warn("getUpdates failed", "error", err.Error(), "retry_in", backoff.String())
			select {
			case <-time.After(backoff):
			case <-ctx.Done():
			}
			backoff = min(backoff*2, 30*time.Second)
			continue
		}
		backoff = time.Second
		for _, u := range ups {
			if u.UpdateID >= offset {
				offset = u.UpdateID + 1
			}
			run(u)
		}
	}
	log.Info("bot server stopped")
	return nil
}

func randomSecret() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}
