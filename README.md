# FastyGo Bot

`github.com/fastygo/bot` — universal Telegram-shaped bot core for FastyGo.

One bot logic, three adapters (stabilize first, split later):

| Adapter | Role |
| --- | --- |
| `pwa` | Telegram-like chat UX in the browser |
| `telegram` | Optional real Telegram Bot API transport |
| `buildy` | BuildY / agent session as the same bot instance |

Shared medium (near-term): **`RecordStore`** for industry app data
(`sqlite` default durable path — [ADR 002](.project/adr/002-data-ports-recordstore-first.md)).  
Optional experiment: **private Git** as an untrusted encrypted object store
(`envelope` + blind Runner).  
Admin works in Cursor on decrypted **logic** (prompts, skills, tools).  
User data privacy modes (`admin_open` | `admin_blind` | `admin_grant`) apply to
the experimental sync track, not as the only way to store CRM rows.

## Packages

| Path | Role |
| --- | --- |
| [`pkg/botapi`](pkg/botapi) | Telegram-like Update / Message / CallbackQuery contracts |
| [`pkg/engine`](pkg/engine) | Handlers, middleware, bot runtime |
| [`pkg/syncgate`](pkg/syncgate) | **No session start until remote tip is synced** |
| [`pkg/privacy`](pkg/privacy) | Admin visibility modes |
| [`pkg/envelope`](pkg/envelope) | Opaque signed ciphertext envelopes |
| [`pkg/adapter`](pkg/adapter) | Shared sync-gated adapter boundary |
| [`pkg/telegram`](pkg/telegram) | go-telegram/bot polling and webhook transport |
| [`pkg/webapp`](pkg/webapp) | Mini App `initData` + Login Widget validation (stdlib crypto) |
| [`pkg/link`](pkg/link) | Telegram↔PWA account linking tokens and identity store |
| [`pkg/delivery`](pkg/delivery) | Channel-agnostic outbound envelope (Telegram, Web Push, SSE) |
| [`pkg/events`](pkg/events) | Signed outbound integration webhooks |
| [`pkg/sendapi`](pkg/sendapi) | Inbound HMAC/bearer send API |
| [`pkg/metrics`](pkg/metrics) | Prometheus text + `/healthz` `/readyz` (no extra deps) |
| [`pkg/httpsvc`](pkg/httpsvc) | Combined HTTP surface for the above |
| [`pkg/runner`](pkg/runner) | Blind HTTPS tool API (BotFather-shaped token per tenant) |
| [`pkg/templatepack`](pkg/templatepack) | Niche template packs |
| [`panel`](panel) | Admin control-plane descriptors via `github.com/fastygo/panel` |

Product UI lives in [`github.com/fastygo/botapp`](../@BotApp).

## Project documentation

The implementation roadmap, near-term plan, and LLM-friendly progress tracker
are in [`.project/README.md`](.project/README.md).

## Invariants

1. Session must not start until `syncgate` reports tip synced **when blind sync is enabled**.
2. Runner never decrypts or logs plaintext bodies (experimental blind path).
3. Markdown / CRM plaintext is never a git-tracked **ciphertext** remote artifact.
4. Industry CRUD uses `RecordStore` (ADR 002); Git envelopes are opt-in.
5. Per-agent keys for data when `admin_blind`; logic keys separate (experiment).
6. One Cursor SDK key per tenant during stabilization; Git remote only if sync experiment is on.

## Reliability, Mini Apps, delivery (opt-in)

Zero-value `telegram.Options` keeps previous behaviour (immediate send, sync
webhook). Reliability features are **opt-in**:

```go
rec := telegram.NewMemoryRecipients()
dedup := telegram.NewMemoryDedup(24 * time.Hour)
reg := &metrics.Registry{}
client, err := telegram.NewClient(token, gate, engineBot, telegram.Options{
    WebhookSecretToken: os.Getenv("TELEGRAM_WEBHOOK_SECRET"),
    Dedup:              dedup,
    Recipients:         rec,
    Queue:              &telegram.QueueConfig{Size: 256, Workers: 2},
    AsyncWebhook:       true,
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

Rate limits follow the [Telegram Bot FAQ](https://core.telegram.org/bots/faq):
about 1 msg/s per chat, 20 msg/min per group, about 30 msg/s globally.
Interactive engine replies use the high-priority queue; `EnqueueBroadcast`
uses the low-priority lane. `429 retry_after` is still retried in `callAPI`.
`my_chat_member` / `403 Forbidden` mark a chat inactive in `RecipientStore`.

### Mini Apps and account linking

```go
data, err := webapp.ValidateInitData(rawInitData, botToken, time.Now(), 24*time.Hour)
http.Handle("/miniapp/", webapp.Middleware(webapp.MiddlewareConfig{Token: botToken}, app))

ident := link.NewMemoryStore()
tokens := link.NewTokens([]byte(os.Getenv("LINK_HMAC_SECRET")), ident, 15*time.Minute)
token, _ := tokens.Issue(internalUserID, time.Now())
url := link.DeepLink("mybot", token) // https://t.me/mybot?start=<token>, ≤64 chars

engine.New(handler, link.OnStart(tokens, ident, nil))

markup := &botapi.ReplyMarkup{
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
    &delivery.TelegramChannel{SendTo: /* client.SendOutgoing */, Identity: ident, Active: func(id int64) bool {
        r, ok := rec.Get(id)
        return !ok || r.Status == telegram.RecipientActive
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

Stores are interfaces (`DedupStore`, `RecipientStore`, `link.Store`,
`delivery.PushStore`) with in-memory implementations. Do not hardcode a DB.

## Quick test

```bash
go test ./...
# packages this change touches, with the race detector:
go test -race ./pkg/telegram ./pkg/webapp ./pkg/link ./pkg/delivery \
  ./pkg/events ./pkg/sendapi ./pkg/metrics ./pkg/httpsvc ./pkg/httpsig ./pkg/clock
```

`pkg/records` and `panel` may fail to build in environments without
`golang.org` module proxy access or without the `../@Panel` replace target.

## License

MIT.
