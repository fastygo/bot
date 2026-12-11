// Package runner defines the data-blind Bot Runner HTTPS tool surface.
// One Runner instance + bot token per tenant/user (BotFather-shaped).
package runner

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/fastygo/bot/pkg/envelope"
)

// ErrUnauthorized is returned for a missing or wrong bearer token.
var ErrUnauthorized = errors.New("runner: unauthorized")

// Store is a blind blob store (Git-backed in production).
type Store interface {
	Put(env envelope.Envelope) error
	Head() (envelope.Envelope, bool, error)
	Get(id string) (envelope.Envelope, bool, error)
}

// MemoryStore is an in-process store for tests and local demos.
type MemoryStore struct {
	mu   sync.Mutex
	byID map[string]envelope.Envelope
	head string
}

// NewMemoryStore returns an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{byID: make(map[string]envelope.Envelope)}
}

// Put stores env and makes it the head.
func (s *MemoryStore) Put(env envelope.Envelope) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.byID[env.ID] = env
	s.head = env.ID
	return nil
}

// Head returns the latest envelope.
func (s *MemoryStore) Head() (envelope.Envelope, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.head == "" {
		return envelope.Envelope{}, false, nil
	}
	e, ok := s.byID[s.head]
	return e, ok, nil
}

// Get returns the envelope with id.
func (s *MemoryStore) Get(id string) (envelope.Envelope, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.byID[id]
	return e, ok, nil
}

// Server is a minimal blind HTTPS API. It must not decrypt bodies.
type Server struct {
	Token string
	Store Store
	mux   *http.ServeMux
}

// NewServer returns a blind runner API authorized by token.
func NewServer(token string, store Store) *Server {
	s := &Server{Token: token, Store: store, mux: http.NewServeMux()}
	s.mux.HandleFunc("POST /v1/push", s.handlePush)
	s.mux.HandleFunc("GET /v1/head", s.handleHead)
	s.mux.HandleFunc("GET /v1/blobs/{id}", s.handleGet)
	return s
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler { return s.mux }

func (s *Server) authorize(r *http.Request) error {
	auth := r.Header.Get("Authorization")
	if !strings.HasPrefix(auth, "Bearer ") {
		return ErrUnauthorized
	}
	if strings.TrimPrefix(auth, "Bearer ") != s.Token {
		return ErrUnauthorized
	}
	return nil
}

func (s *Server) handlePush(w http.ResponseWriter, r *http.Request) {
	if err := s.authorize(r); err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	var env envelope.Envelope
	if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	// Blind: store opaque envelope only. Do not log ciphertext bodies in production.
	if err := s.Store.Put(env); err != nil {
		http.Error(w, "store error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleHead(w http.ResponseWriter, r *http.Request) {
	if err := s.authorize(r); err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	env, ok, err := s.Store.Head()
	if err != nil {
		http.Error(w, "store error", http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "empty", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(env)
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) {
	if err := s.authorize(r); err != nil {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	id := r.PathValue("id")
	env, ok, err := s.Store.Get(id)
	if err != nil {
		http.Error(w, "store error", http.StatusInternalServerError)
		return
	}
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(env)
}
