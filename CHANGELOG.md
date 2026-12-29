# Changelog

## 0.1.0 — messenger server

- Grok bot: `/page <description>` drafts a page-contract v2 page with Grok, validates it and saves it to
  smartycab (`POST /api/v1/pages`); `/pages` lists recent pages.

- Messenger: users, private chats, groups, messages, SSE, host-token auth.
- Telegram-compatible Bot API (see docs/bot-api.md) and BotFather system bot.
- `bot run` / `bot runner` for one bot server per port; Grok (grok-4.7) + smartycab cabinet.
- Svelte 5 + UI8Kit web client embedded in the binary.
- Contract tests (keyboards, callbacks, getUpdates, tokens) and OpenAPI fixtures.


All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/); the module has no
tagged releases yet, so everything below is unreleased (0.x). Breaking changes
are listed with upgrade steps in [MIGRATION.md](MIGRATION.md).

## [Unreleased]

### Added

- Bot API 10.5 wire format in `pkg/botapi`: Unix `date`, separate reply
  markup types, `botapi.Method` for every outgoing call, `InputFile`
  (file_id, URL, bytes, reader) with multipart encoding, Bot API response
  envelope and `APIError` (`retry_after`, `migrate_to_chat_id`).
- `pkg/core` transport interfaces (`UpdateSource`, `Sender`) and
  `pkg/runtime` to wire a bot to any transport.
- `pkg/local`: in-process Bot API hub (`/bot<token>/<method>`,
  `getUpdates`, webhooks, uploads, `getFile`, file download) and an
  authenticated web chat with SSE; works with `github.com/go-telegram/bot`.
- `engine.Router`: commands, callback prefixes, text, regex, inline queries,
  middleware and fallback.
- `pkg/reliability`: `update_id` dedup, priority send queue, inactive
  recipients, token-bucket and sliding-window rate policies.
- Telegram transport on stdlib HTTP (`telegram.API`, `telegram.Client`):
  polling and webhooks with secret token, async webhook workers, retries on
  429 and network errors, Telegram rate policy (30/s, 1/s per chat, 20/min per
  group), 403 / `my_chat_member` tracking, token redaction, webhook monitor.
- Identity: internal user ids, provider bindings in `link.Store`, local chat
  ids in `[2^52, 2^53)`, HMAC sessions, signed one-time `/start` link tokens,
  `telegram.DeepLink` and `telegram.OnStartLink`.
- `pkg/webapp`: Mini App `initData` (HMAC and Ed25519) and Login Widget
  validation, HTTP middleware, `web_app` buttons and menu button.
- `pkg/delivery`: one message to SSE or Telegram with fallback and
  degradation. Web Push (VAPID, RFC 8291) is included but frozen.
- Integrations: signed outbound events (`pkg/events`), inbound
  `POST /v1/send` with idempotency (`pkg/sendapi`), Prometheus metrics,
  `/healthz` and `/readyz` (`pkg/metrics`, `pkg/httpsvc`).
- Update polling retries transient failures with exponential backoff and
  jitter (`core.PumpWithOptions`, `core.PumpOptions`, `core.Permanent`,
  `core.IsFatal`), configurable through `telegram.Options.Poll` and
  `runtime.Config.Poll`; `telegram.Client.Poll` returns fatal errors;
  retries are logged and counted in `bot_poll_retries_total`.
- Media in the Telegram wrapper: photo, document, video, audio, voice,
  animation; HTML and MarkdownV2 helpers; inline mode.
- `examples/pwa` (same bot on the local hub or Telegram) and
  `examples/minimal`.
- Product documentation in `docs/`, `CONTRIBUTING.md`, Makefile and GitHub
  Actions CI.

### Changed

- `github.com/go-telegram/bot` upgraded from v1.31.1 to v1.33.0; `contracts/botapi.yaml`
  reviewed against it: no parameter of a contract method and no compared model changed.

- `github.com/go-telegram/bot` upgraded to v1.31.1 and now used only by
  `telegram.NewGoTelegramBot` and an interop test.
- `engine.Bot.Handle` returns `[]botapi.Method`.
- `link.Store.Link(internal, provider, externalID)`; `DeepLink` moved to
  `pkg/telegram`.
- Account linking has one flow, `link.Tokens`: `Redeem` binds any provider,
  `telegram.OnStartLink(tokens, emitter)` handles `/start <token>`, tokens
  fit 32-character hex user ids, and `Consume` requires a store
  (`ErrNoStore`) so single use is always enforced.
- `core.Pump` no longer returns on the first `Updates` error: transient
  errors are retried, fatal ones (401/404/webhook 409) are returned.
  `telegram.RunPolling` now returns that fatal error.
- `github.com/fastygo/panel` is pinned to v0.2.0; the local
  `replace => ../@Panel` is gone, so a fresh clone builds on its own.
- `syncgate` is optional (a nil gate allows sessions) and mutex-protected.
- Long polling requests `my_chat_member` and `chat_member` by default.
- Web Push uses `crypto/ecdh` instead of deprecated `crypto/elliptic` APIs.
- Web Push is frozen: built only with `-tags webpush`, not wired into the
  examples, docs marked experimental.
- Internal planning notes replaced by `docs/`; ADRs moved to `docs/adr`.

### Removed

- Second account-linking flow (`MemoryStore.IssueStartToken`,
  `ConsumeStartToken`, `MigrateTelegram`) and the duplicate `/start` parsers
  `link.StartPayload` / `telegram.OnStart`; use `link.Tokens` and
  `engine.StartPayload`.
- `botapi.OutgoingMessage` and its helpers, `adapter.TelegramAdapter`,
  `adapter.PWAAdapter`, Telegram-only dedup/queue/recipient types.
- Compatibility aliases `engine.Context.Replies`, `commands.DefaultRegistry`,
  `Registry.Lookup`, `Registry.Commands`, `link.NewStore`, and the
  `telegram.Channel` wrapper.

### Fixed

- Callback queries from inline messages (no `message`) are handled.
- Webhook requests with a wrong secret get `401`.
- Nil payloads no longer panic; bot tokens are redacted from logs.
- SSE streams require authentication; `?user=` is ignored.
- `panel` builds: its `codex` and `formset` dependencies are in `go.mod`.
