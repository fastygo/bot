// Package webapp validates Telegram Mini App initData and Login Widget hashes.
//
// Spec: https://core.telegram.org/bots/webapps#validating-data-received-via-the-mini-app
package webapp

import (
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	ErrEmptyToken = errors.New("webapp: empty bot token")
	ErrMalformed  = errors.New("webapp: malformed init data")
	ErrUnsigned   = errors.New("webapp: missing hash or signature")
	ErrInvalidMAC = errors.New("webapp: invalid hash or signature")
	ErrExpired    = errors.New("webapp: auth_date expired")
	ErrBadKey     = errors.New("webapp: invalid public key")
	ErrBadBotID   = errors.New("webapp: invalid bot id")
)

// Production and test Ed25519 public keys for third-party Mini App validation.
// https://core.telegram.org/bots/webapps#validating-data-for-third-party-use
const (
	PublicKeyHex     = "e7bf03a2fa4602af4580703d88dda5bb59f32ed8b02a56c187fe7d34caed242d"
	TestPublicKeyHex = "40055058a4ee38156a06562e52eece92a771bcd8346a8c4615cb7376eddf72ec"
)

// User is the Mini App / Login Widget user object.
type User struct {
	ID                    int64  `json:"id"`
	IsBot                 bool   `json:"is_bot,omitempty"`
	FirstName             string `json:"first_name"`
	LastName              string `json:"last_name,omitempty"`
	Username              string `json:"username,omitempty"`
	LanguageCode          string `json:"language_code,omitempty"`
	IsPremium             bool   `json:"is_premium,omitempty"`
	AddedToAttachmentMenu bool   `json:"added_to_attachment_menu,omitempty"`
	AllowsWriteToPM       bool   `json:"allows_write_to_pm,omitempty"`
	PhotoURL              string `json:"photo_url,omitempty"`
}

// Chat is the chat object from Mini App initData.
type Chat struct {
	ID       int64  `json:"id"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	Username string `json:"username,omitempty"`
	PhotoURL string `json:"photo_url,omitempty"`
}

// InitData is the verified Mini App payload.
type InitData struct {
	QueryID      string
	User         *User
	Receiver     *User
	Chat         *Chat
	ChatType     string
	ChatInstance string
	StartParam   string
	CanSendAfter int
	AuthDate     int64
	Hash         string
	Signature    string
}

// ValidateInitData checks HMAC-SHA256(key derived from "WebAppData"+token).
func ValidateInitData(initData, token string, now time.Time, maxAge time.Duration) (*InitData, error) {
	if token == "" {
		return nil, ErrEmptyToken
	}
	fields, err := parseFields(initData)
	if err != nil {
		return nil, err
	}
	hash := fields["hash"]
	if hash == "" {
		return nil, ErrUnsigned
	}
	check := cloneWithout(fields, "hash")
	expected := webAppHMAC(token, checkString(check))
	if subtle.ConstantTimeCompare([]byte(expected), []byte(strings.ToLower(hash))) != 1 {
		return nil, ErrInvalidMAC
	}
	data, err := decodeInitData(fields)
	if err != nil {
		return nil, err
	}
	if err := data.checkAuthDate(now, maxAge); err != nil {
		return nil, err
	}
	return data, nil
}

// ValidateInitDataSignature verifies third-party Ed25519 signatures.
func ValidateInitDataSignature(initData string, botID int64, publicKey ed25519.PublicKey, now time.Time, maxAge time.Duration) (*InitData, error) {
	if len(publicKey) != ed25519.PublicKeySize {
		return nil, ErrBadKey
	}
	if botID <= 0 {
		return nil, ErrBadBotID
	}
	fields, err := parseFields(initData)
	if err != nil {
		return nil, err
	}
	signature := fields["signature"]
	if signature == "" {
		return nil, ErrUnsigned
	}
	sig, err := decodeSignature(signature)
	if err != nil {
		return nil, ErrInvalidMAC
	}
	check := cloneWithout(fields, "hash", "signature")
	msg := strconv.FormatInt(botID, 10) + ":WebAppData\n" + checkString(check)
	if !ed25519.Verify(publicKey, []byte(msg), sig) {
		return nil, ErrInvalidMAC
	}
	data, err := decodeInitData(fields)
	if err != nil {
		return nil, err
	}
	if err := data.checkAuthDate(now, maxAge); err != nil {
		return nil, err
	}
	return data, nil
}

func (d *InitData) checkAuthDate(now time.Time, maxAge time.Duration) error {
	if maxAge <= 0 {
		return nil
	}
	if d.AuthDate < now.Add(-maxAge).Unix() {
		return ErrExpired
	}
	return nil
}

func parseFields(initData string) (map[string]string, error) {
	values, err := url.ParseQuery(initData)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	fields := make(map[string]string, len(values))
	for k, v := range values {
		if len(v) != 1 {
			return nil, fmt.Errorf("%w: field %q repeated", ErrMalformed, k)
		}
		if strings.ContainsAny(k, "=\n") || strings.ContainsRune(v[0], '\n') {
			return nil, fmt.Errorf("%w: field %q delimiter", ErrMalformed, k)
		}
		fields[k] = v[0]
	}
	return fields, nil
}

func cloneWithout(in map[string]string, drop ...string) map[string]string {
	skip := map[string]struct{}{}
	for _, d := range drop {
		skip[d] = struct{}{}
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		if _, ok := skip[k]; ok {
			continue
		}
		out[k] = v
	}
	return out
}

func checkString(fields map[string]string) string {
	keys := make([]string, 0, len(fields))
	for k := range fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := make([]string, len(keys))
	for i, k := range keys {
		lines[i] = k + "=" + fields[k]
	}
	return strings.Join(lines, "\n")
}

func webAppHMAC(token, dataCheckString string) string {
	secret := hmac.New(sha256.New, []byte("WebAppData"))
	_, _ = secret.Write([]byte(token))
	mac := hmac.New(sha256.New, secret.Sum(nil))
	_, _ = mac.Write([]byte(dataCheckString))
	return hex.EncodeToString(mac.Sum(nil))
}

func decodeSignature(signature string) ([]byte, error) {
	if strings.ContainsAny(signature, "\r\n") {
		return nil, ErrInvalidMAC
	}
	if strings.HasSuffix(signature, "=") {
		return base64.URLEncoding.Strict().DecodeString(signature)
	}
	return base64.RawURLEncoding.Strict().DecodeString(signature)
}

func decodeInitData(fields map[string]string) (*InitData, error) {
	d := &InitData{
		QueryID:      fields["query_id"],
		ChatType:     fields["chat_type"],
		ChatInstance: fields["chat_instance"],
		StartParam:   fields["start_param"],
		Hash:         fields["hash"],
		Signature:    fields["signature"],
	}
	auth, ok := fields["auth_date"]
	if !ok {
		return nil, fmt.Errorf("%w: missing auth_date", ErrMalformed)
	}
	n, err := strconv.ParseInt(auth, 10, 64)
	if err != nil {
		return nil, fmt.Errorf("%w: auth_date", ErrMalformed)
	}
	d.AuthDate = n
	if v, ok := fields["can_send_after"]; ok {
		csa, err := strconv.Atoi(v)
		if err != nil {
			return nil, fmt.Errorf("%w: can_send_after", ErrMalformed)
		}
		d.CanSendAfter = csa
	}
	if v, ok := fields["user"]; ok {
		var u User
		if err := json.Unmarshal([]byte(v), &u); err != nil {
			return nil, fmt.Errorf("%w: user", ErrMalformed)
		}
		d.User = &u
	}
	if v, ok := fields["receiver"]; ok {
		var u User
		if err := json.Unmarshal([]byte(v), &u); err != nil {
			return nil, fmt.Errorf("%w: receiver", ErrMalformed)
		}
		d.Receiver = &u
	}
	if v, ok := fields["chat"]; ok {
		var c Chat
		if err := json.Unmarshal([]byte(v), &c); err != nil {
			return nil, fmt.Errorf("%w: chat", ErrMalformed)
		}
		d.Chat = &c
	}
	return d, nil
}

// SignInitData is a test helper that builds a valid initData query for token.
func SignInitData(token string, pairs map[string]string) string {
	check := cloneWithout(pairs, "hash")
	pairs["hash"] = webAppHMAC(token, checkString(check))
	vals := url.Values{}
	for k, v := range pairs {
		vals.Set(k, v)
	}
	return vals.Encode()
}
