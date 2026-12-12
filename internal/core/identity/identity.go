// Package identity is who may use the messenger: the owner's host token, one-time tickets bought with it (or issued
// by the CLI for any user) and the sessions those tickets (or browser login) open. Same model as fastygo/smartycab
// (ADR 0003/0005), plus a user id on tickets and sessions. Plain Go; storage is the Store port.
//
// Only SHA-256 hashes are stored. The raw host token exists once, in the output of `bot token new`; raw tickets and
// session values exist only in the response that hands them out.
package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"time"
)

const (
	// TicketTTL is how long a ticket can be exchanged for a session.
	TicketTTL = 60 * time.Second
	// CLITicketTTL is the lifetime of a ticket printed by `bot login-url` (a human has to click it).
	CLITicketTTL = 10 * time.Minute
	// SessionIdle is how long a session lives without a request; each request extends it.
	SessionIdle = 12 * time.Hour

	hostTokenPrefix = "fbh_"
	ticketPrefix    = "tkt_"
	sessionPrefix   = "ses_"
)

// ErrUnauthorized is every refusal: no, wrong, used or expired credential. Callers never learn which.
var ErrUnauthorized = errors.New("identity: unauthorized")

// Via says how a session was opened.
type Via string

const (
	ViaTicket Via = "ticket"
	ViaLogin  Via = "login"
)

// Session is a stored session, without its value.
type Session struct {
	UserID     int64
	Via        Via
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
}

// Ticket is a freshly issued ticket.
type Ticket struct {
	Value     string
	ExpiresAt time.Time
}

// Opened is a freshly opened session with its raw value (the cookie).
type Opened struct {
	Value   string
	Session Session
}

// Store keeps hashes. Implementation: store (SQL via Laravel Go).
type Store interface {
	// ReplaceHostToken stores the new hash and deletes every ticket and session, in one step.
	ReplaceHostToken(ctx context.Context, hash string, now time.Time) error
	// HostTokenHash returns "" when no token was ever created.
	HostTokenHash(ctx context.Context) (string, error)
	InsertTicket(ctx context.Context, hash string, userID int64, now, expiresAt time.Time) error
	// ConsumeTicket deletes the ticket and returns its user when it existed and was unexpired at now.
	ConsumeTicket(ctx context.Context, hash string, now time.Time) (int64, bool, error)
	InsertSession(ctx context.Context, hash string, s Session) error
	// FindSession returns only a session unexpired at now.
	FindSession(ctx context.Context, hash string, now time.Time) (Session, bool, error)
	TouchSession(ctx context.Context, hash string, lastSeenAt, expiresAt time.Time) error
	DeleteSession(ctx context.Context, hash string) error

	// SetPassword stores (or replaces) an account's argon2id hash.
	SetPassword(ctx context.Context, username, hash string, now time.Time) error
	// PasswordHash returns "" when there is no such account.
	PasswordHash(ctx context.Context, username string) (string, error)
	DeletePassword(ctx context.Context, username string) (bool, error)
}

// Service implements the identity rules on a Store. OwnerID is the messenger user the host token stands for.
type Service struct {
	Store   Store
	OwnerID int64
	Now     func() time.Time
	Rand    io.Reader
}

// New returns a Service with the real clock and crypto/rand.
func New(store Store, ownerID int64) *Service {
	return &Service{Store: store, OwnerID: ownerID, Now: time.Now, Rand: rand.Reader}
}

// Hash is the stored form of a token, ticket or session value.
func Hash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func (s *Service) now() time.Time { return s.Now().UTC() }

func (s *Service) random(prefix string) (string, error) {
	b := make([]byte, 32)
	if _, err := io.ReadFull(s.Rand, b); err != nil {
		return "", err
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// NewHostToken creates the host token, replacing the old one and ending every session and ticket. The returned value
// is never stored; show it once.
func (s *Service) NewHostToken(ctx context.Context) (string, error) {
	tok, err := s.random(hostTokenPrefix)
	if err != nil {
		return "", err
	}
	if err := s.Store.ReplaceHostToken(ctx, Hash(tok), s.now()); err != nil {
		return "", err
	}
	return tok, nil
}

func (s *Service) checkHostToken(ctx context.Context, token string) error {
	if !strings.HasPrefix(token, hostTokenPrefix) {
		return ErrUnauthorized
	}
	want, err := s.Store.HostTokenHash(ctx)
	if err != nil {
		return err
	}
	if want == "" || subtle.ConstantTimeCompare([]byte(Hash(token)), []byte(want)) != 1 {
		return ErrUnauthorized
	}
	return nil
}

// CheckHostToken reports whether token is the current host token (API and CLI clients use it as a Bearer).
func (s *Service) CheckHostToken(ctx context.Context, token string) error {
	return s.checkHostToken(ctx, token)
}

// IssueTicket trades the host token for a one-time ticket of the owner.
func (s *Service) IssueTicket(ctx context.Context, hostToken string) (Ticket, error) {
	if err := s.checkHostToken(ctx, hostToken); err != nil {
		return Ticket{}, err
	}
	return s.ticket(ctx, s.OwnerID, TicketTTL)
}

// TicketFor issues a ticket for any user. Only the CLI calls it (whoever runs the CLI owns the database).
func (s *Service) TicketFor(ctx context.Context, userID int64) (Ticket, error) {
	return s.ticket(ctx, userID, CLITicketTTL)
}

func (s *Service) ticket(ctx context.Context, userID int64, ttl time.Duration) (Ticket, error) {
	v, err := s.random(ticketPrefix)
	if err != nil {
		return Ticket{}, err
	}
	now := s.now()
	t := Ticket{Value: v, ExpiresAt: now.Add(ttl)}
	if err := s.Store.InsertTicket(ctx, Hash(v), userID, now, t.ExpiresAt); err != nil {
		return Ticket{}, err
	}
	return t, nil
}

// OpenSession consumes a ticket and opens a session for its user.
func (s *Service) OpenSession(ctx context.Context, ticket string) (Opened, error) {
	if !strings.HasPrefix(ticket, ticketPrefix) {
		return Opened{}, ErrUnauthorized
	}
	uid, ok, err := s.Store.ConsumeTicket(ctx, Hash(ticket), s.now())
	if err != nil {
		return Opened{}, err
	}
	if !ok {
		return Opened{}, ErrUnauthorized
	}
	return s.open(ctx, uid, ViaTicket)
}

// Login opens an owner session with the host token itself (browser login).
func (s *Service) Login(ctx context.Context, hostToken string) (Opened, error) {
	if err := s.checkHostToken(ctx, hostToken); err != nil {
		return Opened{}, err
	}
	return s.open(ctx, s.OwnerID, ViaLogin)
}

func (s *Service) open(ctx context.Context, userID int64, via Via) (Opened, error) {
	v, err := s.random(sessionPrefix)
	if err != nil {
		return Opened{}, err
	}
	now := s.now()
	sess := Session{UserID: userID, Via: via, CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(SessionIdle)}
	if err := s.Store.InsertSession(ctx, Hash(v), sess); err != nil {
		return Opened{}, err
	}
	return Opened{Value: v, Session: sess}, nil
}

// Authenticate checks a session value and extends its idle window.
func (s *Service) Authenticate(ctx context.Context, session string) (Session, error) {
	if !strings.HasPrefix(session, sessionPrefix) {
		return Session{}, ErrUnauthorized
	}
	h, now := Hash(session), s.now()
	sess, ok, err := s.Store.FindSession(ctx, h, now)
	if err != nil {
		return Session{}, err
	}
	if !ok {
		return Session{}, ErrUnauthorized
	}
	sess.LastSeenAt, sess.ExpiresAt = now, now.Add(SessionIdle)
	if err := s.Store.TouchSession(ctx, h, sess.LastSeenAt, sess.ExpiresAt); err != nil {
		return Session{}, err
	}
	return sess, nil
}

// Logout ends a session; an unknown value is not an error.
func (s *Service) Logout(ctx context.Context, session string) error {
	if session == "" {
		return nil
	}
	return s.Store.DeleteSession(ctx, Hash(session))
}
