package messenger

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"io"
	"regexp"
	"strconv"
	"strings"
)

// Bot tokens have the Telegram shape "<bot id>:<secret>"; the secret is 32 random bytes, base64url. Only
// HashToken(token) is stored.

// NewToken returns a fresh token for bot id, reading randomness from r.
func NewToken(id int64, r io.Reader) (string, error) {
	b := make([]byte, 32)
	if _, err := io.ReadFull(r, b); err != nil {
		return "", err
	}
	return strconv.FormatInt(id, 10) + ":" + base64.RawURLEncoding.EncodeToString(b), nil
}

// HashToken is the stored form of a bot token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// SplitToken returns the bot id of a well-formed token.
func SplitToken(token string) (int64, bool) {
	idPart, secret, ok := strings.Cut(token, ":")
	if !ok || len(secret) < 20 || strings.ContainsAny(secret, ":/ ") {
		return 0, false
	}
	id, err := strconv.ParseInt(idPart, 10, 64)
	return id, err == nil && id > 0
}

// TokenMatches compares a token against a stored hash in constant time.
func TokenMatches(token, hash string) bool {
	return hash != "" && subtle.ConstantTimeCompare([]byte(HashToken(token)), []byte(hash)) == 1
}

var usernameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{3,31}$`)

// ValidUsername is Telegram's rule: 5–32 characters, Latin letters, digits and underscores, starting with a letter.
func ValidUsername(u string) bool { return usernameRe.MatchString(u) }

// ValidBotUsername also requires the "bot" suffix (any case), as BotFather does.
func ValidBotUsername(u string) bool {
	return ValidUsername(u) && strings.HasSuffix(strings.ToLower(u), "bot")
}

// RedactToken replaces every bot token in s with "<id>:***" (for logs and errors).
func RedactToken(s string) string {
	return tokenRe.ReplaceAllString(s, "$1:***")
}

var tokenRe = regexp.MustCompile(`(\d+):[A-Za-z0-9_-]{20,}`)
