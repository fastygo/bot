// Package adapter defines the optional sync-gated boundary that feeds Bot API
// updates into the engine. Transports themselves live in pkg/local (in-process
// hub / PWA) and pkg/telegram.
package adapter

import (
	"context"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/syncgate"
)

// Name identifies a transport shell.
type Name string

const (
	PWA      Name = "pwa"
	Telegram Name = "telegram"
	BuildY   Name = "buildy"
	Local    Name = "local"
)

// Adapter converts shell-specific input into botapi.Update and collects Method replies.
type Adapter interface {
	Name() Name
	ReadyForSession(g *syncgate.Gate) error
	HandleUpdate(ctx context.Context, bot *engine.Bot, g *syncgate.Gate, u botapi.Update) ([]botapi.Method, error)
}

// Base embeds optional sync-before-session for all adapters.
// A nil gate means the embedding app does not use blind sync — sessions run.
type Base struct {
	AdapterName Name
}

// New returns the adapter boundary for the named transport shell.
func New(name Name) Base { return Base{AdapterName: name} }

// NewTelegram returns the Telegram-named adapter boundary.
func NewTelegram() Base { return New(Telegram) }

// NewPWA returns the PWA-named adapter boundary.
func NewPWA() Base { return New(PWA) }

// Name returns the transport shell name.
func (b Base) Name() Name { return b.AdapterName }

// ReadyForSession returns nil when g is nil or synced, else the gate error.
func (b Base) ReadyForSession(g *syncgate.Gate) error {
	if g == nil {
		return nil
	}
	return g.EnsureSynced()
}

// HandleUpdate runs u through bot after the optional sync gate allows the session.
func (b Base) HandleUpdate(ctx context.Context, bot *engine.Bot, g *syncgate.Gate, u botapi.Update) ([]botapi.Method, error) {
	if err := b.ReadyForSession(g); err != nil {
		return nil, err
	}
	return bot.Handle(ctx, u)
}

// NewBuildY returns the named stub for the BuildY embed surface. The embedder
// owns the actual transport; this package only preserves the adapter name.
func NewBuildY() Base { return New(BuildY) }

var _ Adapter = Base{}
