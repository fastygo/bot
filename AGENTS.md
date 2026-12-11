# Agents

Push only to `main` after verify is green; no force-push, no PRs. Secrets never
in responses, logs or CLI JSON. Loopback by default.

The Laravel Go app (`bootstrap/`, `cmd/bot`, `internal/`) is the messenger:
contract-first OpenAPI in `contracts/`, plain-Go core in `internal/messenger`
(+ botfather, grokbot, xai, cabinet, botclient, supervisor), thin adapters in
`internal/adapters/{httpapi,cli,mcp}`. The web client is `web/` (Svelte 5 +
UI8Kit), built into `internal/webui/app`.

Do not edit smartycab from this repo except the optional `SMARTYCAB_BOTS_URL`
nav link, after `git pull --rebase`, when asked.
