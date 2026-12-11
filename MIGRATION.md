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
`[]botapi.Method`. `telegram.API` / `Client.Do` POST Method JSON.

Media envelopes `botapi.OutgoingPhoto` / `OutgoingDocument` / `OutgoingVideo`
remain for `delivery.Message` (file_id or HTTP URL via `FileRef()`). Raw byte
uploads are not represented on Method JSON.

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
(update_id dedup, 403 / my_chat_member inactive store, ~30/s global + 1/s per chat).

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

Migrate PWA → Telegram: `IssueStartToken` + `telegram.DeepLink` + `MigrateTelegram`.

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
srv := http.Server{Handler: hub.BotAPI()}
b, err := bot.New("123:secret", bot.WithServerURL(srv.URL))
```
