# Transports

A transport implements `core.UpdateSource` and `core.Sender`. The engine and
your handlers never know which one is running.

| | `pkg/local` | `pkg/telegram` |
| --- | --- | --- |
| Where updates come from | In-process users (web chat, tests, Go code) or any Bot API client | Telegram (`getUpdates` or webhook) |
| Network | None required; optional HTTP | `api.telegram.org` or a custom Bot API server |
| Bot API surface | `/bot<token>/<method>`, `/file/bot<token>/<path>` | Telegram's own |
| Users | Local identities, chat ids in `[2^52, 2^53)` | Telegram users |
| Typical use | PWA / web app / embedded bot, development, CI | Production Telegram bot |

## Local hub (`pkg/local`)

`local.Hub` keeps bots, users, chats, messages and files in memory and answers
Bot API methods exactly as Telegram would (`getMe`, `getUpdates`,
`sendMessage`, `editMessageText`, `answerCallbackQuery`, `sendPhoto` and other
media, `getFile`, `setWebhook`, ...). Unknown methods return a Bot API `404`
error.

```go
hub := local.NewHub(
	local.WithAuthenticator(auth), // required for the web chat
	local.WithBot(local.BotInfo{Token: "100000:secret", Username: "my_bot", FirstName: "My Bot"}),
)

// In-process transport for pkg/runtime.
src, sender := hub.Transport("100000:secret")

// HTTP Bot API for any client, including github.com/go-telegram/bot
// (bot.WithServerURL) or a bot written in another language.
mux.Handle("/", hub.BotAPI())
```

Ways to feed updates:

- **Web chat** — `local.ChatAPI` mounted at `/chat/`:
  `POST /session` (create user, returns session token and cookie),
  `POST /messages` `{text}`, `POST /callback` `{message_id, data}`,
  `GET /me`, `GET /stream` (SSE of bot messages as Bot API `Message` JSON).
  Every call except `/session` needs the session cookie or
  `Authorization: Bearer <token>`.
- **Go code** — `hub.UserMessage`, `hub.UserCallback`, `hub.UserInlineQuery`.
- **Delivery mode** — `getUpdates` (via `Source` or HTTP), `setWebhook` (the
  hub POSTs updates with `X-Telegram-Bot-Api-Secret-Token`), or
  `hub.SetHandler` for direct in-process delivery.

Tokens must have the Telegram shape `<digits>:<secret>`.

## Telegram (`pkg/telegram`)

`telegram.API` is a stdlib HTTP client for the Bot API: JSON or multipart
requests, retries on `429` (`retry_after`) and network errors, token redaction.
`telegram.Client` binds it to an engine with the shared runtime and
reliability pipeline.

```go
client, err := telegram.NewClient(token, nil, bot, telegram.Options{
	WebhookSecretToken: os.Getenv("TELEGRAM_WEBHOOK_SECRET"),
	AsyncWebhook:       true,
})
if err != nil {
	log.Fatal(err)
}
defer client.Shutdown(context.Background())
```

**Long polling:** `client.Poll(ctx)` blocks until `ctx` is done (returns
`nil`) or a fatal error occurs (wrong token, webhook still set), retrying
transient failures with exponential backoff (see
[reliability](reliability.md#update-polling)); then it drains the send queue
(`Options.ShutdownTimeout`, default 30s). `client.StartPolling(ctx)` does the
same and logs a fatal error instead of returning it.

**Webhook:** mount `client.HTTPHandler()` and register it:

```go
http.Handle("/telegram", client.HTTPHandler())
_ = client.SetWebhook(ctx, botapi.WebhookConfig{
	URL:         "https://example.com/telegram",
	SecretToken: os.Getenv("TELEGRAM_WEBHOOK_SECRET"),
})
go client.WatchWebhook(ctx, time.Minute) // events on last_error_message / backlog growth
```

With `AsyncWebhook` the handler answers `200` immediately and processes the
update in a bounded worker pool (`Workers`, `WebhookQueueSize`).

`Options.AllowedUpdates` defaults to `telegram.DefaultAllowedUpdates()` (the
update types this module maps). `Options.ServerURL` points the client at
another Bot API server, including a `pkg/local` hub.

## Migration path: local → Telegram

1. Build and test the bot on `pkg/local` (`examples/pwa` pattern).
2. Keep bot logic in `engine.Router` handlers that use only `engine.Context`
   and `botapi` types.
3. Persist users by internal id (`identity.UserID`) plus provider bindings
   (`link.Store`), never by local chat id.
4. Create the Telegram bot with @BotFather and swap the transport:
   `telegram.NewClient(token, gate, bot, opts)`.
5. Let existing users link accounts: issue a one-time token, send them
   `telegram.DeepLink("my_bot", token)`, and add
   `telegram.OnStartLink(tokens, events)` middleware. See
   [identity.md](identity.md).

Both transports can run side by side for the same bot during a transition.
