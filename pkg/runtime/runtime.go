// Package runtime wires UpdateSource + Sender + engine with the shared
// reliability pipeline and an optional syncgate.
package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/fastygo/bot/pkg/adapter"
	"github.com/fastygo/bot/pkg/botapi"
	"github.com/fastygo/bot/pkg/core"
	"github.com/fastygo/bot/pkg/engine"
	"github.com/fastygo/bot/pkg/reliability"
	"github.com/fastygo/bot/pkg/syncgate"
)

// Config is a fully in-process bot runtime. No globals.
type Config struct {
	Bot      *engine.Bot
	Source   core.UpdateSource
	Sender   core.Sender
	Pipeline *reliability.Pipeline
	Gate     *syncgate.Gate // optional; nil = no sync gate
	Adapter  adapter.Base
	// OnError is called when handling or sending fails. Must not log secrets.
	OnError func(error)
	// OnUpdate is called after dedup, before the engine. Use it for
	// transport-specific update side effects (e.g. telegram my_chat_member).
	OnUpdate func(botapi.Update)
	// OnDedup is called when Accept drops a duplicate update_id.
	OnDedup func(botapi.Update)
	// AsyncQueue, when true, enqueues outgoing methods instead of sending
	// inline. Caller should run Pipeline.RunQueue alongside Run.
	AsyncQueue bool
}

// Runtime is a configured bot loop.
type Runtime struct {
	cfg Config
}

// New returns a Runtime for cfg.
func New(cfg Config) *Runtime {
	if cfg.Pipeline == nil {
		cfg.Pipeline = reliability.NewPipeline(nil)
	}
	if cfg.Adapter.Name() == "" {
		cfg.Adapter = adapter.New(adapter.Local)
	}
	return &Runtime{cfg: cfg}
}

// Handle runs one update through dedup, the optional gate, the bot and the sender.
func (rt *Runtime) Handle(ctx context.Context, u botapi.Update) error {
	if rt.cfg.Pipeline != nil && !rt.cfg.Pipeline.Accept(u) {
		if rt.cfg.OnDedup != nil {
			rt.cfg.OnDedup(u)
		}
		return nil
	}
	if rt.cfg.OnUpdate != nil {
		rt.cfg.OnUpdate(u)
	}
	methods, err := rt.cfg.Adapter.HandleUpdate(ctx, rt.cfg.Bot, rt.cfg.Gate, u)
	if err != nil {
		return err
	}
	for _, m := range methods {
		if rt.cfg.AsyncQueue && rt.cfg.Pipeline != nil {
			rt.cfg.Pipeline.Enqueue(m)
			continue
		}
		if _, err := rt.send(ctx, m); err != nil && !errors.Is(err, reliability.ErrRecipientInactive) {
			if rt.cfg.OnError != nil {
				rt.cfg.OnError(err)
			} else {
				return err
			}
		}
	}
	return nil
}

func (rt *Runtime) send(ctx context.Context, m botapi.Method) (json.RawMessage, error) {
	if rt.cfg.Sender == nil {
		return nil, fmt.Errorf("runtime: nil sender")
	}
	if rt.cfg.Pipeline != nil {
		return rt.cfg.Pipeline.Send(ctx, rt.cfg.Sender, m)
	}
	return rt.cfg.Sender.Do(ctx, m)
}

// Run pumps Source until ctx is done.
func (rt *Runtime) Run(ctx context.Context) error {
	if rt.cfg.Source == nil {
		return fmt.Errorf("runtime: nil source")
	}
	return core.Pump(ctx, rt.cfg.Source, rt.Handle)
}
