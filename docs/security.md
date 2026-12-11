# Security

## Secrets

- Bot tokens, webhook secret tokens, session secrets, link-token secrets,
  HMAC/bearer secrets and VAPID private keys come from your configuration and
  must never be logged or committed.
- `telegram.API` redacts the token from errors; use `telegram.Redact` for
  anything else you log.
- Use long random secrets (32+ bytes) and rotate them through configuration.

## Inbound requests

| Surface | Check |
| --- | --- |
| Telegram webhook | `Options.WebhookSecretToken` must match `X-Telegram-Bot-Api-Secret-Token`, else `401` |
| Local Bot API | the token in `/bot<token>/` must belong to a registered bot |
| Web chat and SSE | session cookie `fastygo_bot_session` or `Authorization: Bearer`; `?user=` and `X-User-ID` are ignored |
| `POST /v1/send` | bearer token or HMAC with a 5-minute replay window; `Idempotency-Key` for retries |
| Mini Apps | `webapp.ValidateInitData` with `maxAge`; never trust `initDataUnsafe` from the client |
| Blind runner | bearer token |

Constant-time comparison is used for secrets and signatures.

## Identity

- Local ids (`[2^52, 2^53)`) and Telegram ids never mix; bind both to an
  internal id through `link.Store`.
- `/start` link tokens are HMAC-signed, expire, and are single-use.

## Transport

- Serve webhooks, the web chat and the send API over HTTPS; set
  `local.ChatAPI.SecureCookie` behind TLS.
- Request bodies are size-limited on the send API and the Telegram webhook handler.

## Personal data

The in-memory stores keep messages and files only in process memory. When you
add durable stores, define retention and deletion for user data according to
the law that applies to you (for example GDPR or Russian 152-FZ).

Report vulnerabilities privately to the maintainers, not in public issues.
