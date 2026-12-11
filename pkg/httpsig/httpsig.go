// Package httpsig signs and verifies HMAC-SHA256 HTTP bodies.
//
// The MAC is HMAC-SHA256(secret, timestamp + "." + body). Timestamp is Unix
// seconds. Signature comparison is constant-time. Secrets are never logged.
package httpsig

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	HeaderTimestamp = "X-Bot-Timestamp"
	HeaderSignature = "X-Bot-Signature"
)

var (
	ErrMissingHeaders = errors.New("httpsig: missing timestamp or signature")
	ErrBadTimestamp   = errors.New("httpsig: bad timestamp")
	ErrReplay         = errors.New("httpsig: timestamp outside replay window")
	ErrBadSignature   = errors.New("httpsig: bad signature")
	ErrNoSecret       = errors.New("httpsig: empty secret")
)

// Sign returns the hex HMAC for ts and body.
func Sign(secret []byte, ts time.Time, body []byte) (string, error) {
	if len(secret) == 0 {
		return "", ErrNoSecret
	}
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(strconv.FormatInt(ts.Unix(), 10)))
	_, _ = mac.Write([]byte{'.'})
	_, _ = mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil)), nil
}

// Verify checks headers against body. window is the allowed |now - ts| skew.
func Verify(secret []byte, tsHeader, sigHeader string, body []byte, now time.Time, window time.Duration) error {
	if len(secret) == 0 {
		return ErrNoSecret
	}
	if tsHeader == "" || sigHeader == "" {
		return ErrMissingHeaders
	}
	unix, err := strconv.ParseInt(strings.TrimSpace(tsHeader), 10, 64)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrBadTimestamp, err)
	}
	ts := time.Unix(unix, 0)
	if window <= 0 {
		window = 5 * time.Minute
	}
	delta := now.Sub(ts)
	if delta < 0 {
		delta = -delta
	}
	if delta > window {
		return ErrReplay
	}
	expected, err := Sign(secret, ts, body)
	if err != nil {
		return err
	}
	got := strings.TrimSpace(strings.ToLower(sigHeader))
	if !hmac.Equal([]byte(got), []byte(expected)) {
		return ErrBadSignature
	}
	return nil
}

// SetHeaders writes timestamp and signature onto h.
func SetHeaders(h http.Header, secret []byte, ts time.Time, body []byte) error {
	sig, err := Sign(secret, ts, body)
	if err != nil {
		return err
	}
	h.Set(HeaderTimestamp, strconv.FormatInt(ts.Unix(), 10))
	h.Set(HeaderSignature, sig)
	return nil
}

// VerifyRequest reads the body (already slupred) and headers.
func VerifyRequest(r *http.Request, secret []byte, body []byte, now time.Time, window time.Duration) error {
	return Verify(secret, r.Header.Get(HeaderTimestamp), r.Header.Get(HeaderSignature), body, now, window)
}
