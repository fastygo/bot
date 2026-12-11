# FastyGo Bot

Build Telegram-compatible bots that run **with or without Telegram**.
`github.com/fastygo/bot` gives you the Telegram Bot API 10.5 contract
(updates, methods, keyboards, files, webhooks) as plain Go types, an engine
and router for bot logic, and two interchangeable transports: an in-process
Bot API hub for your own web app / PWA / Go service, and a reliable Telegram
client. Write the bot once against the local hub; moving it to Telegram is a
transport swap, not a rewrite.

[Getting started](docs/getting-started.md) ·
[Architecture](docs/architecture.md) ·
[Transports](docs/transports.md) ·
[Changelog](CHANGELOG.md) ·
[Migration](MIGRATION.md)

## Features

- **Bot API 10.5 wire format** — `botapi.Update` / `botapi.Method` marshal to
  the exact JSON Telegram sends and accepts; golden tests use real payloads.
- **Run without Telegram** — `pkg/local` serves `/bot<token>/<method>`,
  `getUpdates`, webhooks, file uploads and `getFile`, plus an authenticated
  browser chat API with SSE. `go-telegram/bot` works against it unchanged.
- **One router everywhere** — `engine.Router`: commands, callback prefixes,
  text, regex, inline queries, middleware, fallback.
- **Production Telegram transport** — long polling or webhooks (secret token,
  async workers), 429/network retries, polling with exponential backoff, multipart uploads, Telegram rate limits
  (30/s global, 1/s per chat, 20/min per group), `update_id` dedup,
  blocked-user tracking (403 / `my_chat_member`), token redaction.
- **Identity across channels** — internal user ids bound to providers
  (`local`, `telegram`), `/start <token>` account linking, Mini App `initData`
  and Login Widget validation.
- **Multi-channel delivery** — one message to SSE or Telegram with fallback
  and graceful degradation (Web Push is frozen, opt-in via `-tags webpush`).
- **Integrations** — HMAC-signed outbound events, inbound `POST /v1/send` with
  idempotency, Prometheus metrics, `/healthz` and `/readyz`.
- **Small footprint** — stdlib HTTP and crypto; no globals; every store is an
  interface with an in-memory default.

## Quickstart

Requires Go 1.25+.

**Without Telegram (local hub + browser chat):**

```bash
go run ./examples/pwa
# open http://127.0.0.1:8080
```

**Same bot on Telegram** (token from [@BotFather](https://t.me/BotFather)):

```bash
BOT_TRANSPORT=telegram TELEGRAM_BOT_TOKEN=<token> go run ./examples/pwa
```

**Minimal bot in your own code:**

```go
r := engine.NewRouter(commands.DefaultCatalog())
r.Command("start", func(_ context.Context, c *engine.Context) error {
	c.Reply("Hello!", nil)
	return nil
})
r.Text(func(_ context.Context, c *engine.Context) error {
	c.Reply("Echo: "+c.Text, nil)
	return nil
})
bot := r.Bot()

// Local: in-process Bot API hub.
hub := local.NewHub(local.WithBot(local.BotInfo{Token: "100000:local-secret"}))
src, sender := hub.Transport("100000:local-secret")
go runtime.New(runtime.Config{Bot: bot, Source: src, Sender: sender}).Run(ctx)

// Telegram: same bot, different transport.
client, err := telegram.NewClient(os.Getenv("TELEGRAM_BOT_TOKEN"), nil, bot, telegram.Options{})
if err != nil {
	log.Fatal(err)
}
client.StartPolling(ctx)
```

See [docs/getting-started.md](docs/getting-started.md) for the full walkthrough.

## Architecture

```mermaid
flowchart LR
  subgraph shells [Clients]
    PWA["Browser / PWA"]
    APP["Go app or any Bot API client"]
    TG["Telegram users"]
  end
  subgraph transports [Transports]
    LOCAL["pkg/local Hub<br/>Bot API + chat/SSE"]
    TGC["pkg/telegram<br/>API + Client"]
  end
  subgraph core [Shared core]
    IF["core.UpdateSource / core.Sender"]
    RT["pkg/runtime + pkg/reliability"]
    ENG["engine.Router"]
    API["pkg/botapi (Bot API 10.5)"]
  end
  PWA --> LOCAL
  APP --> LOCAL
  TG --> TGC
  LOCAL --> IF
  TGC --> IF
  IF --> RT --> ENG
  ENG -- "[]botapi.Method" --> RT
  API -.- IF
```

Details: [docs/architecture.md](docs/architecture.md).

## Packages

| Package | Purpose |
| --- | --- |
| [`pkg/botapi`](pkg/botapi) | Bot API 10.5 types, methods, reply markup, `InputFile`, response envelope |
| [`pkg/core`](pkg/core) | `UpdateSource` and `Sender` transport interfaces, `Pump` |
| [`pkg/engine`](pkg/engine) | Handler `Context`, middleware, `Router` |
| [`pkg/commands`](pkg/commands) | Portable command catalog and help text |
| [`pkg/runtime`](pkg/runtime) | Wires source, sender, reliability and optional sync gate |
| [`pkg/reliability`](pkg/reliability) | Dedup, priority send queue, inactive recipients, rate-limit policies |
| [`pkg/local`](pkg/local) | In-process Bot API hub and authenticated web chat (SSE) |
| [`pkg/telegram`](pkg/telegram) | Telegram HTTP client, polling/webhook session, rate policy, deep links |
| [`pkg/identity`](pkg/identity) | Internal user ids, local chat id range, HMAC sessions |
| [`pkg/link`](pkg/link) | Provider bindings and one-time `/start` link tokens |
| [`pkg/webapp`](pkg/webapp) | Mini App `initData` and Login Widget validation, middleware |
| [`pkg/delivery`](pkg/delivery) | Channel-agnostic delivery: SSE, Telegram (Web Push frozen, `-tags webpush`) |
| [`pkg/events`](pkg/events) | Signed outbound integration webhooks |
| [`pkg/sendapi`](pkg/sendapi) | Inbound `POST /v1/send` (HMAC or bearer, idempotency) |
| [`pkg/httpsig`](pkg/httpsig) | HMAC-SHA256 request signing |
| [`pkg/metrics`](pkg/metrics) | Prometheus text metrics, `/healthz`, `/readyz` |
| [`pkg/httpsvc`](pkg/httpsvc) | One mux for health, metrics, send API and SSE |
| [`pkg/records`](pkg/records) | `RecordStore` port: memory, SQLite, Postgres |
| [`pkg/syncgate`](pkg/syncgate) | Optional "no session until synced" gate |
| [`pkg/adapter`](pkg/adapter) | Named, sync-gated boundary into the engine |
| [`pkg/privacy`](pkg/privacy) | Admin visibility modes |
| [`pkg/templatepack`](pkg/templatepack) | Bot template manifests (`bot.json`) |
| [`pkg/envelope`](pkg/envelope), [`pkg/runner`](pkg/runner) | Experimental blind ciphertext sync |
| [`pkg/clock`](pkg/clock) | Real and fake clocks for tests |
| [`panel`](panel) | Admin panel descriptors via `github.com/fastygo/panel` |

## Configuration

The library takes configuration as Go values; it reads no environment
variables. The examples use:

| Variable | Used by | Default | Meaning |
| --- | --- | --- | --- |
| `BOT_TRANSPORT` | `examples/pwa` | `local` | `local` or `telegram` |
| `BOT_TOKEN` | `examples/pwa` | `100000:local-pwa-demo` | Local hub token, `<digits>:<secret>` |
| `LOCAL_ADDR` | `examples/pwa` | `127.0.0.1:8080` | HTTP listen address |
| `SESSION_SECRET` | `examples/pwa` | random per start | HMAC key for chat sessions (set it to keep sessions across restarts) |
| `TELEGRAM_BOT_TOKEN` | `examples/pwa` | — | Required with `BOT_TRANSPORT=telegram` |

Key Go options: `telegram.Options` (webhook secret, async webhook/queue,
allowed updates, pipeline, metrics, events), `runtime.Config`,
`local.BotInfo`, `sendapi.Config`, `events.WebhookConfig`.

## Security

- Never log bot tokens, webhook secrets, session keys or VAPID private keys;
  `telegram.Redact` strips tokens from error text.
- Set `telegram.Options.WebhookSecretToken`; requests without the matching
  `X-Telegram-Bot-Api-Secret-Token` get `401`.
- Web chat and SSE trust only the session cookie or `Authorization: Bearer`;
  `?user=` and `X-User-ID` are ignored.
- Local chat ids live in `[2^52, 2^53)` and are never treated as Telegram ids.
- Validate Mini App data server-side with `webapp.ValidateInitData`.

More: [docs/security.md](docs/security.md).

## Documentation

- [Getting started](docs/getting-started.md)
- [Architecture](docs/architecture.md)
- [Transports: local vs Telegram, migration path](docs/transports.md)
- [Identity and account linking](docs/identity.md)
- [Reliability](docs/reliability.md)
- [Integrations: delivery, send API, events, metrics](docs/integrations.md)
- [Data: records, templates, privacy](docs/data.md)
- [Security](docs/security.md)
- [Architecture decisions](docs/adr)
- [Roadmap](docs/roadmap.md)
- [Contributing](CONTRIBUTING.md)

## Development

```bash
make test      # go test ./...
make race      # go test -race ./...
make lint      # go vet + staticcheck
```

`panel` depends on `github.com/fastygo/panel` through
`replace => ../@Panel`; clone it next to this repository
(`git clone https://github.com/fastygo/panel ../@Panel`).

## License

MIT, see [LICENSE](LICENSE).
