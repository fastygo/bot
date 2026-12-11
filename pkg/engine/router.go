package engine

import (
	"context"
	"regexp"
	"strings"

	"github.com/fastygo/bot/pkg/commands"
)

// Router dispatches updates to Command / Callback / Text / Regex / InlineQuery
// handlers with middleware and a fallback. It sits on top of commands.Registry
// (command names are registered in the catalog when Command() is used and a
// registry is provided). The same Router runs on local and Telegram transports.
type Router struct {
	registry *commands.Registry
	mw       []Middleware

	commands    []cmdRoute
	callbacks   []prefixRoute
	regexes     []regexRoute
	text        Handler
	inlineQuery Handler
	fallback    Handler
}

type cmdRoute struct {
	name string
	h    Handler
}

type prefixRoute struct {
	prefix string
	h      Handler
}

type regexRoute struct {
	re *regexp.Regexp
	h  Handler
}

// NewRouter builds a router. registry may be nil; when non-nil, Command()
// also registers catalog metadata if the name is not already present.
func NewRouter(registry *commands.Registry) *Router {
	return &Router{registry: registry}
}

// Use appends middlewares.
func (r *Router) Use(mw ...Middleware) {
	r.mw = append(r.mw, mw...)
}

// Command routes the /name command and adds it to the registry when missing.
func (r *Router) Command(name string, h Handler) {
	name = strings.TrimPrefix(strings.TrimSpace(name), "/")
	r.commands = append(r.commands, cmdRoute{name: name, h: h})
	if r.registry != nil {
		if _, ok := r.registry.Get(name); !ok {
			_ = r.registry.Register(commands.Command{Name: name, Description: name})
		}
	}
}

// Callback routes callback queries whose data starts with prefix.
func (r *Router) Callback(prefix string, h Handler) {
	r.callbacks = append(r.callbacks, prefixRoute{prefix: prefix, h: h})
}

// Text routes any text message not matched by a command or regex.
func (r *Router) Text(h Handler) { r.text = h }

// Regex routes text messages that match re.
func (r *Router) Regex(re *regexp.Regexp, h Handler) {
	if re == nil {
		return
	}
	r.regexes = append(r.regexes, regexRoute{re: re, h: h})
}

// InlineQuery routes inline queries.
func (r *Router) InlineQuery(h Handler) { r.inlineQuery = h }

// Fallback handles updates that no other route matched.
func (r *Router) Fallback(h Handler) { r.fallback = h }

// Handler returns an engine.Handler for engine.New.
func (r *Router) Handler() Handler {
	return r.dispatch
}

// Bot wraps the router as an engine.Bot. Extra mw wraps every update
// (including unmatched ones) before Router.Use middleware.
func (r *Router) Bot(mw ...Middleware) *Bot {
	return New(r.Handler(), mw...)
}

func (r *Router) dispatch(ctx context.Context, c *Context) error {
	h := r.match(c)
	if h == nil {
		return nil
	}
	for i := len(r.mw) - 1; i >= 0; i-- {
		h = r.mw[i](h)
	}
	return h(ctx, c)
}

func (r *Router) match(c *Context) Handler {
	if c.Update.CallbackQuery != nil {
		data := c.Data
		for _, route := range r.callbacks {
			if strings.HasPrefix(data, route.prefix) {
				return route.h
			}
		}
	}
	if c.Update.InlineQuery != nil && r.inlineQuery != nil {
		return r.inlineQuery
	}
	if c.Update.Message != nil || c.Update.EditedMessage != nil {
		text := c.Text
		if cmd, _, _ := ParseCommand(text); cmd != "" {
			for _, route := range r.commands {
				if route.name == cmd {
					return route.h
				}
			}
		}
		for _, route := range r.regexes {
			if route.re.MatchString(text) {
				return route.h
			}
		}
		if r.text != nil && !strings.HasPrefix(strings.TrimSpace(text), "/") {
			return r.text
		}
	}
	if r.fallback != nil {
		return r.fallback
	}
	return nil
}

// ParseCommand splits "/start@bot payload" into (start, payload, bot).
func ParseCommand(text string) (cmd, payload, mention string) {
	text = strings.TrimSpace(text)
	if text == "" || !strings.HasPrefix(text, "/") {
		return "", "", ""
	}
	line := text
	rest := ""
	if i := strings.IndexAny(text, " \n"); i >= 0 {
		line = text[:i]
		rest = strings.TrimSpace(text[i+1:])
	}
	line = strings.TrimPrefix(line, "/")
	mention = ""
	if i := strings.IndexByte(line, '@'); i >= 0 {
		mention = line[i+1:]
		line = line[:i]
	}
	return line, rest, mention
}

// StartPayload returns the argument of a /start command ("/start TOKEN" or
// "/start@bot TOKEN"). ok is false when text is not /start; payload is empty
// for a bare /start.
func StartPayload(text string) (payload string, ok bool) {
	cmd, payload, _ := ParseCommand(text)
	if cmd != "start" {
		return "", false
	}
	return payload, true
}

// CommandPayload is the text after "/command".
func CommandPayload(text string) string {
	_, payload, _ := ParseCommand(text)
	return payload
}
