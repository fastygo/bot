// Package contracts embeds the language-neutral contract files (openapi.yaml, botapi.yaml, fixtures/, db/) so Go
// tests and the migrations read exactly what is committed. The files are the source of truth, not this package.
package contracts

import "embed"

// Files holds openapi.yaml (the client API), botapi.yaml (the Telegram Bot API subset, checked by tests/parity),
// fixtures/*.json and the SQL migrations db/*.sql.
//
//go:embed openapi.yaml botapi.yaml fixtures/*.json db/*.sql
var Files embed.FS
