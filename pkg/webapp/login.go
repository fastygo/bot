package webapp

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// LoginAuth is a verified Telegram Login Widget payload.
// https://core.telegram.org/widgets/login#checking-authorization
type LoginAuth struct {
	ID        int64
	FirstName string
	LastName  string
	Username  string
	PhotoURL  string
	AuthDate  int64
	Hash      string
}

// ValidateLoginWidget checks the Login Widget hash (SHA256(token) as HMAC key).
func ValidateLoginWidget(values url.Values, token string, now time.Time, maxAge time.Duration) (*LoginAuth, error) {
	if token == "" {
		return nil, ErrEmptyToken
	}
	if values == nil {
		return nil, ErrMalformed
	}
	hash := values.Get("hash")
	if hash == "" {
		return nil, ErrUnsigned
	}
	fields := map[string]string{}
	for k, vs := range values {
		if k == "hash" || len(vs) == 0 {
			continue
		}
		fields[k] = vs[0]
	}
	secret := sha256.Sum256([]byte(token))
	mac := hmac.New(sha256.New, secret[:])
	_, _ = mac.Write([]byte(checkString(fields)))
	expected := hex.EncodeToString(mac.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(strings.ToLower(hash)), []byte(expected)) != 1 {
		return nil, ErrInvalidMAC
	}
	id, err := strconv.ParseInt(fields["id"], 10, 64)
	if err != nil {
		return nil, ErrMalformed
	}
	authDate, err := strconv.ParseInt(fields["auth_date"], 10, 64)
	if err != nil {
		return nil, ErrMalformed
	}
	out := &LoginAuth{
		ID:        id,
		FirstName: fields["first_name"],
		LastName:  fields["last_name"],
		Username:  fields["username"],
		PhotoURL:  fields["photo_url"],
		AuthDate:  authDate,
		Hash:      hash,
	}
	if maxAge > 0 && authDate < now.Add(-maxAge).Unix() {
		return nil, ErrExpired
	}
	return out, nil
}

// SignLoginWidget is a test helper that fills hash for the given fields.
func SignLoginWidget(token string, fields map[string]string) url.Values {
	secret := sha256.Sum256([]byte(token))
	mac := hmac.New(sha256.New, secret[:])
	_, _ = mac.Write([]byte(checkString(fields)))
	vals := url.Values{}
	for k, v := range fields {
		vals.Set(k, v)
	}
	vals.Set("hash", hex.EncodeToString(mac.Sum(nil)))
	return vals
}
