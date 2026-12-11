package webapp

import (
	"context"
	"encoding/hex"
	"net/http"
	"strings"
	"time"
)

type ctxKey int

const userKey ctxKey = 1

// UserFromContext returns the Mini App user verified by Middleware.
func UserFromContext(ctx context.Context) (*User, bool) {
	u, ok := ctx.Value(userKey).(*User)
	return u, ok && u != nil
}

func withUser(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, userKey, u)
}

// MiddlewareConfig is opt-in Mini App auth for HTTP handlers.
type MiddlewareConfig struct {
	Token  string
	MaxAge time.Duration
	// Header is the header carrying initData. Default: X-Telegram-Init-Data.
	Header string
	// Also accept initData from ?initData= when true.
	AllowQuery bool
}

// Middleware validates initData and injects *User into the request context.
func Middleware(cfg MiddlewareConfig, next http.Handler) http.Handler {
	header := cfg.Header
	if header == "" {
		header = "X-Telegram-Init-Data"
	}
	maxAge := cfg.MaxAge
	if maxAge == 0 {
		maxAge = 24 * time.Hour
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := r.Header.Get(header)
		if raw == "" && cfg.AllowQuery {
			raw = r.URL.Query().Get("initData")
		}
		if raw == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		data, err := ValidateInitData(raw, cfg.Token, time.Now(), maxAge)
		if err != nil || data.User == nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(withUser(r.Context(), data.User)))
	})
}

// ParsePublicKeyHex decodes a 32-byte Ed25519 public key from hex.
func ParsePublicKeyHex(h string) ([]byte, error) {
	b, err := hex.DecodeString(strings.TrimSpace(h))
	if err != nil {
		return nil, err
	}
	if len(b) != 32 {
		return nil, ErrBadKey
	}
	return b, nil
}
