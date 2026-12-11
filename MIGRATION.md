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

```go
// before
c.Reply("hi", &botapi.ReplyMarkup{InlineKeyboard: [][]botapi.InlineKeyboardButton{{{Text: "OK", CallbackData: "ok"}}}})
out := []botapi.OutgoingMessage

// after
c.Reply("hi", &botapi.InlineKeyboardMarkup{InlineKeyboard: [][]botapi.InlineKeyboardButton{{{Text: "OK", CallbackData: "ok"}}}})
out := []botapi.Method
```

`engine.Bot.Handle` returns `[]botapi.Method`. Helpers:

- `c.Reply`, `c.AnswerCallback`, `c.EditMessage`, `c.SendChatAction`, `c.Do(m)`

Compat shim: `botapi.OutgoingMessage.ToMethod()`, `botapi.OutgoingFromMethod`,
and `botapi.MethodsFromOutgoing`. The mixed `botapi.ReplyMarkup` struct is now
`botapi.LegacyMarkup`. Helper constructors that used to share Method type names
are `OutgoingText`, `OutgoingSendPhoto`, `OutgoingCallback`, `OutgoingEdit`,
`OutgoingInline`, …

`telegram.Client` (go-telegram session) still sends `[]OutgoingMessage`.
`telegram.API` / `Client.Do` speak Method JSON. Convert at the boundary.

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

`telegram.API` and `telegram.Client` both implement them (`Client` embeds an
HTTP API for `Do`/`Updates`; `StartPolling` still uses go-telegram/bot).
`pkg/local.Source` / `pkg/local.Sender` implement them for the in-process hub.
`pkg/adapter` no longer has `TelegramAdapter` / `PWAAdapter` types. Use
`adapter.New(adapter.Telegram)` / `adapter.New(adapter.PWA)` for the sync-gate
boundary, and construct transports in `pkg/telegram` / `pkg/local`.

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
