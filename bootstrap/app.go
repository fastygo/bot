// Package bootstrap wires the bot server: Laravel Go options, middleware, routes, commands. It is the only place
// where the framework meets the services (AGENTS.md, layering).
package bootstrap

import (
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/fastygo/bot/internal/adapters/cli"
	"github.com/fastygo/bot/internal/adapters/httpapi"
	"github.com/fastygo/bot/internal/adapters/mcp"
	"github.com/fastygo/bot/internal/botfather"
	"github.com/fastygo/bot/internal/core/identity"
	idstore "github.com/fastygo/bot/internal/core/identity/store"
	"github.com/fastygo/bot/internal/messenger"
	msgstore "github.com/fastygo/bot/internal/messenger/store"
	"github.com/fastygo/bot/internal/supervisor"
	"github.com/fastygo/bot/internal/webui"
)

// DefaultPort is the messenger's loopback port when SERVER_PORT is not set. Bot servers use 18141 and up.
const DefaultPort = 18140

// LoopbackHosts are the Host headers the server always answers (DNS-rebinding guard).
var LoopbackHosts = []string{"localhost", "127.0.0.1", "::1"}

// AllowedHosts returns the loopback hosts plus the comma-separated BOT_ALLOWED_HOSTS.
func AllowedHosts(extra string) []string {
	hosts := append([]string(nil), LoopbackHosts...)
	for h := range strings.SplitSeq(extra, ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

// App is the wired application: its Laravel Go options and the services main needs.
type App struct {
	Options    laravel.Options
	Messenger  *messenger.Service
	Identity   *identity.Service
	Supervisor *supervisor.Supervisor
}

// New wires everything. The database is DATABASE_URL, else SQLite at DataDir()/bot.sqlite.
func New() *App {
	msvc := messenger.New(msgstore.SQL{})
	msvc.RegisterSystem(messenger.BotFatherID, botfather.New(msvc))
	ident := identity.New(idstore.SQL{}, messenger.OwnerID)
	dataDir := DataDir(os.Getenv("BOT_DATA_DIR"))
	sup := supervisor.New("http://127.0.0.1:"+strconv.Itoa(DefaultPort), filepath.Join(dataDir, "runners"))
	a := &App{Messenger: msvc, Identity: ident, Supervisor: sup}
	hosts := LoopbackHosts
	browserLogin := true
	var proxies []string
	deps := httpapi.Deps{Identity: ident, Messenger: msvc, Supervisor: sup}
	a.Options = laravel.Options{
		Configure: func(cfg *config.Config, env *config.Env) {
			if env.String("SERVER_PORT", "") == "" {
				cfg.Server.Port = DefaultPort
			}
			sup.APIURL = "http://127.0.0.1:" + strconv.Itoa(cfg.Server.Port)
			hosts = AllowedHosts(env.String("BOT_ALLOWED_HOSTS", ""))
			browserLogin = env.Bool("BOT_BROWSER_LOGIN", true)
			for p := range strings.SplitSeq(env.String("BOT_TRUSTED_PROXIES", ""), ",") {
				if p = strings.TrimSpace(p); p != "" && p != "*" {
					proxies = append(proxies, p)
				}
			}
			if cfg.Database.URL == "" {
				_ = os.MkdirAll(dataDir, 0o700)
				cfg.Database.URL = "sqlite://" + filepath.ToSlash(filepath.Join(dataDir, "bot.sqlite"))
			}
		},
		Middleware: func(m *laravel.Middleware, _ *config.Config) {
			m.Replace(middleware.TrustHosts{Hosts: hosts})
			// BOT_TRUSTED_PROXIES: extra TLS proxy IPs/CIDRs (Caddy in another container); "*" is ignored.
			m.Proxies = append([]string{"127.0.0.1", "::1"}, proxies...)
		},
		Routes: laravel.Routes{
			Bare: func(route *routing.Router, _ *config.Config) {
				httpapi.Auth(route, ident, browserLogin)
				httpapi.API(route, deps)
				route.Handle("GET /assets/{path...}", http.FileServerFS(webui.FS())).Name("webui.assets")
				route.Fallback(func(r *web.Request) *web.Response {
					if token, method, ok := httpapi.ParseBotPath(r.URL.Path); ok {
						return httpapi.BotAPI(msvc, r, token, method)
					}
					if r.Method == http.MethodGet && !strings.HasPrefix(r.URL.Path, "/api/") {
						return web.HTML(string(webui.Index())).
							WithHeader("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'").
							WithHeader("X-Content-Type-Options", "nosniff")
					}
					return httpapi.Problemf(http.StatusNotFound, "not_found", "no such route")
				}).Name("fallback")
			},
		},
		LogHandler: func(next slog.Handler, _ *config.Env) (slog.Handler, error) { return redacting{next}, nil },
		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: idstore.Migrations(),
		Commands: []laravel.Command{
			&cli.TokenCommand{Identity: ident},
			&cli.PasswordCommand{Identity: ident},
			&cli.LoginURLCommand{Identity: ident, Messenger: msvc},
			&cli.UserCommand{Messenger: msvc},
			&cli.BotFatherCommand{Messenger: msvc},
			&cli.RunCommand{},
			&cli.RunnerCommand{},
			&cli.HealthCommand{},
			&mcp.Command{Messenger: msvc},
		},
	}
	return a
}

// DataDir is BOT_DATA_DIR, else the OS per-user data directory + /fastygo-bot.
func DataDir(override string) string {
	if override != "" {
		return override
	}
	switch runtime.GOOS {
	case "windows":
		if d := os.Getenv("APPDATA"); d != "" {
			return filepath.Join(d, "fastygo-bot")
		}
	case "darwin":
		if h, err := os.UserHomeDir(); err == nil {
			return filepath.Join(h, "Library", "Application Support", "fastygo-bot")
		}
	}
	if d := os.Getenv("XDG_DATA_HOME"); d != "" {
		return filepath.Join(d, "fastygo-bot")
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, ".local", "share", "fastygo-bot")
	}
	return "fastygo-bot-data"
}

var migrating = map[string]bool{"serve": true, "token": true, "login-url": true, "user": true, "botfather": true, "mcp": true}

// NeedsMigrate reports whether args run a command that needs the schema (help never does).
func NeedsMigrate(args []string) bool {
	if len(args) == 0 || !migrating[args[0]] {
		return false
	}
	for _, a := range args[1:] {
		if a == "-h" || a == "--help" {
			return false
		}
	}
	return os.Getenv("BOT_AUTO_MIGRATE") != "false"
}
