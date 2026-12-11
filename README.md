# FastyGo Bot

`github.com/fastygo/bot` — Telegram-shaped bot core that runs **without Telegram**
(PWA / any Go app) on the **same Bot API 10.5 contracts**. Switching to real
Telegram is a transport swap: `core.UpdateSource` + `core.Sender`.

| Transport | Package | Role |
| --- | --- | --- |
| Local / PWA | [`pkg/local`](pkg/local) | In-process Bot API hub, `/bot<token>/<method>`, `/file/bot<token>/<file_path>`, authenticated web chat + SSE |
| Telegram | [`pkg/telegram`](pkg/telegram) | `API` HTTP client (`Do`/`Updates`) + `Client` session (runtime + reliability) |
| BuildY | adapter name only | Embedder owns the shell |

`github.com/go-telegram/bot` is imported **only** by `telegram.NewGoTelegramBot`
and the `pkg/local` integration test that proves the library can talk to the hub.
Polling, webhooks, and send use `telegram.API` (stdlib `net/http`).

## Architecture

```mermaid
flowchart LR
  subgraph shells [Shells]
    PWA["Browser PWA chat"]
    TG["Telegram users"]
    APP["Any Go app"]
  end
  subgraph localhub ["pkg/local Hub"]
    BOTAPI["/bot&lt;token&gt;/method"]
    CHAT["/chat authenticated SSE"]
  end
  subgraph core [Shared contracts]
    API["pkg/botapi Update / Method"]
    IF["core.UpdateSource + Sender"]
    REL["pkg/reliability"]
    ENG["engine.Router"]
    ID["identity + link.Store"]
  end
  subgraph tg ["pkg/telegram"]
    CLI["API + Client"]
  end
  PWA --> CHAT
  APP --> BOTAPI
  CHAT --> API
  BOTAPI --> API
  TG --> CLI
  CLI --> API
  API --> IF
  IF --> REL --> ENG
  ENG --> IF
  ID --- ENG
```

Session handling is blocked by [`pkg/syncgate`](pkg/syncgate) **only when a gate
is provided**. A nil gate means the embedding app does not use blind sync.

## Packages

| Path | Role |
| --- | --- |
| [`pkg/botapi`](pkg/botapi) | Bot API 10.5 Update / Message / Method / Response envelope |
| [`pkg/core`](pkg/core) | `UpdateSource`, `Sender` — engine/adapter depend on these |
| [`pkg/engine`](pkg/engine) | Handlers, middleware, `Router` |
| [`pkg/runtime`](pkg/runtime) | Wires source + sender + reliability + optional gate |
| [`pkg/reliability`](pkg/reliability) | Dedup, priority queue, inactive store, pluggable limiter |
| [`pkg/identity`](pkg/identity) | Opaque `UserID`, local ChatID range, HMAC session |
| [`pkg/link`](pkg/link) | `Link(internal, provider, externalID)` + `/start` migrate tokens |
| [`pkg/local`](pkg/local) | In-process Bot API + PWA chat HTTP |
| [`pkg/telegram`](pkg/telegram) | Telegram HTTP client + session, DeepLink, 403 / my_chat_member, rate policy |
| [`pkg/syncgate`](pkg/syncgate) | Optional no-session-until-synced |
| [`pkg/privacy`](pkg/privacy) | Admin visibility modes |
| [`pkg/envelope`](pkg/envelope) | Opaque signed ciphertext envelopes |
| [`pkg/adapter`](pkg/adapter) | Shared sync-gated boundary (no `TelegramAdapter` type) |
| [`pkg/webapp`](pkg/webapp) | Mini App `initData` + Login Widget validation (stdlib crypto) |
| [`pkg/delivery`](pkg/delivery) | Channel-agnostic outbound envelope (Telegram, Web Push, SSE) |
| [`pkg/events`](pkg/events) | Signed outbound integration webhooks |
| [`pkg/sendapi`](pkg/sendapi) | Inbound HMAC/bearer send API |
| [`pkg/metrics`](pkg/metrics) | Prometheus text + `/healthz` `/readyz` (no extra deps) |
| [`pkg/httpsvc`](pkg/httpsvc) | Combined HTTP surface for the above |
| [`pkg/runner`](pkg/runner) | Blind HTTPS tool API (BotFather-shaped token per tenant) |
| [`pkg/templatepack`](pkg/templatepack) | Niche template packs |
| [`panel`](panel) | Admin control-plane descriptors via `github.com/fastygo/panel` |

Product UI lives in [`github.com/fastygo/botapp`](../@BotApp).

## Local numeric IDs

Non-Telegram users get `botapi.User.ID` / private `Chat.ID` from

`[1<<52, 1<<53)` = `[4503599627370496, 9007199254740992)`.

Telegram user IDs have historically been below 2^52; group IDs are negative.
Every value in this range is a JavaScript-safe integer. `link.Store` binds
`(provider, externalID)` → internal `UserID`, so a migrate to real Telegram
never treats a local ChatID as a Telegram id.

See [`pkg/identity`](pkg/identity).

## Config / run

**PWA, zero Telegram** (default):

```bash
go run ./examples/pwa
# open http://127.0.0.1:8080
```

| Variable | Meaning |
| --- | --- |
| `BOT_TRANSPORT` | `local` (default) or `telegram` |
| `BOT_TOKEN` | Local hub token, shape `<digits>:<secret>` (default `100000:local-pwa-demo`) |
| `LOCAL_ADDR` | HTTP bind (default `127.0.0.1:8080`) |
| `SESSION_SECRET` | HMAC key for PWA session cookies / Bearer tokens |
| `TELEGRAM_BOT_TOKEN` | Required when `BOT_TRANSPORT=telegram` |

The **same** `engine.Router` is used in both modes. Point
`github.com/go-telegram/bot` at the hub with `bot.WithServerURL("http://127.0.0.1:8080")`.

## Invariants

1. Session must not start until `syncgate` reports tip synced **when a gate is set**.
2. Runner never decrypts or logs plaintext bodies (experimental blind path).
3. Markdown / CRM plaintext is never a git-tracked **ciphertext** remote artifact.
4. Industry CRUD uses `RecordStore` (ADR 002); Git envelopes are opt-in.
5. Per-agent keys for data when `admin_blind`; logic keys separate (experiment).
6. SSE subscribers are authenticated (session cookie or Bearer). Query `?user=` is ignored.
7. Never log bot tokens or session secrets.

## Reliability, Mini Apps, delivery (opt-in)

Zero-value `telegram.Options` sends inline (still rate-limited by
`telegram.NewPolicy`) and handles webhooks synchronously. Async webhook and the
outbound Method queue are **opt-in**:

```go
reg := &metrics.Registry{}
client, err := telegram.NewClient(token, gate, engineBot, telegram.Options{
    WebhookSecretToken: os.Getenv("TELEGRAM_WEBHOOK_SECRET"),
    AsyncWebhook:       true,
    AsyncQueue:         true,
    Metrics:            reg,
    Events: events.NewDispatcher(events.WebhookConfig{
        URL:    os.Getenv("BOT_EVENT_WEBHOOK_URL"),
        Secret: []byte(os.Getenv("BOT_EVENT_WEBHOOK_SECRET")),
    }, nil, reg),
})
handler := client.HTTPHandler()
defer client.Shutdown(ctx)

// Optional: log last_error_message / pending_update_count growth.
go client.WatchWebhook(ctx, 30*time.Second)
```

Rate limits follow the [Telegram Bot FAQ](https://core.telegram.org/bots/faq)
approximately: 1 msg/s per chat, 30 msg/s globally, and 20 msg/min per
group/supergroup (negative chat ids) via `telegram.NewPolicy`.
Engine replies use `reliability.PriorityOf`; `EnqueueBroadcast` uses
`PriorityLow`. `429 retry_after` and transient network errors are retried in
`API.Do` (multipart bodies are buffered so a retry resends the full upload).
`my_chat_member` / `403 Forbidden` mark a chat inactive on `Pipeline.Inactive`.

Raw file uploads use `botapi.InputFile` (`FileID`, `FileURL`, `FileBytes`,
`FileReader`) on `sendPhoto` / `sendDocument` / `sendVideo` / `sendAudio` /
`sendVoice` / `sendAnimation`. `telegram.API` sends `multipart/form-data` when
any field holds bytes. `pkg/local` stores uploads in memory, returns a
`file_id`, and serves `getFile` plus `GET /file/bot<token>/<file_path>`.

### Mini Apps and account linking

```go
data, err := webapp.ValidateInitData(rawInitData, botToken, time.Now(), 24*time.Hour)
http.Handle("/miniapp/", webapp.Middleware(webapp.MiddlewareConfig{Token: botToken}, app))

ident := link.NewMemoryStore()
tokens := link.NewTokens([]byte(os.Getenv("LINK_HMAC_SECRET")), ident, 15*time.Minute)
token, _ := tokens.Issue(internalUserID, time.Now())
url := telegram.DeepLink("mybot", token) // https://t.me/mybot?start=<token>, ≤64 chars

engine.New(handler, telegram.OnStartLink(tokens, ident, nil))

markup := &botapi.InlineKeyboardMarkup{
    InlineKeyboard: [][]botapi.InlineKeyboardButton{
        {botapi.WebAppInlineButton("Open", "https://app.example")},
    },
}
_ = client.SetChatMenuButton(ctx, 0, botapi.MenuButtonWebAppValue("App", "https://app.example"))
```

Login Widget: `webapp.ValidateLoginWidget(values, botToken, now, maxAge)`.
Third-party Mini Apps: `webapp.ValidateInitDataSignature` (Ed25519).

### Multi-channel delivery

```go
sse := delivery.NewSSEHub()
vapid, _ := delivery.GenerateVAPIDKeys("mailto:ops@example.com")
push := delivery.NewMemoryPushStore()
router := delivery.NewRouter(
    sse,
    &telegram.DeliveryChannel{SendTo: telegram.ClientSend(client), Identity: ident, Active: func(id int64) bool {
        return !client.Pipeline().Inactive.IsInactive(id)
    }},
    &delivery.WebPushChannel{Store: push, VAPID: vapid},
)
router.Presence = delivery.StaticPresence{} // or a type that reports SSE connections
_ = router.Deliver(ctx, internalUserID, delivery.Message{Text: "hello"})
```

Default fallback: SSE if the user has a live stream, else Telegram, else Web Push.
Rich content is degraded (media → caption/text) for channels that cannot render it.

### Integrations HTTP

```go
mux := httpsvc.New(httpsvc.Options{
    Health:  metrics.NewHealth(),
    Metrics: reg,
    Send: sendapi.Config{
        HMACSecret:  []byte(os.Getenv("BOT_INBOUND_HMAC")),
        BearerToken: os.Getenv("BOT_INBOUND_BEARER"), // alternative to HMAC
        Sender:      delivery.RouterSender{Router: router},
        Idem:        sendapi.NewMemoryIdempotency(24 * time.Hour),
    },
    SSE:    sse,
    Expvar: true,
})
// GET  /healthz  /readyz  /metrics  /debug/vars
// GET  /v1/events?user=<internal id>   (SSE, Last-Event-ID resume)
// POST /v1/send  (Idempotency-Key; HMAC X-Bot-Timestamp + X-Bot-Signature
//                 over timestamp + "." + body, or Authorization: Bearer)
```

Never log bot tokens, webhook secrets, VAPID private keys, or HMAC secrets.
`telegram.Redact` strips `digits:secret` tokens from error strings.

Stores are interfaces (`reliability.InactiveStore`, `link.Store`,
`delivery.PushStore`) with in-memory implementations. Do not hardcode a DB.

## Quick test

```bash
go test ./...
go test -race ./pkg/botapi ./pkg/core ./pkg/engine ./pkg/adapter ./pkg/syncgate \
  ./pkg/reliability ./pkg/clock ./pkg/identity ./pkg/link ./pkg/local ./pkg/telegram ./pkg/runtime \
  ./pkg/webapp ./pkg/delivery ./pkg/events ./pkg/sendapi ./pkg/metrics ./pkg/httpsvc
```

`pkg/records` and `panel` may fail to build in environments without
`golang.org` module proxy access or without the `../@Panel` replace target.

Breaking API notes: [MIGRATION.md](MIGRATION.md).

## License

MIT.
