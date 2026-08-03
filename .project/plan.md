# Near-term plan

## Phase 1 — Message, callback, and keyboard

- [x] Map Telegram message and callback updates to `botapi`.
- [x] Send messages and answer callback queries through the transport.
- [x] Map inline and reply keyboards, including `web_app` button metadata.
- [ ] Add handler helpers for callback acknowledgement and message editing.

## Phase 2 — Media

- [x] Add portable media input contracts.
- [~] Add portable outgoing photo contract; defer transport mapping.
- [ ] Map essential Telegram media updates and send methods.

## Phase 3 — Webhooks

- [x] Provide a webhook handler constructor.
- [ ] Add webhook secret-token configuration and deployment examples.

## Phase 4 — Web Apps

- [ ] Verify Telegram Web App data.
- [ ] Define equivalent PWA and BuildY Mini App contracts.

## Phase 5 — Extended Bot API

- [x] Add a portable command catalog and registry.
- [ ] Add payments, polls, moderation, and business methods by need.
