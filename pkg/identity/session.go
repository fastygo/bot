package identity

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

var (
	ErrNoAuth      = errors.New("identity: missing session")
	ErrBadAuth     = errors.New("identity: invalid session")
	ErrExpiredAuth = errors.New("identity: session expired")
	ErrEmptySecret = errors.New("identity: empty HMAC secret")
)

const (
	// CookieName is the default session cookie for PWA/local chat.
	CookieName = "fastygo_bot_session"
	// DefaultTTL is used when Issue is called with ttl<=0.
	DefaultTTL = 30 * 24 * time.Hour
)

// Session is the authenticated PWA/local principal.
type Session struct {
	UserID UserID `json:"uid"`
	ChatID int64  `json:"cid"`
	Exp    int64  `json:"exp"`
	Nonce  string `json:"n"`
}

// Authenticator issues and verifies HMAC-SHA256 session tokens.
// Tokens are suitable as HttpOnly cookies or Authorization: Bearer values.
// Secrets are never logged.
type Authenticator struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

// NewAuthenticator returns an HMAC session authenticator. secret must not be empty; ttl <= 0 uses DefaultTTL.
func NewAuthenticator(secret []byte, ttl time.Duration) (*Authenticator, error) {
	if len(secret) == 0 {
		return nil, ErrEmptySecret
	}
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	return &Authenticator{secret: secret, ttl: ttl, now: time.Now}, nil
}

// Issue returns a compact token for ident.
func (a *Authenticator) Issue(ident Identity) (string, Session, error) {
	if a == nil || len(a.secret) == 0 {
		return "", Session{}, ErrEmptySecret
	}
	s := Session{
		UserID: ident.UserID,
		ChatID: ident.ChatID,
		Exp:    a.now().Add(a.ttl).Unix(),
		Nonce:  string(NewUserID())[:16],
	}
	tok, err := a.sign(s)
	return tok, s, err
}

func (a *Authenticator) sign(s Session) (string, error) {
	payload, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, a.secret)
	_, _ = mac.Write(payload)
	sum := mac.Sum(nil)
	return base64.RawURLEncoding.EncodeToString(payload) + "." + base64.RawURLEncoding.EncodeToString(sum), nil
}

// Verify checks a token and returns the session.
func (a *Authenticator) Verify(token string) (Session, error) {
	if a == nil || len(a.secret) == 0 {
		return Session{}, ErrEmptySecret
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return Session{}, ErrNoAuth
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return Session{}, ErrBadAuth
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Session{}, ErrBadAuth
	}
	want, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Session{}, ErrBadAuth
	}
	mac := hmac.New(sha256.New, a.secret)
	_, _ = mac.Write(payload)
	if !hmac.Equal(mac.Sum(nil), want) {
		return Session{}, ErrBadAuth
	}
	var s Session
	if err := json.Unmarshal(payload, &s); err != nil {
		return Session{}, ErrBadAuth
	}
	if s.Exp > 0 && a.now().Unix() > s.Exp {
		return Session{}, ErrExpiredAuth
	}
	if s.UserID == "" || s.ChatID == 0 {
		return Session{}, ErrBadAuth
	}
	return s, nil
}

// SessionFromRequest reads Authorization: Bearer or the session cookie.
// Query parameters such as ?user= are never trusted.
func (a *Authenticator) SessionFromRequest(r *http.Request) (Session, error) {
	if r == nil {
		return Session{}, ErrNoAuth
	}
	if h := r.Header.Get("Authorization"); strings.HasPrefix(strings.ToLower(h), "bearer ") {
		return a.Verify(strings.TrimSpace(h[7:]))
	}
	if c, err := r.Cookie(CookieName); err == nil {
		return a.Verify(c.Value)
	}
	return Session{}, ErrNoAuth
}

// SetCookie writes the session cookie. Secure is left to the caller (HTTPS).
func SetCookie(w http.ResponseWriter, token string, ttl time.Duration, secure bool) {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   secure,
	})
}

// WriteUnauthorized is a helper for chat HTTP handlers.
func WriteUnauthorized(w http.ResponseWriter, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusUnauthorized)
	msg := "unauthorized"
	if err != nil {
		msg = err.Error()
	}
	_, _ = fmt.Fprintf(w, `{"ok":false,"error_code":401,"description":%q}`, msg)
}
