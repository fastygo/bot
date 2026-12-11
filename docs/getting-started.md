# Getting started

This guide takes you from zero to a bot that runs locally in a browser and
then on Telegram, in about five minutes. Requires Go 1.25+.

## 1. Run the example

```bash
git clone https://github.com/fastygo/bot && cd bot
go run ./examples/pwa
```

Open <http://127.0.0.1:8080>, enter a name and send `/start`, `/help`, any
text, or tap **Ping**. No Telegram account or token is involved: the bot talks
to `pkg/local`, an in-process server that implements the Bot API.

The same server answers real Bot API calls:

```bash
curl -s http://127.0.0.1:8080/bot100000:local-pwa-demo/getMe
```

## 2. Write a bot

Bot logic is a handler (or a router of handlers). Handlers queue
`botapi.Method` values; the transport sends them.

```go
r := engine.NewRouter(commands.DefaultCatalog())
r.Command("start", func(_ context.Context, c *engine.Context) error {
	c.Reply("Welcome!", &botapi.InlineKeyboardMarkup{
		InlineKeyboard: [][]botapi.InlineKeyboardButton{{{Text: "Ping", CallbackData: "ping"}}},
	})
	return nil
})
r.Callback("ping", func(_ context.Context, c *engine.Context) error {
	c.AnswerCallback("pong", false)
	return nil
})
r.Text(func(_ context.Context, c *engine.Context) error {
	c.Reply("Echo: "+c.Text, nil)
	return nil
})
bot := r.Bot()
```

Useful `engine.Context` helpers: `Reply`, `ReplyHTML`, `ReplyMarkdownV2`,
`SendPhoto`, `EditMessage`, `AnswerCallback`, `AnswerInline`,
`SendChatAction`, and `Do(m)` for any other `botapi.Method`.
`examples/minimal` shows the engine with no transport at all.

## 3. Run it locally

```go
hub := local.NewHub(local.WithBot(local.BotInfo{Token: "100000:local-secret"}))
src, sender := hub.Transport("100000:local-secret")
rt := runtime.New(runtime.Config{Bot: bot, Source: src, Sender: sender})
go rt.Run(ctx)

http.Handle("/", hub.BotAPI()) // optional: expose /bot<token>/<method>
```

To give browsers a chat UI, mount `&local.ChatAPI{Hub: hub, Token: token}` at
`/chat/` and configure an authenticator with
`local.WithAuthenticator(identity.NewAuthenticator(secret, ttl))`. See
`examples/pwa` for the complete wiring and [transports.md](transports.md) for
the chat API.

## 4. Move it to Telegram

```go
client, err := telegram.NewClient(token, nil, bot, telegram.Options{})
if err != nil {
	log.Fatal(err)
}
client.StartPolling(ctx) // or http.Handle("/tg", client.HTTPHandler()) for webhooks
```

Nothing in `bot` changes. Users who started in the PWA keep their identity by
linking their Telegram account: see [identity.md](identity.md).

## Next steps

- [Transports](transports.md) — local hub, Telegram polling and webhooks.
- [Reliability](reliability.md) — queue, rate limits, dedup, blocked users.
- [Integrations](integrations.md) — delivery, send API, events, metrics.
- [Security](security.md) — secrets and authentication checklist.
