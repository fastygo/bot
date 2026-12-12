# fastygo bot — messenger server

A Telegram-like messenger (private chats, groups, BotFather, bots) that runs on
your machine, with a Telegram-compatible Bot API (`/bot{token}/{method}`) and a
first bot: Grok (xAI `grok-4.7`) with the owner's smartycab cabinet.

The same module still ships the [library](#library-pkg) (`pkg/botapi`,
`pkg/local`, `pkg/engine`) for bots that talk to Telegram or to an in-process
hub. The server below is the new product surface.

[Bot API subset](docs/bot-api.md) · [OpenAPI](contracts/openapi.yaml) · [Changelog](CHANGELOG.md)

## What you get

1. **Messenger** — people, private chats, groups (members, admins), messages
   (text, reply, edit, delete), SSE live stream, host token → ticket → session
   cookie (as in smartycab).
2. **Bot API** — `getMe`, `sendMessage` (inline + reply keyboards,
   `ReplyKeyboardRemove`), `editMessageText` / `editMessageReplyMarkup`,
   `answerCallbackQuery`, `deleteMessage`, `setMyCommands` / `getMyCommands`,
   `getUpdates` long polling, `setWebhook` / `deleteWebhook` / `getWebhookInfo`,
   updates `message` / `edited_message` / `callback_query` / `inline_query` /
   `my_chat_member`. See [docs/bot-api.md](docs/bot-api.md).
3. **BotFather** (system bot id 1) — `/newbot` (username must end in `bot`),
   `/mybots` with inline management (token, edit, commands, delete),
   `/setcommands`, `/token`. Tokens are `<id>:<secret>`; only a hash is stored.
   Same use cases as CLI (`bot botfather …`) and as MCP tools (`bot mcp`).
4. **Runner** — `bot run --token --port` starts one bot server on its own
   loopback port; `bot runner start|list|stop|logs` supervises them. Tokens go
   to the child process's env, never to disk.
5. **Grok bot** — logic `grok`: private chats and groups (answers on mention or
   reply), per-chat context, `/start` `/help` `/new` `/model`, inline buttons
   (Regenerate / Shorter / Continue), reply keyboard, inline mode
   `@grokky_bot …`, streaming by `editMessageText`, daily limits. Cabinet
   (when `SMARTYCAB_URL` + `SMARTYCAB_API_TOKEN`): `/state` `/tasks` `/add`
   `/activity` `/vault`, and read-only tools for the model.
6. **Web client** — Svelte 5 + UI8Kit, embedded in the binary (chat list, chat
   view, groups, keyboards, commands menu, inline popup, SSE).

## Requirements

- Go 1.27+
- Node 22+ (only to rebuild the web client)
- Optional: `XAI_API_KEY` for Grok; `SMARTYCAB_URL` + `SMARTYCAB_API_TOKEN`
  (scopes `read,boards:write,pages:write`) for the cabinet

## Install and run

```bash
git clone https://github.com/fastygo/bot.git && cd bot
go build -o bin/bot ./cmd/bot

# data dir (SQLite + runner logs); defaults to the OS per-user data dir
export BOT_DATA_DIR=$PWD/.data

bin/bot token new                 # host token (fbh_…), shown once — acts as the owner
bin/bot serve                     # http://127.0.0.1:18140
bin/bot login-url                 # one-time link for the browser
```

Open the login-url (or paste the host token on `/`). Talk to **BotFather**:

```
/newbot
Grok Помощник
grokky_bot
```

The token appears once in the live event (and in `bot botfather newbot`). Start
the Grok bot on its own port:

```bash
export XAI_API_KEY=…              # never print or commit; env:XAI_API_KEY
export SMARTYCAB_URL=http://127.0.0.1:18130
export SMARTYCAB_API_TOKEN=sca_…  # smartycab token api new --scopes read,boards:write,pages:write

bin/bot run --logic grok --port 18141 --token '<id>:<secret>'
# or, with the messenger already serving:
bin/bot runner start --name grok --logic grok --port 18141 --token '<id>:<secret>'
```

Then open a private chat with `@grokky_bot` in the web client (or send via the
client API) and type `/start`.

### Ports

| Process | Default |
| --- | --- |
| Messenger (`bot serve`) | `127.0.0.1:18140` (`SERVER_PORT`) |
| First bot server | `18141` and up (one port per bot) |

Loopback only. Extra Host headers: `BOT_ALLOWED_HOSTS=example.local`. A TLS proxy in another container:
`BOT_TRUSTED_PROXIES=10.0.0.1` (IPs/CIDRs; `*` is ignored). Web sign-in with a password:
`printf '%s\n' "$PW" | bin/bot password set admin`.

### CLI

```text
bot token new                        # owner host token, printed once (revokes the old one)
bot login-url [--user <username>]
bot user add <username> [name] | bot user list
bot botfather newbot <name> <username>
bot botfather list | token <username> | setname|setdescription|setabout <username> <text>
bot botfather setcommands <username>   # stdin: "cmd - description" lines
bot botfather delete <username>
bot run --logic grok|echo --port 18141 [--token] [--mode webhook|poll] [--api]
bot runner start|list|stop <name>|logs <name>
bot mcp                              # stdio JSON-RPC MCP (BotFather + messenger tools)
bot health [--url]
```

### Client API (Bearer host token or session cookie)

See [contracts/openapi.yaml](contracts/openapi.yaml). Highlights:

- `POST /api/v1/chats/private` `{username}` · `POST /api/v1/chats/group`
- `POST /api/v1/chats/{id}/messages` · `…/callback` · `POST /api/v1/inline`
- `GET /api/v1/events` (SSE)
- `POST /api/v1/bots` · `…/token` · `DELETE /api/v1/bots/{username}`
- `POST /api/v1/runners` (owner) — starts `bot run` as a child

### Grok + cabinet

| Env | Purpose |
| --- | --- |
| `XAI_API_KEY` | xAI key (OpenAI-compatible `https://api.x.ai/v1`). Never logged. |
| `SMARTYCAB_URL` | Base URL of a running smartycab (`http://127.0.0.1:18130`); keep it internal (loopback or the container address). |
| `SMARTYCAB_PUBLIC_URL` | Cabinet address shown in replies (e.g. `https://cab.app.buildy.tw`); default `SMARTYCAB_URL`. |
| `SMARTYCAB_API_TOKEN` | API token with scopes `read,boards:write,pages:write` (`pages:write` for `/page`). Never logged. |

Endpoints used: `GET /api/v1/state`, `GET|POST /api/v1/cards`,
`POST /api/v1/cards/{id}/move`, `GET /api/v1/activity`, `GET /api/v1/vault`,
`GET|POST /api/v1/pages` (`/pages`, `/page`)
(status only — values are never returned by smartycab). Without the env pair
every cabinet command answers «Кабинет ещё не подключён».

The secret ref `env:XAI_API_KEY` is resolved by the runner; `vault:…` waits for
smartycab to expose secret values to scoped callers.

### Web client

Built into `internal/webui/app` (already committed). Rebuild after UI changes:

```bash
make web          # npm ci && npm run build in web/
make web-dev      # Vite on :5174, proxies to BOT_URL (default :18140)
```

UI8Kit is vendored from [buildytech/chat](https://github.com/buildytech/chat)
`registry/svelte/src` (see `web/ui8kit/NOTICE.md`). Refresh:
`web/scripts/vendor-ui8kit.sh /path/to/chat`.

### Smartycab integration

Point a cabinet nav item at the messenger with `SMARTYCAB_BOTS_URL` (e.g.
`http://127.0.0.1:18140`). The messenger does not call into smartycab's UI; the
Grok bot calls its HTTP API when configured (above). A small nav link in
smartycab itself is optional and is documented there when added.

## Develop

```bash
make build && make test && make race
make lint                 # gofmt, vet, staticcheck
go test ./tests/contract  # Bot API + openapi fixtures
```

Contract: `contracts/openapi.yaml` is the source of truth for the client API;
`tests/contract` checks every operation is served and every fixture matches the
response schema. Pure packages (`internal/messenger`, `internal/grokbot`,
`internal/botfather`, `internal/xai`, `internal/cabinet`, `pkg`) must not import
`go.laravel.com` (architecture test).

## Security

- Host token and bot tokens are shown only when issued; bot tokens are stored
  as a hash. BotFather's stored message has the token redacted; the live SSE
  event carries it once.
- Logs redact bot tokens (request paths like `/bot{token}/getMe` included).
- Secrets never appear in JSON responses (`Cache-Control: no-store` on answers
  that ever carried a token).
- Same-origin middleware on state-changing cookie routes; TrustHosts defaults
  to loopback.
- Webhooks: HTTPS, or HTTP only to loopback.

## Library (`pkg`)

`pkg/botapi` (Bot API 10.5 types), `pkg/local` (in-process hub), `pkg/engine`
(router), and the rest of the previous library surface stay in this module for
bots that talk to Telegram. See `docs/getting-started.md` and `examples/`.

## License

MIT. UI8Kit tree: Apache-2.0 (vendored; see `web/ui8kit/NOTICE.md`).

## Next (hook points)

- Pages: `/page <description>` asks Grok for a short page-contract v2 document, checks it
  (`cabinet.ValidatePageDocument`), saves it with `POST /api/v1/pages` and replies with the name, id and
  `${SMARTYCAB_URL}/constructor` (smartycab has no pages route in its UI). `/pages` lists the last 10 pages.
  Props are checked only structurally; the constructor's gates judge them per item.
- A real Telegram bot: the Grok logic only needs the Bot API, so
  `bot run --api https://api.telegram.org` is the intended path (untested).
