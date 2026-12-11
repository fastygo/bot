# Progress

## Foundation

- [x] Core uses Telegram-shaped, transport-independent contracts.
- [x] Sync gate blocks live handling until a verified tip is observed.
- [x] Telegram long polling reaches the same engine through the gate.
- [x] Telegram webhook handler is available for integration.

## Data ports

- [x] ADR 002: RecordStore first; blind Git experimental
      ([adr/002-data-ports-recordstore-first.md](adr/002-data-ports-recordstore-first.md)).
- [x] `RecordStore` + `memory` + `sqlite` + `postgres` (`pkg/records`).
- [x] One collection wired through the shared template (`notes` / `/note` `/notes`).
- [x] Optional `postgres` driver (`bot_records` table; DSN via env).

## Runtime parity

- [x] PWA / local hub (`pkg/local`) implements Bot API 10.5 without Telegram.
- [x] Telegram `Client` implements `core.UpdateSource` + `core.Sender`.
- [x] BuildY adapter boundary exists (transport stub).
- [x] BuildY **embed surface** for portable support bot (FAB + BotApp template
      S1–S4). See BotApp
      [plan/support-bot.md](../../@BotApp/.project/plan/support-bot.md).
- [~] Durable Records behind the same template (Phase 6).

## Coverage

- [x] Text messages, callback queries, and keyboards.
- [x] Portable command catalog and registry.
- [x] Incoming media contract stubs.
- [x] Telegram media mapping and outgoing media actions.
- [x] Web App verification and Mini Apps parity (`pkg/webapp`, `pkg/link`).
- [x] Outbound reliability: send queue, Telegram rate limits, update_id dedup,
      async webhook workers, my_chat_member / 403 inactive recipients.
- [x] Multi-channel delivery envelope (`pkg/delivery`: Telegram, Web Push, SSE).
- [x] Integration webhooks, inbound send API, metrics, health endpoints.
- [ ] Payments and extended Bot API methods.

## Log

- 2026-08-03: Added the go-telegram/bot transport boundary, portable outgoing
  actions, update mapping tests, and polling/webhook entry points.
- 2026-08-04: ADR 002 — industry `RecordStore` as durable base (`memory` /
  `sqlite` / optional `postgres`); blind Git ciphertext marked experimental,
  not the default path for CRM rows.
- 2026-08-04: Shipped `pkg/records` (memory+sqlite) and BotApp `notes`
  collection (`/note`, `/notes`) on PWA/Telegram/support engines.
- 2026-08-04: Added `postgres` RecordStore driver (`bot_records` JSONB);
  opt-in via `BOTAPP_RECORDS_DRIVER=postgres` + DSN / `DATABASE_URL`.
- 2026-12-11: Opt-in reliability (queue, rate limit, dedup, webhook workers,
  recipient status), Mini App / Login Widget validation, account linking,
  multi-channel delivery (Telegram / Web Push VAPID / SSE), signed integration
  webhooks, inbound send API, Prometheus text metrics, `/healthz` `/readyz`.
- 2026-12-11: Bot API 10.5 wire types (`Date` unix int64, Method, ReplyMarkup
  split), `pkg/local` hub + authenticated PWA SSE, `engine.Router`, identity
  + generalized link.Store, reliability pipeline, optional mutexed syncgate.
- 2026-12-11: `telegram.Client` polling/webhook/send on `botapi.Method` +
  `pkg/runtime`/`pkg/reliability`; removed OutgoingMessage shim and telegram
  Dedup/Queue/Recipient types. go-telegram/bot remains only for hub interop.
