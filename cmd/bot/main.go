// Command bot is the fastygo messenger (Telegram-like, no Telegram) with a Bot API, BotFather and bot servers.
//
//	bot serve                              messenger + Bot API + web client on 127.0.0.1:18140
//	bot token new                          owner host token (printed once)
//	bot login-url [--user name]            one-time sign-in link for the web client
//	bot user add <username> [name]         add a person
//	bot botfather newbot <name> <username> create a bot (prints its token once); also list|token|setcommands|delete
//	bot run --logic grok --port 18141      a bot server for one bot (BOT_TOKEN in the environment)
//	bot runner start|list|stop|logs        bot servers supervised by `bot serve`
//	bot mcp                                MCP server on stdio (BotFather and messenger tools)
package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/fastygo/bot/bootstrap"
	"github.com/fastygo/bot/internal/version"
)

func main() {
	if len(os.Args) == 2 && (os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println("bot", version.Version)
		return
	}
	os.Exit(run())
}

func run() int {
	wired := bootstrap.New()
	app, err := laravel.New(wired.Options)
	if err == nil {
		defer func() { _ = app.Close() }()
		defer wired.Supervisor.StopAll()
		if bootstrap.NeedsMigrate(os.Args[1:]) {
			if err = app.Call(context.Background(), console.New(nil, os.Stderr, os.Stderr), "migrate", "--force"); err != nil {
				err = fmt.Errorf("migrate: %w", err)
			}
		}
		if err == nil && len(os.Args) > 1 && os.Args[1] == "serve" {
			wired.Messenger.ResumeWebhooks(app.Context(context.Background()))
		}
		if err == nil {
			err = app.Run(context.Background())
		}
	}
	return exitCode(err)
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	code := 1
	if exit, ok := errors.AsType[*console.ExitError](err); ok {
		code, err = exit.Code, exit.Err
	}
	if err != nil {
		console.New(nil, os.Stdout, os.Stderr).Error(err.Error())
	}
	return code
}
