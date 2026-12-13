# Telegram-compatible Bot API (implemented subset)

The messenger serves `/bot{token}/{method}` with the Telegram Bot API envelope
(`{ok, result}` / `{ok:false, error_code, description}`). Method names and
parameter shapes match [core.telegram.org/bots/api](https://core.telegram.org/bots/api)
for the methods below. The Bot API is reached through the fallback route (ServeMux
cannot match a path that starts with `/bot{token}`).

## Auth

- Token form: `<id>:<secret>` (same as Telegram). Only a SHA-256 hash of the
  token is stored; regenerating issues a new secret and the old one stops.
- Wrong or unknown tokens return HTTP 401 with `error_code: 401`.

## Methods

| Method | Notes |
| --- | --- |
| `getMe` | The bot's User. |
| `sendMessage` | Text only (`parse_mode` ignored). Supports `reply_parameters`, `reply_markup` (InlineKeyboardMarkup, ReplyKeyboardMarkup, ReplyKeyboardRemove; ForceReply is accepted and ignored). A private chat's `chat_id` for the bot is the person's user id. A bot cannot start a private conversation (`403` until the person writes first). |
| `editMessageText` | Own messages (or messages posted via the bot). Omitting `reply_markup` removes the inline keyboard. |
| `editMessageReplyMarkup` | Own messages. |
| `deleteMessage` | Own messages. |
| `answerCallbackQuery` | Completes a waiting `PressButton` (client API) or a BotFather button. |
| `answerInlineQuery` | Completes a waiting inline query. Only `InlineQueryResultArticle` with `InputTextMessageContent`. |
| `sendChatAction` | `typing` (others accepted). Publishes a `chat_action` SSE event. |
| `setMyCommands` / `getMyCommands` | Default scope only. |
| `getUpdates` | Long polling (`timeout` ≤ 50). Offset acknowledges; `allowed_updates` filters. `409` while a webhook is set. |
| `setWebhook` / `deleteWebhook` / `getWebhookInfo` | HTTPS anywhere, or HTTP only to loopback (`127.0.0.1` / `localhost` / `::1`). Header `X-Telegram-Bot-Api-Secret-Token` when `secret_token` is set. |
| `deleteMyCommands` | Default scope only. |
| `getChat` / `getChatMember` / `getChatMemberCount` | Chats the bot is in (a private chat's id is the person's id). Messenger only. |
| `leaveChat` | Groups. Messenger only. |
| `close` / `logOut` | Accepted, no effect. Messenger only. |

## Update types delivered

`message`, `edited_message`, `callback_query`, `inline_query`, `my_chat_member`.

## Entities

`bot_command` (including `/cmd@bot`), `mention`, `url` — offsets and lengths are
UTF-16 code units.

## Group privacy mode

In groups a bot sees: commands (to it or without a target), mentions of its
username, replies to its messages, and member service messages. Bots never see
other bots' messages.

## Not implemented (deliberately)

Media, stickers, polls, games, payments, forums, business, `parse_mode` /
HTML/Markdown, `InlineKeyboardButton.web_app` / `login_url` / `callback_game`,
`editMessageText` by `inline_message_id` (`400`), file uploads, chat
administration methods beyond membership through the client API. Unknown methods
return `404`. Method names are case-insensitive, as in Telegram.


## Parity with Telegram and go-telegram/bot

[`contracts/botapi.yaml`](../contracts/botapi.yaml) is the machine-readable form of
this page: every method with the servers that serve it (`messenger`, `local`),
each parameter as `honoured`, `ignored` or `rejected`, the update types, the
error codes, and the deliberate differences between the
[`pkg/botapi`](../pkg/botapi) types and `github.com/go-telegram/bot/models`.
`tests/parity` enforces it:

- **Interop**: the real `github.com/go-telegram/bot` client runs one shared,
  table-driven suite against both servers, `pkg/local` and the messenger's HTTP
  handler. A new transport plugs in by implementing `parity.Peer`.
- **Types**: field by field, `pkg/botapi` against `go-telegram/bot/models`. A
  renamed or missing field, a JSON tag or a JSON-kind mismatch fails, and so does
  a new upstream field until it is added or listed under `types` with a reason.
- **Contract sync**: the YAML against the messenger's router, `pkg/local`'s
  dispatch, the parameters go-telegram/bot sends, and the tables on this page.
- **Client**: `pkg/telegram` sends the same parameters and parses the same
  responses, updates, webhooks and errors as go-telegram/bot (httptest fixtures in
  `tests/parity/testdata`, no network, no real token).
  Two differences are by design: `pkg/telegram` retries `429` (after
  `retry_after`) and `5xx` where go-telegram/bot returns `TooManyRequestsError`,
  and its webhook handler answers `401` to a wrong secret token where
  go-telegram/bot answers `200`; neither delivers that update.

Run `make parity` (it is part of `go test ./...` and CI). When
`go-telegram/bot` is upgraded, the suite fails until the new upstream fields and
parameters are reviewed in `contracts/botapi.yaml` (and `upstream:` is bumped).

### Switching a bot between the messenger, pkg/local and Telegram

Use only the methods on both servers (`on: [messenger, local]`); then only the
server URL and the token change:

```go
// go-telegram/bot
b, _ := bot.New(token, bot.WithServerURL(serverURL))
// pkg/telegram
api, _ := telegram.NewAPI(token, telegram.WithServerURL(serverURL))
```

| Target | Server URL | Token |
| --- | --- | --- |
| Telegram | `https://api.telegram.org` (the default) | from @BotFather in Telegram |
| Messenger (bots.app) | the messenger's base URL, e.g. `https://bots.app.buildy.tw` | from BotFather in the messenger |
| pkg/local | where `Hub.BotAPI()` is mounted | the `BotInfo.Token` given to the hub |

Chat ids differ per server: keep them per target, never hard-code them.

