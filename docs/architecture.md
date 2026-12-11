# Architecture

## Layers

```mermaid
flowchart TB
  subgraph clients [Clients]
    B["Browser / PWA"]
    G["Go app or Bot API library"]
    T["Telegram"]
  end
  subgraph transport [Transports]
    L["pkg/local Hub"]
    C["pkg/telegram API + Client"]
  end
  subgraph core [Core]
    I["core.UpdateSource / core.Sender"]
    R["pkg/runtime"]
    P["pkg/reliability Pipeline"]
    A["pkg/adapter + optional pkg/syncgate"]
    E["pkg/engine Bot / Router"]
  end
  subgraph contract [Contract]
    BA["pkg/botapi"]
  end
  B --> L
  G --> L
  T --> C
  L --> I
  C --> I
  I --> R
  R --> P
  R --> A --> E
  E -- "[]botapi.Method" --> R
  BA -.- I
  BA -.- E
```

1. **Contract — `pkg/botapi`.** Go types that marshal to Telegram Bot API 10.5
   JSON: `Update`, `Message`, reply markups, `Method` implementations
   (`SendMessage`, `SendPhoto`, `EditMessageText`, ...), `InputFile`, and the
   `{ok, result, error_code, description, parameters}` response envelope.
2. **Interfaces — `pkg/core`.** A transport is anything that implements
   `UpdateSource` (`Updates(ctx) ([]botapi.Update, error)`) and `Sender`
   (`Do(ctx, botapi.Method) (json.RawMessage, error)`).
3. **Runtime — `pkg/runtime`.** Pumps updates from the source, drops
   duplicates, passes the optional sync gate, runs the engine, and sends the
   returned methods through the reliability pipeline (inline or queued).
4. **Engine — `pkg/engine`.** Handlers and middleware over a per-update
   `Context`. `Router` dispatches commands, callbacks, text, regex and inline
   queries.
5. **Transports.** `pkg/local` (in-process hub) and `pkg/telegram` (HTTP
   client to `api.telegram.org` or any Bot API server).

## Update flow

1. The transport yields `botapi.Update` values (long polling, webhook, or a
   hub handler).
2. `reliability.Pipeline.Accept` drops repeated `update_id`s.
3. `adapter.Base.HandleUpdate` checks the optional `syncgate.Gate` and calls
   `engine.Bot.Handle`.
4. The bot returns `[]botapi.Method`.
5. Each method passes the inactive-recipient check and rate limiter, then
   `Sender.Do`. With `AsyncQueue`, methods go to a priority queue (replies
   before broadcasts) drained by a worker.

## Design rules

- The core depends only on `pkg/botapi` and the interfaces; no transport is
  imported by the engine. `github.com/go-telegram/bot` is used only by
  `telegram.NewGoTelegramBot` and an interop test.
- No process-wide globals: every component is constructed and injected.
- Stores (`link.Store`, `reliability.InactiveStore`, `delivery.PushStore` (Web Push, frozen),
  `sendapi.IdempotencyStore`, `records.Store`) are interfaces with in-memory
  implementations; production apps provide durable ones.
- Optional features are opt-in through options; zero values are safe.

Decisions are recorded in [adr/](adr).
