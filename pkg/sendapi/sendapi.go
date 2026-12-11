// Package sendapi is an inbound authenticated HTTP API to request a send.
package sendapi

import (
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/fastygo/bot/pkg/delivery"
	"github.com/fastygo/bot/pkg/httpsig"
)

const maxBody = 1 << 20

// Sender delivers a portable message to an internal user id.
type Sender interface {
	Deliver(r *http.Request, userID string, msg delivery.Message) error
}

// RouterSender adapts delivery.Router.
type RouterSender struct{ *delivery.Router }

// Deliver implements Sender.
func (s RouterSender) Deliver(r *http.Request, userID string, msg delivery.Message) error {
	return s.Router.Deliver(r.Context(), userID, msg)
}

type idemRecord struct {
	status int
	body   []byte
	exp    time.Time
}

// MemoryIdempotency is an in-process idempotency-key cache.
type MemoryIdempotency struct {
	mu   sync.Mutex
	ttl  time.Duration
	data map[string]idemRecord
}

// NewMemoryIdempotency returns an in-memory IdempotencyStore that keeps responses for ttl.
func NewMemoryIdempotency(ttl time.Duration) *MemoryIdempotency {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	return &MemoryIdempotency{ttl: ttl, data: make(map[string]idemRecord)}
}

// Get returns a stored response for key.
func (m *MemoryIdempotency) Get(key string) (status int, body []byte, ok bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, found := m.data[key]
	if !found || time.Now().After(rec.exp) {
		return 0, nil, false
	}
	return rec.status, rec.body, true
}

// Put stores the response for key.
func (m *MemoryIdempotency) Put(key string, status int, body []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = idemRecord{status: status, body: append([]byte(nil), body...), exp: time.Now().Add(m.ttl)}
}

// IdempotencyStore remembers responses by Idempotency-Key.
type IdempotencyStore interface {
	Get(key string) (status int, body []byte, ok bool)
	Put(key string, status int, body []byte)
}

// Config is opt-in inbound send authentication.
type Config struct {
	HMACSecret  []byte
	BearerToken string
	Window      time.Duration
	Sender      Sender
	Idem        IdempotencyStore
}

type requestBody struct {
	UserID  string `json:"user_id"`
	ChatID  int64  `json:"chat_id,omitempty"`
	Text    string `json:"text"`
	Title   string `json:"title,omitempty"`
	Channel string `json:"channel,omitempty"`
	HTML    bool   `json:"html,omitempty"`
}

// Handler serves POST /v1/send.
func Handler(cfg Config) http.Handler {
	if cfg.Window <= 0 {
		cfg.Window = 5 * time.Minute
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/send", func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxBody+1))
		if err != nil || len(body) > maxBody {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if err := authorize(r, body, cfg); err != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		key := r.Header.Get("Idempotency-Key")
		if key != "" && cfg.Idem != nil {
			if st, cached, ok := cfg.Idem.Get(key); ok {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(st)
				_, _ = w.Write(cached)
				return
			}
		}
		var req requestBody
		if err := json.Unmarshal(body, &req); err != nil || req.UserID == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if cfg.Sender == nil {
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
			return
		}
		msg := delivery.Message{UserID: req.UserID, ChatID: req.ChatID, Text: req.Text, Title: req.Title, HTML: req.HTML}
		if err := cfg.Sender.Deliver(r, req.UserID, msg); err != nil {
			http.Error(w, "delivery failed", http.StatusBadGateway)
			return
		}
		resp := []byte(`{"ok":true}`)
		if key != "" && cfg.Idem != nil {
			cfg.Idem.Put(key, http.StatusOK, resp)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(resp)
	})
	return mux
}

func authorize(r *http.Request, body []byte, cfg Config) error {
	auth := r.Header.Get("Authorization")
	if cfg.BearerToken != "" && strings.HasPrefix(auth, "Bearer ") {
		got := strings.TrimPrefix(auth, "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(cfg.BearerToken)) == 1 {
			return nil
		}
		return httpsig.ErrBadSignature
	}
	if len(cfg.HMACSecret) > 0 {
		return httpsig.VerifyRequest(r, cfg.HMACSecret, body, time.Now(), cfg.Window)
	}
	return httpsig.ErrNoSecret
}
