// Command pwa runs a bot without Telegram by default (pkg/local + browser chat).
// Switch the same bot to real Telegram with BOT_TRANSPORT=telegram and
// TELEGRAM_BOT_TOKEN.
//
//	go run ./examples/pwa
//	open http://127.0.0.1:8080
//
//	BOT_TRANSPORT=telegram TELEGRAM_BOT_TOKEN=123:AA... go run ./examples/pwa
package main

import (
	"context"
	"crypto/rand"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/fastygo/bot/pkg/adapter"
	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/commands"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/identity"
	"github.com/fastygo/bot/pkg/local"
	"github.com/fastygo/bot/pkg/reliability"
	"github.com/fastygo/bot/pkg/runtime"
	"github.com/fastygo/bot/pkg/telegram"
)

//go:embed static
var static embed.FS

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	bot := newDemoBot()
	transport := strings.ToLower(strings.TrimSpace(os.Getenv("BOT_TRANSPORT")))
	if transport == "" {
		transport = "local"
	}

	switch transport {
	case "telegram":
		token := os.Getenv("TELEGRAM_BOT_TOKEN")
		if token == "" {
			log.Fatal("TELEGRAM_BOT_TOKEN is required when BOT_TRANSPORT=telegram")
		}
		client, err := telegram.NewClient(token)
		if err != nil {
			log.Fatal(err)
		}
		pipe := reliability.NewPipeline(telegram.NewPolicy())
		rt := runtime.New(runtime.Config{
			Bot:      bot,
			Source:   client,
			Sender:   telegram.GuardSender(client, pipe.Inactive),
			Pipeline: pipe,
			Adapter:  adapter.New(adapter.Telegram),
			OnUpdate: func(u botapi.Update) { telegram.MapMyChatMember(pipe.Inactive, u) },
			OnError:  func(err error) { log.Printf("send: %v", err) },
		})
		log.Printf("telegram transport (swap BOT_TRANSPORT=local for the PWA hub)")
		if err := rt.Run(ctx); err != nil && ctx.Err() == nil {
			log.Fatal(err)
		}
	default:
		runLocal(ctx, bot)
	}
}

func newDemoBot() *engine.Bot {
	reg := commands.DefaultCatalog()
	r := engine.NewRouter(reg)
	r.Command("start", func(_ context.Context, c *engine.Context) error {
		c.Reply("Welcome. This bot uses the Telegram Bot API contract. Try /help or tap a button.", &botapi.InlineKeyboardMarkup{
			InlineKeyboard: [][]botapi.InlineKeyboardButton{
				{{Text: "Ping", CallbackData: "ping"}},
			},
		})
		return nil
	})
	r.Command("help", func(_ context.Context, c *engine.Context) error {
		c.Reply(reg.HelpText(), nil)
		return nil
	})
	r.Callback("ping", func(_ context.Context, c *engine.Context) error {
		c.AnswerCallback("pong", false)
		c.Reply("pong", nil)
		return nil
	})
	r.Text(func(_ context.Context, c *engine.Context) error {
		c.Reply("Echo: "+c.Text, nil)
		return nil
	})
	r.Fallback(func(_ context.Context, c *engine.Context) error {
		return nil
	})
	return r.Bot()
}

func runLocal(ctx context.Context, bot *engine.Bot) {
	addr := os.Getenv("LOCAL_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	secret := []byte(os.Getenv("SESSION_SECRET"))
	if len(secret) == 0 {
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			log.Fatal(err)
		}
		log.Printf("SESSION_SECRET unset; generated an ephemeral key (sessions die on restart)")
	}
	auth, err := identity.NewAuthenticator(secret, 30*24*time.Hour)
	if err != nil {
		log.Fatal(err)
	}
	token := os.Getenv("BOT_TOKEN")
	if token == "" {
		token = "100000:local-pwa-demo"
	}
	hub := local.NewHub(
		local.WithAuthenticator(auth),
		local.WithBot(local.BotInfo{Token: token, Username: "pwa_demo_bot", FirstName: "PWA Demo"}),
	)
	src, sender := hub.Transport(token)
	src.Timeout = 25

	rt := runtime.New(runtime.Config{
		Bot:      bot,
		Source:   src,
		Sender:   sender,
		Pipeline: reliability.NewPipeline(nil),
		Adapter:  adapter.New(adapter.PWA),
		OnError:  func(err error) { log.Printf("send: %v", err) },
	})
	go func() {
		if err := rt.Run(ctx); err != nil && ctx.Err() == nil {
			log.Printf("runtime: %v", err)
		}
	}()

	staticFS, err := fs.Sub(static, "static")
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/chat/", &local.ChatAPI{Hub: hub, Token: token, AllowSignUp: true})
	mux.Handle("/", http.FileServer(http.FS(staticFS)))
	mux.HandleFunc("/bot", func(w http.ResponseWriter, r *http.Request) {
		hub.ServeBotAPI(w, r)
	})
	// /bot<token>/method is not a child of /bot, so catch it here.
	wrapped := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/bot") && r.URL.Path != "/bot" && !strings.HasPrefix(r.URL.Path, "/bot/") {
			hub.ServeBotAPI(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})

	srv := &http.Server{Addr: addr, Handler: wrapped}
	go func() {
		<-ctx.Done()
		_ = srv.Shutdown(context.Background())
	}()
	log.Printf("PWA chat on http://%s  (BOT_TRANSPORT=telegram to use real Telegram)", addr)
	log.Printf("Bot API at http://%s/bot%s/<method>  (token not logged)", addr, redactToken(token))
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func redactToken(token string) string {
	id, _, _ := strings.Cut(token, ":")
	return id + ":***"
}
