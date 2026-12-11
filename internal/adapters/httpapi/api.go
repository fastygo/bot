// Package httpapi is the HTTP adapter: Laravel Go routes that call the services and render their answers as JSON.
// It holds no logic of its own (one use case = one service method; adapters stay thin).
package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/fastygo/bot/internal/core/identity"
	"github.com/fastygo/bot/internal/messenger"
	"github.com/fastygo/bot/internal/supervisor"
	"github.com/fastygo/bot/internal/version"
)

// HealthPath is the liveness probe.
const HealthPath = "/healthz"

// Deps are the services the routes call.
type Deps struct {
	Identity   *identity.Service
	Messenger  *messenger.Service
	Supervisor *supervisor.Supervisor
}

// Fail maps a service error to a JSON problem: messenger and identity kinds to 4xx, the rest to the framework's 500.
func Fail(err error) *web.Response {
	var e *messenger.Error
	if errors.As(err, &e) {
		switch {
		case errors.Is(e.Kind, messenger.ErrNotFound):
			return problem(http.StatusNotFound, "not_found", e.Message)
		case errors.Is(e.Kind, messenger.ErrForbidden):
			return problem(http.StatusForbidden, "forbidden", e.Message)
		case errors.Is(e.Kind, messenger.ErrConflict):
			return problem(http.StatusConflict, "conflict", e.Message)
		case errors.Is(e.Kind, messenger.ErrUnauthorized):
			return unauthorized()
		default:
			return problem(http.StatusUnprocessableEntity, "invalid", e.Message)
		}
	}
	if errors.Is(err, supervisor.ErrNotFound) {
		return problem(http.StatusNotFound, "not_found", err.Error())
	}
	var se *supervisor.Error
	if errors.As(err, &se) {
		return problem(http.StatusUnprocessableEntity, "invalid", se.Error())
	}
	return fail(err)
}

func ok(v any) *web.Response { return web.JSON(v1(v)).WithHeader("Cache-Control", "no-store") }

// actor is the person behind a request: the session cookie, or the host token as a Bearer (the owner; CLI, MCP and
// scripts use that).
func actor(d Deps, r *web.Request) (int64, *web.Response) {
	if tok := r.BearerToken(); tok != "" {
		if err := d.Identity.CheckHostToken(r.Context(), tok); err != nil {
			return 0, Fail(err)
		}
		return d.Identity.OwnerID, nil
	}
	s, err := d.Identity.Authenticate(r.Context(), r.CookieValue(SessionCookie))
	if err != nil {
		return 0, fail(err)
	}
	return s.UserID, nil
}

type handler func(r *web.Request, uid int64) *web.Response

func authed(d Deps, h handler) web.Handler {
	return func(r *web.Request) *web.Response {
		uid, refuse := actor(d, r)
		if refuse != nil {
			return refuse
		}
		return h(r, uid)
	}
}

func bodyInto(r *web.Request, dst any) *web.Response {
	if err := r.JSONInto(dst); err != nil {
		return problem(http.StatusBadRequest, "bad_request", "the body must be a JSON object")
	}
	return nil
}

func pathID(r *web.Request, name string) (int64, *web.Response) {
	n, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil {
		return 0, problem(http.StatusBadRequest, "bad_request", name+" must be an integer")
	}
	return n, nil
}

// API registers the messenger client API (/api/v1), BotFather management and the runner supervisor.
func API(route *routing.Router, d Deps) {
	m := d.Messenger
	route.Get(HealthPath, func(*web.Request) *web.Response {
		return ok(map[string]string{"status": "ok", "service": "fastygo-bot", "version": version.Version})
	}).Name("health")

	route.Middleware(SameOrigin{}).Group(func(route *routing.Router) {
		route.Get("/api/v1/me", authed(d, func(r *web.Request, uid int64) *web.Response {
			v, err := m.Me(r.Context(), uid)
			if err != nil {
				return Fail(err)
			}
			return ok(v)
		})).Name("messenger.me")

		route.Get("/api/v1/users", authed(d, func(r *web.Request, uid int64) *web.Response {
			v, err := m.Directory(r.Context(), uid)
			if err != nil {
				return Fail(err)
			}
			return ok(map[string]any{"users": v})
		})).Name("users.list")

		route.Post("/api/v1/users", authed(d, func(r *web.Request, uid int64) *web.Response {
			var in struct {
				Username  string `json:"username"`
				FirstName string `json:"first_name"`
			}
			if bad := bodyInto(r, &in); bad != nil {
				return bad
			}
			v, err := m.CreatePerson(r.Context(), uid, in.Username, in.FirstName)
			if err != nil {
				return Fail(err)
			}
			return web.Created(v1(v))
		})).Name("users.create")

		route.Get("/api/v1/chats", authed(d, func(r *web.Request, uid int64) *web.Response {
			v, err := m.Chats(r.Context(), uid)
			if err != nil {
				return Fail(err)
			}
			return ok(map[string]any{"chats": v})
		})).Name("chats.list")

		route.Post("/api/v1/chats/private", authed(d, func(r *web.Request, uid int64) *web.Response {
			var in struct {
				Username string `json:"username"`
			}
			if bad := bodyInto(r, &in); bad != nil {
				return bad
			}
			v, err := m.OpenPrivate(r.Context(), uid, in.Username)
			if err != nil {
				return Fail(err)
			}
			return ok(v)
		})).Name("chats.private")

		route.Post("/api/v1/chats/group", authed(d, func(r *web.Request, uid int64) *web.Response {
			var in struct {
				Title   string   `json:"title"`
				Members []string `json:"members"`
			}
			if bad := bodyInto(r, &in); bad != nil {
				return bad
			}
			v, err := m.CreateGroup(r.Context(), uid, in.Title, in.Members)
			if err != nil {
				return Fail(err)
			}
			return web.Created(v1(v))
		})).Name("chats.group")

		route.Get("/api/v1/chats/{chat}", authed(d, func(r *web.Request, uid int64) *web.Response {
			chat, bad := pathID(r, "chat")
			if bad != nil {
				return bad
			}
			v, err := m.GetChat(r.Context(), uid, chat)
			if err != nil {
				return Fail(err)
			}
			return ok(v)
		})).Name("chats.show")

		route.Post("/api/v1/chats/{chat}/members", authed(d, func(r *web.Request, uid int64) *web.Response {
			chat, bad := pathID(r, "chat")
			if bad != nil {
				return bad
			}
			var in struct {
				Username string `json:"username"`
			}
			if bad := bodyInto(r, &in); bad != nil {
				return bad
			}
			v, err := m.AddMember(r.Context(), uid, chat, in.Username)
			if err != nil {
				return Fail(err)
			}
			return ok(v)
		})).Name("members.add")

		route.Put("/api/v1/chats/{chat}/members/{user}", authed(d, func(r *web.Request, uid int64) *web.Response {
			chat, bad := pathID(r, "chat")
			if bad != nil {
				return bad
			}
			user, bad := pathID(r, "user")
			if bad != nil {
				return bad
			}
			var in struct {
				Role string `json:"role"`
			}
			if bad := bodyInto(r, &in); bad != nil {
				return bad
			}
			if err := m.SetRole(r.Context(), uid, chat, user, in.Role); err != nil {
				return Fail(err)
			}
			return web.NoContent()
		})).Name("members.role")

		route.Delete("/api/v1/chats/{chat}/members/{user}", authed(d, func(r *web.Request, uid int64) *web.Response {
			chat, bad := pathID(r, "chat")
			if bad != nil {
				return bad
			}
			user, bad := pathID(r, "user")
			if bad != nil {
				return bad
			}
			if err := m.RemoveMember(r.Context(), uid, chat, user); err != nil {
				return Fail(err)
			}
			return web.NoContent()
		})).Name("members.remove")

		route.Get("/api/v1/chats/{chat}/messages", authed(d, func(r *web.Request, uid int64) *web.Response {
			chat, bad := pathID(r, "chat")
			if bad != nil {
				return bad
			}
			before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
			limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
			v, err := m.History(r.Context(), uid, chat, before, limit)
			if err != nil {
				return Fail(err)
			}
			return ok(map[string]any{"messages": v})
		})).Name("messages.list")

		route.Post("/api/v1/chats/{chat}/messages", authed(d, func(r *web.Request, uid int64) *web.Response {
			chat, bad := pathID(r, "chat")
			if bad != nil {
				return bad
			}
			var in struct {
				Text    string `json:"text"`
				ReplyTo int64  `json:"reply_to"`
			}
			if bad := bodyInto(r, &in); bad != nil {
				return bad
			}
			v, err := m.Send(r.Context(), uid, chat, in.Text, in.ReplyTo)
			if err != nil {
				return Fail(err)
			}
			return web.Created(v1(v))
		})).Name("messages.send")

		route.Patch("/api/v1/chats/{chat}/messages/{message}", authed(d, func(r *web.Request, uid int64) *web.Response {
			chat, bad := pathID(r, "chat")
			if bad != nil {
				return bad
			}
			msg, bad := pathID(r, "message")
			if bad != nil {
				return bad
			}
			var in struct {
				Text string `json:"text"`
			}
			if bad := bodyInto(r, &in); bad != nil {
				return bad
			}
			v, err := m.Edit(r.Context(), uid, chat, msg, in.Text)
			if err != nil {
				return Fail(err)
			}
			return ok(v)
		})).Name("messages.edit")

		route.Delete("/api/v1/chats/{chat}/messages/{message}", authed(d, func(r *web.Request, uid int64) *web.Response {
			chat, bad := pathID(r, "chat")
			if bad != nil {
				return bad
			}
			msg, bad := pathID(r, "message")
			if bad != nil {
				return bad
			}
			if err := m.Delete(r.Context(), uid, chat, msg); err != nil {
				return Fail(err)
			}
			return web.NoContent()
		})).Name("messages.delete")

		route.Post("/api/v1/chats/{chat}/messages/{message}/callback", authed(d, func(r *web.Request, uid int64) *web.Response {
			chat, bad := pathID(r, "chat")
			if bad != nil {
				return bad
			}
			msg, bad := pathID(r, "message")
			if bad != nil {
				return bad
			}
			var in struct {
				Data string `json:"data"`
			}
			if bad := bodyInto(r, &in); bad != nil {
				return bad
			}
			v, err := m.PressButton(r.Context(), uid, chat, msg, in.Data)
			if err != nil {
				return Fail(err)
			}
			return ok(v)
		})).Name("messages.callback")

		route.Post("/api/v1/inline", authed(d, func(r *web.Request, uid int64) *web.Response {
			var in struct {
				ChatID int64  `json:"chat_id"`
				Bot    string `json:"bot"`
				Query  string `json:"query"`
			}
			if bad := bodyInto(r, &in); bad != nil {
				return bad
			}
			v, err := m.InlineQuery(r.Context(), uid, in.ChatID, in.Bot, in.Query)
			if err != nil {
				return Fail(err)
			}
			return ok(v)
		})).Name("inline.query")

		route.Post("/api/v1/inline/{query}/choose", authed(d, func(r *web.Request, uid int64) *web.Response {
			var in struct {
				ChatID   int64  `json:"chat_id"`
				ResultID string `json:"result_id"`
			}
			if bad := bodyInto(r, &in); bad != nil {
				return bad
			}
			v, err := m.ChooseInline(r.Context(), uid, in.ChatID, r.PathValue("query"), in.ResultID)
			if err != nil {
				return Fail(err)
			}
			return web.Created(v1(v))
		})).Name("inline.choose")

		route.Get("/api/v1/events", authed(d, func(r *web.Request, uid int64) *web.Response {
			events, cancel := m.Hub.Subscribe(uid)
			return web.StreamEvents(func(send func(web.Event) error) error {
				defer cancel()
				if err := send(web.Event{Name: "ready", Data: map[string]int64{"user_id": uid}}); err != nil {
					return err
				}
				ping := time.NewTicker(20 * time.Second)
				defer ping.Stop()
				for {
					select {
					case ev := <-events:
						if err := send(web.Event{Name: ev.Type, Data: v1(ev.Data)}); err != nil {
							return err
						}
					case <-ping.C:
						if err := send(web.Event{Name: "ping", Data: "{}"}); err != nil {
							return err
						}
					case <-r.Context().Done():
						return nil
					}
				}
			})
		})).Name("events")

		// BotFather as an API (the same use cases as the chat bot, the CLI and MCP).
		route.Get("/api/v1/bots", authed(d, func(r *web.Request, uid int64) *web.Response {
			v, err := m.MyBots(r.Context(), uid)
			if err != nil {
				return Fail(err)
			}
			return ok(map[string]any{"bots": v})
		})).Name("bots.list")

		route.Post("/api/v1/bots", authed(d, func(r *web.Request, uid int64) *web.Response {
			var in struct {
				Name     string `json:"name"`
				Username string `json:"username"`
			}
			if bad := bodyInto(r, &in); bad != nil {
				return bad
			}
			v, err := m.CreateBot(r.Context(), uid, in.Name, in.Username)
			if err != nil {
				return Fail(err)
			}
			return web.Created(v1(v)).WithHeader("Cache-Control", "no-store")
		})).Name("bots.create")

		route.Get("/api/v1/bots/{bot}", authed(d, func(r *web.Request, uid int64) *web.Response {
			v, err := m.BotInfoOf(r.Context(), uid, r.PathValue("bot"))
			if err != nil {
				return Fail(err)
			}
			return ok(v)
		})).Name("bots.show")

		route.Patch("/api/v1/bots/{bot}", authed(d, func(r *web.Request, uid int64) *web.Response {
			var in messenger.BotEdit
			if bad := bodyInto(r, &in); bad != nil {
				return bad
			}
			v, err := m.EditBot(r.Context(), uid, r.PathValue("bot"), in)
			if err != nil {
				return Fail(err)
			}
			return ok(v)
		})).Name("bots.edit")

		route.Post("/api/v1/bots/{bot}/token", authed(d, func(r *web.Request, uid int64) *web.Response {
			v, err := m.RegenerateToken(r.Context(), uid, r.PathValue("bot"))
			if err != nil {
				return Fail(err)
			}
			return ok(v)
		})).Name("bots.token")

		route.Delete("/api/v1/bots/{bot}", authed(d, func(r *web.Request, uid int64) *web.Response {
			if err := m.DeleteBot(r.Context(), uid, r.PathValue("bot")); err != nil {
				return Fail(err)
			}
			return web.NoContent()
		})).Name("bots.delete")

		// Runner supervisor: owner only.
		owner := func(h handler) web.Handler {
			return authed(d, func(r *web.Request, uid int64) *web.Response {
				if uid != d.Identity.OwnerID {
					return problem(http.StatusForbidden, "forbidden", "only the owner manages bot servers")
				}
				return h(r, uid)
			})
		}
		route.Get("/api/v1/runners", owner(func(r *web.Request, _ int64) *web.Response {
			return ok(map[string]any{"runners": d.Supervisor.List()})
		})).Name("runners.list")

		route.Post("/api/v1/runners", owner(func(r *web.Request, _ int64) *web.Response {
			var in supervisor.Spec
			if bad := bodyInto(r, &in); bad != nil {
				return bad
			}
			v, err := d.Supervisor.Start(in)
			if err != nil {
				return Fail(err)
			}
			return web.Created(v1(v))
		})).Name("runners.start")

		route.Post("/api/v1/runners/{name}/stop", owner(func(r *web.Request, _ int64) *web.Response {
			v, err := d.Supervisor.Stop(r.PathValue("name"))
			if err != nil {
				return Fail(err)
			}
			return ok(v)
		})).Name("runners.stop")

		route.Get("/api/v1/runners/{name}/logs", owner(func(r *web.Request, _ int64) *web.Response {
			lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
			v, err := d.Supervisor.Logs(r.PathValue("name"), lines)
			if err != nil {
				return Fail(err)
			}
			return ok(map[string]any{"name": r.PathValue("name"), "lines": v})
		})).Name("runners.logs")
	})
}

// jsonRaw keeps json imported for adapters that echo raw values.
var _ = json.RawMessage(nil)
