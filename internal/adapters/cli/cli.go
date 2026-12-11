// Package cli holds the console commands (Laravel Go commands). Each command is a thin adapter over a service.
package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/fastygo/bot/internal/botclient"
	"github.com/fastygo/bot/internal/cabinet"
	"github.com/fastygo/bot/internal/core/identity"
	"github.com/fastygo/bot/internal/grokbot"
	"github.com/fastygo/bot/internal/messenger"
	"github.com/fastygo/bot/internal/xai"
	"github.com/fastygo/bot/pkg/botapi"
)

// DefaultURL is the messenger's base URL from SERVER_HOST / SERVER_PORT (default http://127.0.0.1:18140).
func DefaultURL() string {
	h, p := os.Getenv("SERVER_HOST"), os.Getenv("SERVER_PORT")
	if h == "" || h == "0.0.0.0" || h == "::" {
		h = "127.0.0.1"
	}
	if p == "" {
		p = "18140"
	}
	return "http://" + h + ":" + p
}

func printJSON(c *console.Console, v any) {
	b, _ := json.MarshalIndent(v, "", "  ")
	c.Line(string(b))
}

func usage(format string) error {
	return &console.ExitError{Code: 2, Err: errors.New("usage: " + format)}
}

// ---- token -----------------------------------------------------------------------------------------------------

// TokenCommand is `bot token new`: the owner's host token, printed once.
type TokenCommand struct{ Identity *identity.Service }

func (*TokenCommand) Name() string { return "token" }
func (*TokenCommand) Description() string {
	return "Create a new owner host token (printed once; revokes the old token and every session)"
}
func (*TokenCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "action", Description: "new", Required: true}}
}
func (t *TokenCommand) Run(ctx context.Context, c *console.Console) error {
	if len(c.Args) != 1 || c.Args[0] != "new" {
		return usage("bot token new")
	}
	tok, err := t.Identity.NewHostToken(ctx)
	if err != nil {
		return err
	}
	c.Line(tok)
	_, _ = fmt.Fprintln(c.Stderr(), "Host token created. It is shown only now; the old token and every session no longer work.")
	return nil
}

// ---- login-url -------------------------------------------------------------------------------------------------

// LoginURLCommand is `bot login-url [--user name]`: a one-time sign-in link (10 minutes) for the web client.
type LoginURLCommand struct {
	Identity  *identity.Service
	Messenger *messenger.Service
	user      string
	base      string
}

func (*LoginURLCommand) Name() string { return "login-url" }
func (*LoginURLCommand) Description() string {
	return "Print a one-time sign-in link for the web client (owner by default, --user for another person)"
}
func (l *LoginURLCommand) Flags(f *flag.FlagSet) {
	f.StringVar(&l.user, "user", "", "Sign in as this `username` (default: the owner)")
	f.StringVar(&l.base, "url", "", "Base `URL` of the server (default "+DefaultURL()+")")
}
func (l *LoginURLCommand) Run(ctx context.Context, c *console.Console) error {
	uid := messenger.OwnerID
	if l.user != "" {
		u, ok, err := l.Messenger.Store.UserByUsername(ctx, strings.TrimPrefix(l.user, "@"))
		if err != nil {
			return err
		}
		if !ok || u.IsBot {
			return fmt.Errorf("no person @%s (bot user add %s)", l.user, l.user)
		}
		uid = u.ID
	}
	t, err := l.Identity.TicketFor(ctx, uid)
	if err != nil {
		return err
	}
	base := l.base
	if base == "" {
		base = DefaultURL()
	}
	c.Line(strings.TrimRight(base, "/") + "/auth/session?ticket=" + url.QueryEscape(t.Value))
	_, _ = fmt.Fprintln(c.Stderr(), "Open it within 10 minutes; it works once.")
	return nil
}

// ---- user ------------------------------------------------------------------------------------------------------

// UserCommand is `bot user add <username> [first name]` and `bot user list`.
type UserCommand struct {
	Messenger *messenger.Service
	asJSON    bool
}

func (*UserCommand) Name() string { return "user" }
func (*UserCommand) Description() string {
	return "Add a person (user add <username> [name]) or list users"
}
func (u *UserCommand) Flags(f *flag.FlagSet) {
	f.BoolVar(&u.asJSON, "json", false, "Print JSON")
}
func (*UserCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "args", Description: "add <username> [name] | list", Required: true, Many: true}}
}
func (u *UserCommand) Run(ctx context.Context, c *console.Console) error {
	switch {
	case len(c.Args) >= 2 && c.Args[0] == "add":
		v, err := u.Messenger.CreatePerson(ctx, messenger.OwnerID, c.Args[1], strings.Join(c.Args[2:], " "))
		if err != nil {
			return err
		}
		if u.asJSON {
			printJSON(c, v)
			return nil
		}
		c.Infof("@%s (id %d) added. Sign in: bot login-url --user %s", v.Username, v.ID, v.Username)
		return nil
	case len(c.Args) == 1 && c.Args[0] == "list":
		v, err := u.Messenger.Directory(ctx, messenger.OwnerID)
		if err != nil {
			return err
		}
		if u.asJSON {
			printJSON(c, v)
			return nil
		}
		for _, x := range v {
			kind := "person"
			if x.IsBot {
				kind = "bot"
			}
			c.Line(fmt.Sprintf("%-8d @%-24s %-6s %s", x.ID, x.Username, kind, x.FirstName))
		}
		return nil
	}
	return usage("bot user add <username> [name] | bot user list")
}

// ---- botfather -------------------------------------------------------------------------------------------------

// BotFatherCommand mirrors BotFather for the owner: newbot, list, token, setname, setdescription, setabout,
// setcommands, delete.
type BotFatherCommand struct {
	Messenger *messenger.Service
	asJSON    bool
}

func (*BotFatherCommand) Name() string { return "botfather" }
func (*BotFatherCommand) Description() string {
	return "Manage the owner's bots: newbot <name> <username> | list | token <username> | setname|setdescription|setabout <username> <text> | setcommands <username> (stdin: 'cmd - description' lines) | delete <username>"
}
func (b *BotFatherCommand) Flags(f *flag.FlagSet) { f.BoolVar(&b.asJSON, "json", false, "Print JSON") }
func (*BotFatherCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "args", Description: "action and its arguments", Required: true, Many: true}}
}
func (b *BotFatherCommand) Run(ctx context.Context, c *console.Console) error {
	m, a := b.Messenger, c.Args
	owner := messenger.OwnerID
	printToken := func(nb messenger.NewBot) {
		if b.asJSON {
			printJSON(c, nb)
			return
		}
		c.Line(nb.Token)
		_, _ = fmt.Fprintf(c.Stderr(), "Bot @%s (id %d). The token above is shown only now (stored as a hash).\nRun it: BOT_TOKEN=<token> bot run --logic grok --port 18141\n", nb.Bot.Username, nb.Bot.ID)
	}
	switch {
	case len(a) >= 3 && a[0] == "newbot":
		nb, err := m.CreateBot(ctx, owner, strings.Join(a[1:len(a)-1], " "), a[len(a)-1])
		if err != nil {
			return err
		}
		printToken(nb)
		return nil
	case len(a) == 1 && (a[0] == "list" || a[0] == "mybots"):
		bots, err := m.MyBots(ctx, owner)
		if err != nil {
			return err
		}
		if b.asJSON {
			printJSON(c, bots)
			return nil
		}
		if len(bots) == 0 {
			c.Line("No bots yet: bot botfather newbot \"My Bot\" my_bot")
		}
		for _, x := range bots {
			c.Line(fmt.Sprintf("%-8d @%-24s %-24s commands:%d pending:%d %s", x.ID, x.Username, x.Name, len(x.Commands), x.Pending, x.WebhookURL))
		}
		return nil
	case len(a) == 2 && (a[0] == "token" || a[0] == "revoke"):
		nb, err := m.RegenerateToken(ctx, owner, a[1])
		if err != nil {
			return err
		}
		printToken(nb)
		return nil
	case len(a) >= 3 && (a[0] == "setname" || a[0] == "setdescription" || a[0] == "setabout"):
		text := strings.Join(a[2:], " ")
		var e messenger.BotEdit
		switch a[0] {
		case "setname":
			e.Name = &text
		case "setdescription":
			e.Description = &text
		default:
			e.About = &text
		}
		info, err := m.EditBot(ctx, owner, a[1], e)
		if err != nil {
			return err
		}
		c.Infof("@%s updated", info.Username)
		return nil
	case len(a) == 2 && a[0] == "setcommands":
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 64*1024))
		if err != nil {
			return err
		}
		cmds, err := messenger.ParseCommandList(string(raw))
		if err != nil {
			return err
		}
		info, err := m.EditBot(ctx, owner, a[1], messenger.BotEdit{Commands: &cmds})
		if err != nil {
			return err
		}
		c.Infof("@%s: %d commands", info.Username, len(info.Commands))
		return nil
	case len(a) == 2 && (a[0] == "delete" || a[0] == "deletebot"):
		if err := m.DeleteBot(ctx, owner, a[1]); err != nil {
			return err
		}
		c.Infof("@%s deleted", strings.TrimPrefix(a[1], "@"))
		return nil
	}
	return usage("bot botfather newbot <name> <username> | list | token <username> | setname|setdescription|setabout <username> <text> | setcommands <username> < lines | delete <username>")
}

// ---- run -------------------------------------------------------------------------------------------------------

// RunCommand is `bot run`: a bot server for one bot, on its own port. The token is BOT_TOKEN (or --token).
type RunCommand struct {
	token, api, logic, mode, keyRef, model string
	port, limit                            int
}

func (*RunCommand) Name() string { return "run" }
func (*RunCommand) Description() string {
	return "Run a bot server for one bot on its own port (BOT_TOKEN or --token; logic grok or echo)"
}
func (r *RunCommand) Flags(f *flag.FlagSet) {
	f.StringVar(&r.token, "token", "", "Bot `token` (default $BOT_TOKEN; prefer the env: argv is visible to other users)")
	f.StringVar(&r.api, "api", "", "Messenger base `URL` (default "+DefaultURL()+")")
	f.StringVar(&r.logic, "logic", "grok", "Bot `logic`: grok | echo")
	f.StringVar(&r.mode, "mode", "webhook", "`webhook` (updates pushed to this port) or poll (getUpdates)")
	f.IntVar(&r.port, "port", 18141, "Loopback `port` of this bot server")
	f.StringVar(&r.keyRef, "xai-key-ref", "env:XAI_API_KEY", "Secret `ref` of the xAI API key (env:NAME)")
	f.StringVar(&r.model, "model", "grok-4.7", "xAI `model`")
	f.IntVar(&r.limit, "daily-limit", 200, "Model requests per person per day (0 = unlimited)")
}
func (r *RunCommand) Run(ctx context.Context, c *console.Console) error {
	tok := r.token
	if tok == "" {
		tok = os.Getenv("BOT_TOKEN")
	}
	if _, ok := messenger.SplitToken(tok); !ok {
		return usage("BOT_TOKEN=<id>:<secret> bot run --logic grok --port 18141 (get the token from BotFather)")
	}
	api := r.api
	if api == "" {
		api = DefaultURL()
	}
	log := slog.New(slog.NewTextHandler(c.Stderr(), nil))
	client := &botclient.Client{BaseURL: api, Token: tok}
	var me botapi.User
	if err := client.Call(ctx, "getMe", nil, &me); err != nil {
		return fmt.Errorf("can't reach the messenger at %s: %v", api, err)
	}
	var handler botclient.Handler
	var status func() map[string]any
	switch r.logic {
	case "grok":
		key, err := xai.ResolveSecret(r.keyRef)
		if err != nil && !errors.Is(err, xai.ErrNoKey) {
			return err
		}
		if key == "" {
			log.Warn("no xAI key: Grok will answer with a configuration hint", "ref", r.keyRef)
		}
		gb := grokbot.New(client, &xai.Client{Key: key}, me)
		gb.Model, gb.DailyLimit, gb.Log = r.model, r.limit, log
		if !contains(gb.Models, r.model) {
			gb.Models = append([]string{r.model}, gb.Models...)
		}
		gb.Cabinet = cabinet.FromEnv()
		if gb.Cabinet != nil {
			log.Info("smartycab cabinet connected", "url", gb.Cabinet.BaseURL)
		} else {
			log.Info("smartycab cabinet not connected (SMARTYCAB_URL / SMARTYCAB_API_TOKEN)")
		}
		if err := gb.Setup(ctx); err != nil {
			log.Warn("setMyCommands failed", "error", err.Error())
		}
		handler, status = gb.Handle, gb.Status
	case "echo":
		handler = func(ctx context.Context, u botapi.Update) {
			if u.Message != nil && u.Message.Text != "" {
				_ = client.Call(ctx, "sendMessage", map[string]any{"chat_id": u.Message.Chat.ID, "text": "Echo: " + u.Message.Text}, nil)
			}
		}
	default:
		return usage("--logic grok | echo")
	}
	return botclient.Serve(ctx, client, botclient.Options{Port: r.port, Mode: r.mode, Handler: handler, Log: log, Status: status})
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// ---- runner ----------------------------------------------------------------------------------------------------

// RunnerCommand drives the supervisor of a running `bot serve` over its API (host token: BOT_HOST_TOKEN or
// --host-token).
type RunnerCommand struct {
	base, hostToken, name, logic, token, mode string
	port, lines                               int
	Client                                    *http.Client
}

func (*RunnerCommand) Name() string { return "runner" }
func (*RunnerCommand) Description() string {
	return "Supervised bot servers of the running messenger: start | list | stop <name> | logs <name>"
}
func (r *RunnerCommand) Flags(f *flag.FlagSet) {
	f.StringVar(&r.base, "url", "", "Messenger base `URL` (default "+DefaultURL()+")")
	f.StringVar(&r.hostToken, "host-token", "", "Owner host `token` (default $BOT_HOST_TOKEN)")
	f.StringVar(&r.name, "name", "", "Runner `name` (start)")
	f.StringVar(&r.logic, "logic", "grok", "Bot `logic` (start)")
	f.StringVar(&r.token, "token", "", "Bot `token` (start; default $BOT_TOKEN)")
	f.StringVar(&r.mode, "mode", "webhook", "webhook | poll (start)")
	f.IntVar(&r.port, "port", 18141, "Bot server `port` (start)")
	f.IntVar(&r.lines, "lines", 50, "Log `lines` (logs)")
}
func (*RunnerCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "args", Description: "start | list | stop <name> | logs <name>", Required: true, Many: true}}
}

func (r *RunnerCommand) call(ctx context.Context, method, path string, in any) ([]byte, error) {
	base := r.base
	if base == "" {
		base = DefaultURL()
	}
	tok := r.hostToken
	if tok == "" {
		tok = os.Getenv("BOT_HOST_TOKEN")
	}
	if tok == "" {
		return nil, errors.New("set BOT_HOST_TOKEN (bot token new) or pass --host-token")
	}
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base, "/")+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	hc := r.Client
	if hc == nil {
		hc = &http.Client{Timeout: 15 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the messenger at %s does not answer (is `bot serve` running?)", base)
	}
	defer func() { _ = res.Body.Close() }()
	out, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode/100 != 2 {
		var p struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(out, &p)
		return nil, fmt.Errorf("HTTP %d: %s", res.StatusCode, botclient.Redact(p.Message))
	}
	return out, nil
}

func (r *RunnerCommand) Run(ctx context.Context, c *console.Console) error {
	a := c.Args
	switch {
	case len(a) == 1 && a[0] == "start":
		tok := r.token
		if tok == "" {
			tok = os.Getenv("BOT_TOKEN")
		}
		if r.name == "" {
			return usage("bot runner start --name grok --logic grok --port 18141 (BOT_TOKEN in the env or --token)")
		}
		out, err := r.call(ctx, http.MethodPost, "/api/v1/runners", map[string]any{"name": r.name, "logic": r.logic, "port": r.port, "token": tok, "mode": r.mode})
		if err != nil {
			return err
		}
		c.Line(string(out))
		return nil
	case len(a) == 1 && a[0] == "list":
		out, err := r.call(ctx, http.MethodGet, "/api/v1/runners", nil)
		if err != nil {
			return err
		}
		c.Line(string(out))
		return nil
	case len(a) == 2 && a[0] == "stop":
		out, err := r.call(ctx, http.MethodPost, "/api/v1/runners/"+url.PathEscape(a[1])+"/stop", nil)
		if err != nil {
			return err
		}
		c.Line(string(out))
		return nil
	case len(a) == 2 && a[0] == "logs":
		out, err := r.call(ctx, http.MethodGet, "/api/v1/runners/"+url.PathEscape(a[1])+"/logs?lines="+strconv.Itoa(r.lines), nil)
		if err != nil {
			return err
		}
		var v struct {
			Lines []string `json:"lines"`
		}
		_ = json.Unmarshal(out, &v)
		for _, l := range v.Lines {
			c.Line(l)
		}
		return nil
	}
	return usage("bot runner start|list|stop <name>|logs <name>")
}

// ---- health ----------------------------------------------------------------------------------------------------

// HealthCommand is `bot health [--url]`.
type HealthCommand struct{ base string }

func (*HealthCommand) Name() string            { return "health" }
func (*HealthCommand) Description() string     { return "Check a running messenger (GET /healthz)" }
func (h *HealthCommand) Flags(f *flag.FlagSet) { f.StringVar(&h.base, "url", "", "Base `URL`") }
func (h *HealthCommand) Run(ctx context.Context, c *console.Console) error {
	base := h.base
	if base == "" {
		base = DefaultURL()
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/healthz", nil)
	res, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return &console.ExitError{Code: 1, Err: fmt.Errorf("server at %s does not answer", base)}
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return &console.ExitError{Code: 1, Err: fmt.Errorf("server at %s: HTTP %d", base, res.StatusCode)}
	}
	c.Infof("ok %s", base)
	return nil
}
