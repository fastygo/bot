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
- [ ] Media.
- [ ] Web App verification and Mini Apps parity.
- [ ] Payments and extended Bot API methods.

## Log

- 2026-08-03: Added the go-telegram/bot transport boundary, portable outgoing
  actions, update mapping tests, and polling/webhook entry points.
