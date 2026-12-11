# pwa

One bot, two transports. By default it runs on the in-process Bot API hub
(`pkg/local`) with a small browser chat; with `BOT_TRANSPORT=telegram` the same
bot runs on Telegram.

```bash
go run ./examples/pwa
# open http://127.0.0.1:8080, enter a name, send /start

BOT_TRANSPORT=telegram TELEGRAM_BOT_TOKEN=<token> go run ./examples/pwa
```

| Variable | Default | Meaning |
| --- | --- | --- |
| `BOT_TRANSPORT` | `local` | `local` or `telegram` |
| `BOT_TOKEN` | `100000:local-pwa-demo` | local hub token (`<digits>:<secret>`) |
| `LOCAL_ADDR` | `127.0.0.1:8080` | listen address |
| `SESSION_SECRET` | random per start | chat session HMAC key |
| `TELEGRAM_BOT_TOKEN` | — | required for `telegram` |

Endpoints in local mode:

- `/` — static chat page (`static/`).
- `/chat/session`, `/chat/messages`, `/chat/callback`, `/chat/me`,
  `/chat/stream` — authenticated chat API (`local.ChatAPI`).
- `/bot<token>/<method>` and `/file/bot<token>/<path>` — Bot API, e.g.
  `curl http://127.0.0.1:8080/bot100000:local-pwa-demo/getMe`.
