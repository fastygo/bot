package local

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/fastygo/bot/pkg/identity"
)

// ChatAPI is the authenticated PWA/web-chat surface. It never trusts
// ?user= or X-User-ID; the session cookie or Authorization: Bearer token
// is the only identity source.
//
//	POST /session          {first_name, last_name, username?} -> session + identity
//	POST /messages         {text, reply_to_message_id?}
//	POST /callback         {message_id, data}
//	GET  /stream           SSE of bot outputs as Bot API Message JSON
//
// Mount at "/chat/" (trailing slash) or use http.StripPrefix.
type ChatAPI struct {
	Hub          *Hub
	Token        string // bot token whose updates this chat feeds
	AllowSignUp  bool
	SecureCookie bool
}

// ServeHTTP implements the authenticated web chat API.
func (c *ChatAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/")
	path = strings.TrimPrefix(path, "chat/")
	path = strings.Trim(path, "/")
	switch {
	case path == "session" && r.Method == http.MethodPost:
		c.handleSession(w, r)
	case path == "messages" && r.Method == http.MethodPost:
		c.handleMessages(w, r)
	case path == "callback" && r.Method == http.MethodPost:
		c.handleCallback(w, r)
	case path == "stream" && r.Method == http.MethodGet:
		c.handleStream(w, r)
	case path == "me" && r.Method == http.MethodGet:
		c.handleMe(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (c *ChatAPI) auth() (*identity.Authenticator, error) {
	if c.Hub == nil || c.Hub.Auth() == nil {
		return nil, fmt.Errorf("local: chat API requires an Authenticator")
	}
	return c.Hub.Auth(), nil
}

func (c *ChatAPI) session(w http.ResponseWriter, r *http.Request) (identity.Session, bool) {
	a, err := c.auth()
	if err != nil {
		identity.WriteUnauthorized(w, err)
		return identity.Session{}, false
	}
	s, err := a.SessionFromRequest(r)
	if err != nil {
		identity.WriteUnauthorized(w, err)
		return identity.Session{}, false
	}
	return s, true
}

func (c *ChatAPI) ident(s identity.Session) identity.Identity {
	if ident, ok := c.Hub.Links().Identity(s.UserID); ok {
		return ident
	}
	return identity.Identity{UserID: s.UserID, ChatID: s.ChatID}
}

func (c *ChatAPI) handleSession(w http.ResponseWriter, r *http.Request) {
	if !c.AllowSignUp {
		http.Error(w, "sign-up disabled", http.StatusForbidden)
		return
	}
	a, err := c.auth()
	if err != nil {
		identity.WriteUnauthorized(w, err)
		return
	}
	var req struct {
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Username  string `json:"username"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	ident, err := c.Hub.RegisterUser(req.FirstName, req.LastName, req.Username)
	if err != nil {
		http.Error(w, "register failed", http.StatusInternalServerError)
		return
	}
	tok, _, err := a.Issue(ident)
	if err != nil {
		http.Error(w, "session failed", http.StatusInternalServerError)
		return
	}
	identity.SetCookie(w, tok, 0, c.SecureCookie)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":      true,
		"token":   tok,
		"user":    map[string]any{"id": ident.ChatID, "first_name": ident.FirstName, "last_name": ident.LastName, "username": ident.Username, "is_bot": false},
		"chat":    map[string]any{"id": ident.ChatID, "type": "private", "first_name": ident.FirstName},
		"user_id": ident.UserID,
	})
}

func (c *ChatAPI) handleMe(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	ident := c.ident(s)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":      true,
		"user_id": ident.UserID,
		"chat_id": ident.ChatID,
		"user":    map[string]any{"id": ident.ChatID, "first_name": ident.FirstName, "is_bot": false},
	})
}

func (c *ChatAPI) handleMessages(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	var req struct {
		Text             string `json:"text"`
		ReplyToMessageID int64  `json:"reply_to_message_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Text) == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: message text is empty"}`))
		return
	}
	ident := c.ident(s)
	u, err := c.Hub.userMessage(c.Token, ident, req.Text, req.ReplyToMessageID, "")
	if err != nil {
		http.Error(w, "send failed", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": u.Message})
}

func (c *ChatAPI) handleCallback(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	var req struct {
		MessageID int64  `json:"message_id"`
		Data      string `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Data == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"ok":false,"error_code":400,"description":"Bad Request: data is empty"}`))
		return
	}
	ident := c.ident(s)
	u, err := c.Hub.UserCallback(c.Token, ident, req.MessageID, req.Data)
	if err != nil {
		http.Error(w, "callback failed", http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": u.CallbackQuery})
}

func (c *ChatAPI) handleStream(w http.ResponseWriter, r *http.Request) {
	s, ok := c.session(w, r)
	if !ok {
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "stream unsupported", http.StatusInternalServerError)
		return
	}
	ch, unsub, err := c.Hub.subscribe(c.Token, s.ChatID)
	if err != nil {
		http.Error(w, "subscribe failed", http.StatusBadRequest)
		return
	}
	defer unsub()

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher.Flush()

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			_, _ = fmt.Fprintf(w, ": ping\n\n")
			flusher.Flush()
		case ev, ok := <-ch:
			if !ok {
				return
			}
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Event, ev.Data)
			flusher.Flush()
		}
	}
}
