# Roadmap

## Phase 1 — Portable interaction foundation

Define Telegram-shaped updates, messages, callbacks, keyboards, and portable
outgoing actions. Keep `github.com/go-telegram/bot` strictly at the Telegram
transport boundary.

## Phase 2 — Three runtime parity

Run one template through Telegram polling/webhooks, the PWA, and BuildY. Every
runtime must preserve the sync-before-session invariant.

Product-facing interactive shells (for example YSelf admin chat) may use a
separate UI stack such as Svelte ui8kit while still speaking `botapi` through an
adapter. Visual chrome is never part of this core module.

## Phase 3 — Media and update coverage

The portable command catalog and incoming media contracts are available. Add
outgoing media contracts, Telegram media mapping, inline queries, message edits,
reactions, and the corresponding Telegram Bot API adapter calls.

## Phase 4 — Web Apps and Mini Apps

Support `web_app` buttons, verified Telegram Web App data, and equivalent PWA
and BuildY surfaces without embedding Telegram business logic in the core.

`pkg/webapp` validates Mini App `initData` (HMAC-SHA256 / third-party Ed25519)
and the Login Widget hash. `pkg/link` issues one-time start-param tokens.

## Phase 5 — Commerce and advanced Bot API

Add payments, shipping, polls, business messages, moderation, and remaining
Bot API methods through explicit outgoing contracts.

## Security and privacy

Privacy mode remains a template or tenant policy: `admin_open`, `admin_blind`,
or `admin_grant`. Sync happens before any session handles an update. The Runner
stays blind: it must not decrypt or log plaintext. Cursor SDK use belongs to
the device-side BotApp bridge path, never to this core or the Runner.
