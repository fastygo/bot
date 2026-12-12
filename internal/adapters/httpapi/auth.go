package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.laravel.com/middleware"
	"go.laravel.com/rate"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/fastygo/bot/internal/core/identity"
)

// Paths and names of the identity routes (contracts/openapi.yaml, docs/adr/0003, 0005).
const (
	TicketPath  = "/api/v1/auth/ticket"
	SessionPath = "/auth/session"
	LoginPath   = "/auth/login"
	LogoutPath  = "/auth/logout"
	AuthMePath  = "/api/v1/auth/me"

	// SessionCookie holds the session value: HttpOnly, SameSite=Strict, Path=/, Secure over HTTPS.
	SessionCookie = "fastybot_session"
	// LoginPerMinute is the browser-login budget for the whole server.
	LoginPerMinute = 5
)

// Problem is the error body of every refusal.
type Problem struct {
	Error   string `json:"error"`
	Message string `json:"message"`
}

// Problemf is the JSON error answer of every refusal.
func Problemf(status int, code, message string) *web.Response { return problem(status, code, message) }

func problem(status int, code, message string) *web.Response {
	return web.JSON(v1(Problem{Error: code, Message: message})).WithStatus(status).WithHeader("Cache-Control", "no-store")
}

func unauthorized() *web.Response {
	return problem(http.StatusUnauthorized, "unauthorized", "missing, wrong or expired credential")
}

// fail maps a service error: ErrUnauthorized is 401, anything else is the framework's 500 (logged, not shown).
func fail(err error) *web.Response {
	if errors.Is(err, identity.ErrUnauthorized) {
		return unauthorized()
	}
	return web.Fail(err)
}

type ticketBody struct {
	Ticket    string    `json:"ticket"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type meBody struct {
	Authenticated    bool         `json:"authenticated"`
	UserID           int64        `json:"userId"`
	Via              identity.Via `json:"via"`
	SessionExpiresAt time.Time    `json:"sessionExpiresAt"`
}

// Auth registers the identity routes. browserLogin enables POST /auth/login (off by default: 404).
func Auth(route *routing.Router, svc *identity.Service, browserLogin bool) {
	route = route.JSON()
	route.Middleware(SameOrigin{}).Group(func(route *routing.Router) {
		route.Post(TicketPath, func(r *web.Request) *web.Response {
			t, err := svc.IssueTicket(r.Context(), r.BearerToken())
			if err != nil {
				return fail(err)
			}
			return web.Created(v1(ticketBody{Ticket: t.Value, ExpiresAt: t.ExpiresAt})).WithHeader("Cache-Control", "no-store")
		}).Name("auth.ticket")

		route.Post(LogoutPath, func(r *web.Request) *web.Response {
			if err := svc.Logout(r.Context(), r.CookieValue(SessionCookie)); err != nil {
				return web.Fail(err)
			}
			return web.NoContent().WithCookie(clearedCookie(r))
		}).Name("auth.logout")

		if browserLogin {
			route.Post(LoginPath, func(r *web.Request) *web.Response {
				// username + password (bot password set NAME), else the host token.
				var opened identity.Opened
				var err error
				if user := r.PostFormValue("username"); user != "" {
					opened, err = svc.LoginPassword(r.Context(), user, r.PostFormValue("password"))
				} else {
					opened, err = svc.Login(r.Context(), r.PostFormValue("token"))
				}
				if err != nil {
					return fail(err)
				}
				return signedIn(r, opened)
			}).Name("auth.login").Middleware(middleware.Throttle{
				Limit: rate.PerMinute(LoginPerMinute), Global: true, Bucket: "auth-login",
			})
		}
	})

	route.Get(SessionPath, func(r *web.Request) *web.Response {
		ticket := r.URL.Query().Get("ticket")
		if ticket == "" {
			return problem(http.StatusBadRequest, "bad_request", "the ticket query parameter is required")
		}
		opened, err := svc.OpenSession(r.Context(), ticket)
		if err != nil {
			return fail(err)
		}
		return signedIn(r, opened)
	}).Name("auth.session")

	route.Get(AuthMePath, func(r *web.Request) *web.Response {
		s, err := svc.Authenticate(r.Context(), r.CookieValue(SessionCookie))
		if err != nil {
			return fail(err)
		}
		return web.JSON(v1(meBody{Authenticated: true, UserID: s.UserID, Via: s.Via, SessionExpiresAt: s.ExpiresAt})).WithHeader("Cache-Control", "no-store")
	}).Name("me")
}

// signedIn sets the session cookie and sends the browser to the app. The cookie has no Max-Age: the server ends an
// idle session (identity.SessionIdle), the browser forgets it when it closes.
func signedIn(r *web.Request, opened identity.Opened) *web.Response {
	return web.Redirect("/").WithStatus(http.StatusSeeOther).
		WithHeader("Cache-Control", "no-store").
		WithHeader("Referrer-Policy", "no-referrer").
		WithCookie(&http.Cookie{
			Name: SessionCookie, Value: opened.Value, Path: "/",
			HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.IsSecure(),
		})
}

func clearedCookie(r *web.Request) *http.Cookie {
	return &http.Cookie{
		Name: SessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.IsSecure(),
	}
}

// SameOrigin refuses a state-changing request sent by another site (403 cross_site). With Sec-Fetch-Site (every
// current browser) only same-origin and none (typed, bookmarked, or a non-browser client) pass; without it, an Origin
// header must name this host. Requests with neither header come from non-browser clients and pass. This replaces
// CSRF tokens: there is no Laravel web session, the cookie is SameSite=Strict, and it is the check Laravel Go's own
// CSRF middleware runs first (docs/adr/0005).
type SameOrigin struct{}

// Handle implements web.Middleware.
func (SameOrigin) Handle(r *web.Request, next web.Next) *web.Response {
	if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
		return next(r)
	}
	if !SameOriginRequest(r.Header.Get("Sec-Fetch-Site"), r.Header.Get("Origin"), r.Host) {
		return problem(http.StatusForbidden, "cross_site", "this request came from another site")
	}
	return next(r)
}

// SameOriginRequest is the rule of SameOrigin.
func SameOriginRequest(secFetchSite, origin, host string) bool {
	if secFetchSite != "" {
		return secFetchSite == "same-origin" || secFetchSite == "none"
	}
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host != "" && strings.EqualFold(u.Host, host)
}

// v1 pre-encodes value with encoding/json (v1 omitempty semantics: false and 0 are omitted, as the Bot API does);
// the framework's encoder (json/v2) keeps them otherwise.
func v1(value any) any {
	b, err := json.Marshal(value)
	if err != nil {
		return value
	}
	return json.RawMessage(b)
}
