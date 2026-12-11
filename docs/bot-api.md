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
`editMessageText` by `inline_message_id`, file uploads, `getChat` / chat
administration methods beyond membership through the client API, Bot API method
aliases not listed above. Unknown methods return `404`.
