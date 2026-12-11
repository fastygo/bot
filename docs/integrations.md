# Integrations

Everything here is opt-in and stdlib-only.

## Multi-channel delivery (`pkg/delivery`)

Build a `delivery.Message` once and let the router pick a channel:

```go
sse := delivery.NewSSEHub()
sse.Auth = auth // identity.Authenticator; SSE requires a session

router := delivery.NewRouter(
	sse,
	&telegram.DeliveryChannel{
		SendTo:   telegram.ClientSend(client),
		Identity: linkStore,
		Active:   telegram.InactiveActive(client.Pipeline().Inactive),
	},
)
router.Presence = myPresence // optional: prefer SSE when the user is online

err := router.Deliver(ctx, internalUserID, delivery.Message{Text: "Your order shipped"})
```

- Channels are tried in order; a user with a live SSE stream gets SSE first
  when `Presence` reports it.
- Content is degraded to what the channel supports (`Degrade`): media falls
  back to caption/text on text-only channels.
- `delivery.ToMethods(msg, chatID)` converts a message to Bot API methods.
- SSE supports `Last-Event-ID` resume and heartbeats.

### Web Push (frozen)

Web Push is **frozen / experimental**: it is not part of the default build,
not wired into the examples, and not tested against live FCM or Mozilla push
services. The code (`WebPushChannel`, `PushStore`, `GenerateVAPIDKeys`; RFC
8291 encryption, VAPID RFC 8292) is kept and compiled only with the
`webpush` build tag:

```sh
go build -tags webpush ./...
make test-webpush
```

With the tag, add `&delivery.WebPushChannel{Store: ..., VAPID: vapid}` to the
router and share `vapid.PublicUncompressed()` (base64url) with the browser as
`applicationServerKey`. Its API may change before it is unfrozen.

## Inbound send API (`pkg/sendapi`)

`POST /v1/send` lets other services message a user:

```json
{"user_id": "u-123", "text": "Hello", "title": "optional", "html": false}
```

Authenticate with either `Authorization: Bearer <token>` or HMAC headers:
`X-Bot-Timestamp` (Unix seconds) and `X-Bot-Signature` =
hex(HMAC-SHA256(secret, timestamp + "." + body)), within a 5-minute window.
Send `Idempotency-Key` to make retries safe. Responses: `200 {"ok":true}`,
`400`, `401`, `502` (delivery failed), `503` (no sender).

## Outbound events (`pkg/events`)

```go
emitter := events.NewDispatcher(events.WebhookConfig{
	URL:    os.Getenv("BOT_EVENT_WEBHOOK_URL"),
	Secret: []byte(os.Getenv("BOT_EVENT_WEBHOOK_SECRET")),
}, nil, metricsRegistry)
```

Events are JSON (`type`, `at`, `user_id`, `chat_id`, `update_id`, `channel`,
`error`, `payload`) signed with the same `X-Bot-Timestamp` /
`X-Bot-Signature` scheme. Types: `message.received`, `account.linked`,
`recipient.blocked`, `recipient.active`, `delivery.failed`,
`telegram.webhook_error`, `telegram.pending_updates`. Pass the emitter as
`telegram.Options.Events`. `events.LogEmitter` and `events.Multi` help in
development.

## Metrics and health (`pkg/metrics`, `pkg/httpsvc`)

```go
reg := &metrics.Registry{}
health := metrics.NewHealth()
mux := httpsvc.New(httpsvc.Options{
	Health:  health,
	Metrics: reg,
	Send:    sendapi.Config{HMACSecret: secret, Sender: sendapi.RouterSender{Router: router}, Idem: sendapi.NewMemoryIdempotency(24 * time.Hour)},
	SSE:     sse,
})
// GET /healthz, GET /readyz, GET /metrics, POST /v1/send, GET /v1/events
```

Series include `bot_sends_total`, `bot_send_latency_seconds`,
`bot_queue_depth`, `bot_dedup_hits_total`, `bot_rate_limit_waits_total`,
`bot_poll_retries_total` and
`bot_event_webhooks_total` (Prometheus text format). Pass the registry as
`telegram.Options.Metrics`.
