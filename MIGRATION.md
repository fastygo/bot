# Migration

This module now speaks **Telegram Bot API 10.5 JSON** on the wire. Bots that
already use the engine keep working after the following replacements. Breaking
changes are intentional.

## Incoming `Message.Date` / `EditDate`

These fields are `int64` Unix seconds, not `time.Time`.

```go
// before
msg.Date.Unix()
time.Unix(1700000000, 0)

// after
msg.Date // already unix
time.Unix(msg.Date, 0)
```

Telegram JSON `"date":1700000000` now unmarshals. `time.Time` previously failed.

## Outgoing methods instead of `OutgoingMessage`

Engine handlers queue `botapi.Method` values (`sendMessage`, `editMessageText`, …).
The `OutgoingMessage` shim, `LegacyMarkup`, `ToMethod` / `OutgoingFromMethod` /
`MethodsFromOutgoing`, and `OutgoingText` / `OutgoingSendPhoto` / `OutgoingCallback`
/ `OutgoingEdit` / `OutgoingInline` constructors are **removed**.

```go
// before
c.Reply("hi", &botapi.ReplyMarkup{InlineKeyboard: [][]botapi.InlineKeyboardButton{{{Text: "OK", CallbackData: "ok"}}}})
out := []botapi.OutgoingMessage
_ = client.Send(ctx, out)

// after
c.Reply("hi", &botapi.InlineKeyboardMarkup{InlineKeyboard: [][]botapi.InlineKeyboardButton{{{Text: "OK", CallbackData: "ok"}}}})
out := []botapi.Method
_ = client.Send(ctx, out)
```

`engine.Bot.Handle` returns `[]botapi.Method`. Helpers:

- `c.Reply`, `c.AnswerCallback`, `c.EditMessage`, `c.SendChatAction`, `c.Do(m)`

`telegram.Client.Send` / `EnqueueBroadcast` and `delivery.ToMethods` take
`[]botapi.Method`. `telegram.API` / `Client.Do` POST Method JSON, or
multipart/form-data when a field is a raw upload.

Media envelopes `botapi.OutgoingPhoto` / `OutgoingDocument` / `OutgoingVideo`
remain for `delivery.Message`. Use `InputFile()` (file_id, HTTP URL, or `Data`
bytes). `sendPhoto.photo` (and document/video/audio/voice/animation) is
`botapi.InputFile`, not `string`:

```go
&botapi.SendPhoto{ChatID: botapi.NewChatID(1), Photo: botapi.FileID("AgAC-…")}
&botapi.SendDocument{ChatID: id, Document: botapi.FileURL("https://example/a.pdf")}
&botapi.SendVideo{ChatID: id, Video: botapi.FileBytes("clip.mp4", data)}
```

`telegram.API` buffers `io.Reader` uploads before the first attempt so a 429
retry resends the same body. `pkg/local` accepts the same multipart
(`attach://name` or a file part named `photo` / `document` / …), stores bytes
in memory, and implements `getFile` + `GET /file/bot<token>/<file_path>`.

## Reply markup types

Use one of:

- `InlineKeyboardMarkup`
- `ReplyKeyboardMarkup`
- `ReplyKeyboardRemove` (`remove_keyboard: true`)
- `ForceReply` (`force_reply: true`)

They implement `botapi.ReplyMarkup` and marshal to the correct JSON object.

## Transports: `UpdateSource` + `Sender`

```go
type UpdateSource interface {
    Updates(ctx context.Context) ([]botapi.Update, error)
}
type Sender interface {
    Do(ctx context.Context, m botapi.Method) (json.RawMessage, error)
}
```

`telegram.API` and `telegram.Client` both implement them. `Client.StartPolling`,
`Send`, and `HTTPHandler` use `telegram.API` plus `pkg/runtime` /
`pkg/reliability` (go-telegram/bot is not on this path).
`pkg/local.Source` / `pkg/local.Sender` implement them for the in-process hub.
`pkg/adapter` no longer has `TelegramAdapter` / `PWAAdapter` types. Use
`adapter.New(adapter.Telegram)` / `adapter.New(adapter.PWA)` for the sync-gate
boundary, and construct transports in `pkg/telegram` / `pkg/local`.

## telegram.Client reliability types

Removed from `pkg/telegram`: `DedupStore` / `MemoryDedup` / `NewMemoryDedup`,
`Recipient` / `RecipientStore` / `MemoryRecipients` / `NewMemoryRecipients`,
`SendQueue` / `QueueConfig` / `PriorityBroadcast` / `ApplyOutgoing`,
`Options.Dedup` / `Recipients` / `Queue` / `SkipGetMe`, `Client.Bot()`.

Use instead:

```go
client, err := telegram.NewClient(token, gate, engineBot, telegram.Options{
    WebhookSecretToken: os.Getenv("TELEGRAM_WEBHOOK_SECRET"),
    AsyncWebhook:       true,
    AsyncQueue:         true, // optional Method send queue
    Metrics:            reg,
})
_ = client.Send(ctx, []botapi.Method{&botapi.SendMessage{ChatID: botapi.NewChatID(1), Text: "hi"}})
active := !client.Pipeline().Inactive.IsInactive(chatID)
```

`Options.Pipeline` defaults to `reliability.NewPipeline(telegram.NewPolicy())`
(update_id dedup, 403 / my_chat_member inactive store, ~30/s global, 1/s per
chat, 20/min per group/supergroup for negative chat ids).

`link.DeepLink` / `link.OnStart` moved to `telegram.DeepLink` /
`telegram.OnStartLink`. `delivery.TelegramChannel` is `telegram.DeliveryChannel`.

## Optional syncgate

`adapter.Base.ReadyForSession(nil)` **allows** the session (embedding without
blind sync). Previously nil was `ErrSessionDenied`. Pass `syncgate.New(...)`
only when you need the gate. `syncgate.Gate` is mutex-protected.

## Identity / link store

```go
store.Link(internalUserID, "local", external)
store.Link(internalUserID, "telegram", telegramUserID)
store.Link(internalUserID, "webapp", telegramUserID) // canonicalizes to telegram
```

Migrate PWA → Telegram: `link.Tokens.Issue` + `telegram.DeepLink` + `telegram.OnStartLink` (see below).

Local chat IDs occupy `[1<<52, 1<<53)`. Do not persist them as Telegram ids.

## SSE

Delivery streams must authenticate with a session cookie (`fastygo_bot_session`)
or `Authorization: Bearer`. `?user=` and `X-User-ID` are never trusted.

## Router

```go
r := engine.NewRouter(commands.DefaultCatalog())
r.Command("start", h)
r.Callback("prefix", h)
r.Text(h)
r.Regex(re, h)
r.InlineQuery(h)
r.Fallback(h)
r.Use(mw)
bot := r.Bot()
```

Works on local and Telegram transports unchanged.

## go-telegram/bot against pkg/local

```go
hub := local.NewHub(local.WithBot(local.BotInfo{Token: "123:secret", FirstName: "Bot"}))
srv := httptest.NewServer(hub.BotAPI()) // or any http.Server serving hub.BotAPI()
b, err := bot.New("123:secret", bot.WithServerURL(srv.URL))
```

## Removed aliases (cleanup)

| Removed | Use instead |
| --- | --- |
| `engine.Context.Replies()` | `Methods()` |
| `commands.DefaultRegistry()` | `commands.DefaultCatalog()` |
| `commands.Registry.Lookup(name)` | `Get(name)` |
| `commands.Registry.Commands()` | `List()` |
| `link.NewStore()` | `link.NewMemoryStore()` |
| `telegram.Channel`, `telegram.NewChannel(api)` | `*telegram.API` (implements `core.Sender`) |

`telegram.DeliveryChannel.SendTo` now has the named type `telegram.SenderFunc`
(same signature).

## One account-linking flow

`link.Tokens` is the only linking mechanism (signed, expiring, single-use,
works on any instance). Removed:

| Removed | Use instead |
| --- | --- |
| `link.MemoryStore.IssueStartToken(internal, ttl)` | `link.NewTokens(secret, store, ttl).Issue(string(internal), now)` |
| `link.MemoryStore.ConsumeStartToken(token)` | `tokens.Consume(token, now)` |
| `link.MemoryStore.MigrateTelegram(token, tgID)` | `tokens.Redeem(token, identity.ProviderTelegram, tgID, now)` or `telegram.OnStartLink` |
| `link.ErrNotFound`, `ErrTokenUsed`, `ErrTokenExpired` | `link.ErrToken` (invalid/expired), `link.ErrUsed` |
| `link.StartPayload(text)`, `telegram.OnStart(text)` | `engine.StartPayload(text)` |
| `telegram.OnStartLink(tokens, store, em)` | `telegram.OnStartLink(tokens, em)` (the store comes from `tokens`) |

`Tokens.Consume` now returns `link.ErrNoStore` when the tokens were created
without a store, because single use cannot be enforced without one.

## Polling retries

`core.Pump` and everything built on it (`runtime.Runtime.Run`,
`telegram.Client.StartPolling`, `telegram.RunPolling`) used to return on the
first `getUpdates` error. They now retry transient errors with exponential
backoff and return only on `ctx` cancellation or a fatal error (401, 404,
other 4xx, webhook 409, `core.Permanent`). If you restarted polling in a loop
yourself, remove the loop and, if needed, set `PumpOptions.MaxRetries` or
`OnRetry` through `telegram.Options.Poll` / `runtime.Config.Poll`.
`telegram.RunPolling` now returns the fatal error instead of `nil`; use
`client.Poll(ctx)` to get it from a `Client`. Custom `core.UpdateSource`
implementations should wrap unrecoverable errors with `core.Permanent`.

## Web Push is opt-in

`delivery.WebPushChannel`, `PushStore`, `MemoryPushStore`,
`PushSubscription`, `VAPIDKeys` and `GenerateVAPIDKeys` now compile only with
`-tags webpush`. The feature is frozen; if you use it, add the tag to your
build. `delivery.WebPush` (the channel name) is unchanged.

