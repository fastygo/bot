# ADR 001 — Sync before session

## Status

Accepted

## Context

Ciphertext in Git cannot be merged automatically. Two adapters (PWA / Telegram / BuildY)
must not invent conflict UX for end users.

## Decision

Do not start a bot session (and do not handle live updates) until `syncgate`
reports the local tip equals the verified remote tip.

## Consequences

- Simple pull/apply before start.
- Optional dirty flag after admin publish of logic.
- No merge UI for grandmother-grade PWA users.
