# Progress

## Foundation

- [x] Core uses Telegram-shaped, transport-independent contracts.
- [x] Sync gate blocks live handling until a verified tip is observed.
- [x] Telegram long polling reaches the same engine through the gate.
- [x] Telegram webhook handler is available for integration.

## Runtime parity

- [x] PWA adapter exists.
- [x] Telegram adapter exists.
- [x] BuildY adapter boundary exists.
- [ ] BuildY executable session integration exists.

## Coverage

- [x] Text messages, callback queries, and keyboards.
- [x] Portable command catalog and registry.
- [x] Incoming media contract stubs.
- [ ] Telegram media mapping and outgoing media actions.
- [ ] Web App verification and Mini Apps parity.
- [ ] Payments and extended Bot API methods.

## Log

- 2026-08-03: Added the go-telegram/bot transport boundary, portable outgoing
  actions, update mapping tests, and polling/webhook entry points.
- 2026-08-03: Added the transport-neutral `/start` and `/help` command catalog,
  registry tests, and incoming media contract stubs.
