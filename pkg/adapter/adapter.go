// Package adapter defines transports that feed Telegram-shaped updates into the engine.
package adapter

import (
	"context"

	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/syncgate"
)

type Name string

const (
	PWA      Name = "pwa"
	Telegram Name = "telegram"
	BuildY   Name = "buildy"
)

// Adapter converts shell-specific input into botapi.Update and renders replies.
type Adapter interface {
	Name() Name
	ReadyForSession(g *syncgate.Gate) error
	HandleUpdate(ctx context.Context, bot *engine.Bot, g *syncgate.Gate, u botapi.Update) ([]botapi.OutgoingMessage, error)
}

// Base embeds sync-before-session for all adapters.
type Base struct {
	AdapterName Name
}

func (b Base) Name() Name { return b.AdapterName }

func (b Base) ReadyForSession(g *syncgate.Gate) error {
	if g == nil {
		return syncgate.ErrSessionDenied
	}
	return g.EnsureSynced()
}

func (b Base) HandleUpdate(ctx context.Context, bot *engine.Bot, g *syncgate.Gate, u botapi.Update) ([]botapi.OutgoingMessage, error) {
	if err := b.ReadyForSession(g); err != nil {
		return nil, err
	}
	return bot.Handle(ctx, u)
}

// PWAAdapter is the browser Telegram-like UX transport.
type PWAAdapter struct{ Base }

func NewPWA() *PWAAdapter { return &PWAAdapter{Base: Base{AdapterName: PWA}} }

// TelegramAdapter is the optional real Telegram Bot API transport.
type TelegramAdapter struct{ Base }

func NewTelegram() *TelegramAdapter {
	return &TelegramAdapter{Base: Base{AdapterName: Telegram}}
}

// BuildYAdapter maps a BuildY agent session to the same bot instance.
type BuildYAdapter struct{ Base }

func NewBuildY() *BuildYAdapter { return &BuildYAdapter{Base: Base{AdapterName: BuildY}} }

var (
	_ Adapter = (*PWAAdapter)(nil)
	_ Adapter = (*TelegramAdapter)(nil)
	_ Adapter = (*BuildYAdapter)(nil)
)
