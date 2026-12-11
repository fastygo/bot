# Reliability

`reliability.Pipeline` is shared by every transport:

| Part | Type | Default |
| --- | --- | --- |
| Dedup | `*Deduper` | last 4096 `update_id`s; repeats are dropped |
| Inactive recipients | `*InactiveStore` | in memory; sends to inactive chats return `ErrRecipientInactive` without a network call |
| Rate limiting | `*Limiter` with a `Policy` | none for `NewPipeline(nil)`; Telegram policy in `pkg/telegram` |
| Send queue | `*SendQueue` | priority FIFO, used with `AsyncQueue` |

```go
pipe := reliability.NewPipeline(telegram.NewPolicy())
rt := runtime.New(runtime.Config{Bot: bot, Source: src, Sender: sender, Pipeline: pipe})
```

`telegram.Client` builds `reliability.NewPipeline(telegram.NewPolicy())`
unless `Options.Pipeline` is set.

## Rate limits

`telegram.NewPolicy()` follows the
[Bot FAQ](https://core.telegram.org/bots/faq#my-bot-is-hitting-limits-how-do-i-avoid-this):
about 30 messages/s overall, 1 message/s per chat, and 20 messages/min per
group or supergroup (negative chat ids). Build other policies from
`reliability.NewTokenBucket`, `reliability.NewSlidingWindow`,
`reliability.MultiPolicy` and `reliability.GlobalThenKey`.

## Retries

`telegram.API.Do` retries `429 Too Many Requests` after `retry_after` and
transient network errors; `400`-class errors are returned at once. Uploads
from an `io.Reader` are buffered first, so a retry resends the full body.

## Queue and priorities

With `Options.AsyncQueue` (or `runtime.Config.AsyncQueue` plus
`Pipeline.RunQueue`), replies are queued instead of sent inline.
`reliability.PriorityOf` puts callback answers, inline answers, edits and chat
actions first, regular sends next, and admin calls last;
`telegram.Client.EnqueueBroadcast` submits at low priority so interactive
replies are not stuck behind a mailing. `Client.Shutdown` drains the queue.

## Blocked users

`telegram.MapAPIError` marks a chat inactive on `403 Forbidden`;
`telegram.MapMyChatMember` marks it inactive when the bot is kicked or blocked
and active again when re-added. `telegram.Client` does both automatically, and
`DefaultAllowedUpdates` include `my_chat_member` and `chat_member`. Check
`client.Pipeline().Inactive.IsInactive(chatID)` before campaigns.

## Webhooks

- `AsyncWebhook` acknowledges with `200` first, then processes in a worker
  pool, so Telegram does not retry slow handlers.
- Duplicated deliveries are dropped by `update_id`.
- `Client.WatchWebhook` polls `getWebhookInfo` and emits
  `telegram.webhook_error` / `telegram.pending_updates` events.

## Production notes

The in-memory dedup and inactive stores reset on restart and are per process.
For several replicas, keep one poller (or one webhook target) per bot, or back
the stores with shared storage.
