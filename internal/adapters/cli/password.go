package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"

	"github.com/fastygo/bot/internal/core/identity"
)

// PasswordCommand manages password sign-in accounts for the web client:
//
//	printf '%s\n' "$PASSWORD" | bot password set admin   create or replace (password on stdin, never an argument)
//	bot password rm admin                                remove it
//
// A password account opens the owner's session, like the host token (POST /auth/login, BOT_BROWSER_LOGIN).
type PasswordCommand struct {
	Identity *identity.Service
}

func (*PasswordCommand) Name() string { return "password" }

func (*PasswordCommand) Description() string {
	return "Web sign-in accounts: password set NAME (password on stdin) | password rm NAME"
}

func (*PasswordCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "action", Description: "set NAME | rm NAME", Required: true, Many: true}}
}

func (p *PasswordCommand) Run(ctx context.Context, c *console.Console) error {
	args := c.Args
	switch {
	case len(args) == 2 && args[0] == "set":
		in := c.Input
		if in == nil {
			in = os.Stdin
		}
		line, err := bufio.NewReader(io.LimitReader(in, 4096)).ReadString('\n')
		line = strings.TrimRight(line, "\r\n")
		if (err != nil && !errors.Is(err, io.EOF)) || line == "" {
			_, _ = fmt.Fprintln(c.Stderr(), "pipe the password on stdin (one line)")
			return &console.ExitError{Code: 2}
		}
		if err := p.Identity.SetPassword(ctx, args[1], line); err != nil {
			if errors.Is(err, identity.ErrBadUsername) || errors.Is(err, identity.ErrBadPassword) {
				_, _ = fmt.Fprintln(c.Stderr(), err.Error())
				return &console.ExitError{Code: 2}
			}
			return err
		}
		_, _ = fmt.Fprintf(c.Stderr(), "Password set for %q (web sign-in as the owner).\n", args[1])
		return nil
	case len(args) == 2 && args[0] == "rm":
		if err := p.Identity.DeletePassword(ctx, args[1]); err != nil {
			if errors.Is(err, identity.ErrNotFound) {
				_, _ = fmt.Fprintf(c.Stderr(), "no account %q\n", args[1])
				return &console.ExitError{Code: 1}
			}
			return err
		}
		_, _ = fmt.Fprintln(c.Stderr(), "Removed.")
		return nil
	}
	_, _ = fmt.Fprintln(c.Stderr(), "usage: bot password set NAME (password on stdin) | bot password rm NAME")
	return &console.ExitError{Code: 2}
}
