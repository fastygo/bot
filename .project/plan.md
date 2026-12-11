# Near-term plan

## Phase 1 — Message, callback, and keyboard

- [x] Map Telegram message and callback updates to `botapi`.
- [x] Send messages and answer callback queries through the transport.
- [x] Map inline and reply keyboards, including `web_app` button metadata.
- [x] Add handler helpers for callback acknowledgement and message editing.

## Phase 2 — Media

- [x] Add portable media input contracts.
- [~] Add portable outgoing photo contract; defer transport mapping.
- [x] Map essential Telegram media updates and send methods (`sendPhoto` / `sendDocument` / `sendVideo`).

## Phase 3 — Webhooks

- [x] Provide a webhook handler constructor.
- [x] Add webhook secret-token configuration and deployment examples.

## Phase 4 — Web Apps

- [x] Verify Telegram Web App data (`pkg/webapp`).
- [x] `web_app` keyboard helpers and `setChatMenuButton`.
- [x] Account linking via `t.me/<bot>?start=` tokens (`pkg/link`).
- [x] Define equivalent PWA local-auth contracts (HMAC session); BuildY Mini App still embedder-owned.

## Phase 6 — Data ports (stability first)

See [adr/002-data-ports-recordstore-first.md](adr/002-data-ports-recordstore-first.md).

- [x] Define `RecordStore` + `Record` / small `Query` + `memory` driver.
- [x] Add `sqlite` as default durable driver for BotApp.
- [x] Optional `postgres` driver when sharing an existing control-plane DB.
- [x] Wire one collection end-to-end (`notes` via `/note` `/notes`) via ports.
- [x] Keep blind Git / `envelope` opt-in experimental (no block on Records).
- [ ] Defer Airtable / Sheets / other SaaS until Record base is boring.
