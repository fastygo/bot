// Package cabinet is a small client of the fastygo/smartycab HTTP API (contracts/openapi.yaml there): state, cards,
// activity and vault status. Base URL and API token come from SMARTYCAB_URL and SMARTYCAB_API_TOKEN; the token is
// never shown or logged. A nil *Client means "not connected".
package cabinet

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Endpoints used (smartycab contracts/openapi.yaml).
var Endpoints = []string{
	"GET /api/v1/state", "GET /api/v1/cards", "POST /api/v1/cards", "POST /api/v1/cards/{id}/move",
	"GET /api/v1/activity", "GET /api/v1/vault",
	"GET /api/v1/pages", "POST /api/v1/pages",
}

// Client calls smartycab.
type Client struct {
	BaseURL string
	// PublicURL is the cabinet address for people (links in replies): SMARTYCAB_PUBLIC_URL, else BaseURL. BaseURL may
	// be an internal address (http://127.0.0.1:18130) that a browser cannot open.
	PublicURL string
	Token     string
	HTTP      *http.Client
}

// FromEnv returns a client when SMARTYCAB_URL and SMARTYCAB_API_TOKEN are set, else nil.
func FromEnv() *Client {
	u, t := strings.TrimRight(os.Getenv("SMARTYCAB_URL"), "/"), os.Getenv("SMARTYCAB_API_TOKEN")
	if u == "" || t == "" {
		return nil
	}
	pub := strings.TrimRight(os.Getenv("SMARTYCAB_PUBLIC_URL"), "/")
	if pub == "" {
		pub = u
	}
	return &Client{BaseURL: u, PublicURL: pub, Token: t, HTTP: &http.Client{Timeout: 15 * time.Second}}
}

// Error is a refused call; Message comes from smartycab's problem body.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	return fmt.Sprintf("smartycab: %d %s %s", e.Status, e.Code, e.Message)
}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Accept", "application/json")
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("smartycab is unreachable")
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 != 2 {
		var p struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		_ = json.NewDecoder(io.LimitReader(res.Body, 4096)).Decode(&p)
		return &Error{Status: res.StatusCode, Code: p.Error, Message: strings.ReplaceAll(p.Message, c.Token, "***")}
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

// State is GET /api/v1/state (modules are free-form per module).
type State struct {
	At      string                    `json:"at"`
	Modules map[string]map[string]any `json:"modules"`
}

// Card is a board card.
type Card struct {
	ID       string   `json:"id"`
	BoardID  string   `json:"boardId"`
	Column   string   `json:"column"`
	Title    string   `json:"title"`
	Priority string   `json:"priority"`
	Due      string   `json:"due"`
	Labels   []string `json:"labels"`
	DoneAt   *string  `json:"doneAt"`
}

// CardPage is a page of cards.
type CardPage struct {
	Items []Card `json:"items"`
	Total int    `json:"total"`
}

// Activity is one activity log entry.
type Activity struct {
	At    string `json:"at"`
	Actor struct {
		Kind string `json:"kind"`
		Name string `json:"name"`
	} `json:"actor"`
	Action  string `json:"action"`
	Entity  string `json:"entity"`
	Summary string `json:"summary"`
}

// Vault is the vault status (never values).
type Vault struct {
	Exists    bool `json:"exists"`
	Locked    bool `json:"locked"`
	Secrets   int  `json:"secrets"`
	Passwords int  `json:"passwords"`
}

// State returns the cabinet summary.
func (c *Client) State(ctx context.Context) (State, error) {
	var s State
	return s, c.do(ctx, http.MethodGet, "/api/v1/state", nil, &s)
}

// CardFilter filters cards.
type CardFilter struct {
	Open    *bool
	Overdue bool
	Column  string
	Q       string
	Limit   int
	Offset  int
}

// Cards lists cards.
func (c *Client) Cards(ctx context.Context, f CardFilter) (CardPage, error) {
	q := url.Values{}
	if f.Open != nil {
		q.Set("open", strconv.FormatBool(*f.Open))
	}
	if f.Overdue {
		q.Set("overdue", "true")
	}
	if f.Column != "" {
		q.Set("column", f.Column)
	}
	if f.Q != "" {
		q.Set("q", f.Q)
	}
	if f.Limit > 0 {
		q.Set("limit", strconv.Itoa(f.Limit))
	}
	if f.Offset > 0 {
		q.Set("offset", strconv.Itoa(f.Offset))
	}
	var p CardPage
	return p, c.do(ctx, http.MethodGet, "/api/v1/cards?"+q.Encode(), nil, &p)
}

// AddCard creates a card in the default board's first column.
func (c *Client) AddCard(ctx context.Context, title string) (Card, error) {
	var card Card
	return card, c.do(ctx, http.MethodPost, "/api/v1/cards", map[string]any{"title": title}, &card)
}

// MoveCard moves a card to a column by name ("done", "in progress").
func (c *Client) MoveCard(ctx context.Context, id, column string) (Card, error) {
	var card Card
	return card, c.do(ctx, http.MethodPost, "/api/v1/cards/"+url.PathEscape(id)+"/move", map[string]any{"column": column}, &card)
}

// Activity returns the newest entries.
func (c *Client) Activity(ctx context.Context, limit int) ([]Activity, error) {
	var p struct {
		Items []Activity `json:"items"`
	}
	return p.Items, c.do(ctx, http.MethodGet, "/api/v1/activity?limit="+strconv.Itoa(limit), nil, &p)
}

// Vault returns the vault status.
func (c *Client) Vault(ctx context.Context) (Vault, error) {
	var v Vault
	return v, c.do(ctx, http.MethodGet, "/api/v1/vault", nil, &v)
}

// Page is a smartycab page with its page-contract v2 document.
type Page struct {
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Document json.RawMessage `json:"document"`
	Version  int             `json:"version"`
}

// PageSummary is a page without its document (pages_list).
type PageSummary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Title     string `json:"title"`
	Slug      string `json:"slug"`
	Blocks    int    `json:"blocks"`
	Version   int    `json:"version"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// CreatePage saves a new page (POST /api/v1/pages); the token needs the pages:write scope.
func (c *Client) CreatePage(ctx context.Context, name string, document json.RawMessage) (Page, error) {
	var p Page
	return p, c.do(ctx, http.MethodPost, "/api/v1/pages", struct {
		Name     string          `json:"name"`
		Document json.RawMessage `json:"document"`
	}{name, document}, &p)
}

// Pages lists pages in creation order (GET /api/v1/pages, limit/offset).
func (c *Client) Pages(ctx context.Context, limit, offset int) ([]PageSummary, int, error) {
	q := url.Values{}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	if offset > 0 {
		q.Set("offset", strconv.Itoa(offset))
	}
	var p struct {
		Items []PageSummary `json:"items"`
		Total int           `json:"total"`
	}
	err := c.do(ctx, http.MethodGet, "/api/v1/pages?"+q.Encode(), nil, &p)
	return p.Items, p.Total, err
}

// Link is the cabinet address to show people (PublicURL, else BaseURL).
func (c *Client) Link() string {
	if c.PublicURL != "" {
		return c.PublicURL
	}
	return c.BaseURL
}
