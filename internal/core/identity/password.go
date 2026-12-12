package identity

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

// Password sign-in: a named account (e.g. admin) whose password opens the owner's session, like the host token. Only
// an argon2id hash is stored. Accounts are set and removed on the server only (`bot password set NAME`,
// password on stdin), never over HTTP.

// argon2id parameters: OWASP's minimum (19 MiB, 2 passes, 1 lane).
const (
	argonTime    = 2
	argonMemory  = 19 * 1024
	argonThreads = 1
	argonKeyLen  = 32
	argonSaltLen = 16

	// MinPasswordLen and MaxPasswordLen bound a password (bytes of UTF-8 text).
	MinPasswordLen = 8
	MaxPasswordLen = 256
)

// Password errors.
var (
	ErrNotFound    = errors.New("identity: not found")
	ErrBadUsername = errors.New("username must be 1-32 characters: a-z, 0-9, dot, dash, underscore")
	ErrBadPassword = fmt.Errorf("password must be %d-%d characters", MinPasswordLen, MaxPasswordLen)
)

var usernameRe = regexp.MustCompile(`^[a-z0-9._-]{1,32}$`)

// dummyHash is checked when the account does not exist, so a missing user costs the same time as a wrong password.
var dummyHash = encodeArgon([]byte("smartycab-dummy-salt"), []byte("smartycab-dummy-password"))

func encodeArgon(salt, password []byte) string {
	key := argon2.IDKey(password, salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads, b64.EncodeToString(salt), b64.EncodeToString(key))
}

// verifyArgon checks password against a PHC string written by encodeArgon (any m, t, p).
func verifyArgon(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" || parts[2] != fmt.Sprintf("v=%d", argon2.Version) {
		return false
	}
	var m uint32
	var t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil || m == 0 || t == 0 || p == 0 || m > 256*1024 || t > 16 {
		return false
	}
	b64 := base64.RawStdEncoding
	salt, err1 := b64.DecodeString(parts[4])
	want, err2 := b64.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got := argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// SetPassword creates the account or replaces its password. Existing sessions stay (rotate the host token to end them).
func (s *Service) SetPassword(ctx context.Context, username, password string) error {
	if !usernameRe.MatchString(username) {
		return ErrBadUsername
	}
	if n := utf8.RuneCountInString(password); n < MinPasswordLen || len(password) > MaxPasswordLen {
		return ErrBadPassword
	}
	salt := make([]byte, argonSaltLen)
	if _, err := io.ReadFull(s.Rand, salt); err != nil {
		return err
	}
	return s.Store.SetPassword(ctx, username, encodeArgon(salt, []byte(password)), s.now())
}

// DeletePassword removes the account; ErrNotFound when there is none.
func (s *Service) DeletePassword(ctx context.Context, username string) error {
	ok, err := s.Store.DeletePassword(ctx, username)
	if err == nil && !ok {
		return ErrNotFound
	}
	return err
}

// LoginPassword opens a session for a username and password (browser login). Every refusal is ErrUnauthorized.
func (s *Service) LoginPassword(ctx context.Context, username, password string) (Opened, error) {
	if !usernameRe.MatchString(username) || len(password) > MaxPasswordLen {
		verifyArgon(dummyHash, password)
		return Opened{}, ErrUnauthorized
	}
	hash, err := s.Store.PasswordHash(ctx, username)
	if err != nil {
		return Opened{}, err
	}
	if hash == "" {
		verifyArgon(dummyHash, password)
		return Opened{}, ErrUnauthorized
	}
	if !verifyArgon(hash, password) {
		return Opened{}, ErrUnauthorized
	}
	return s.open(ctx, s.OwnerID, ViaLogin)
}
