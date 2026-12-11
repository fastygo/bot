// Package webui embeds the built Svelte messenger client (web/ → npm run build → internal/webui/app).
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:app
var files embed.FS

// FS is the built client: index.html and assets/.
func FS() fs.FS {
	sub, _ := fs.Sub(files, "app")
	return sub
}

// Index returns index.html.
func Index() []byte {
	b, err := fs.ReadFile(FS(), "index.html")
	if err != nil {
		return []byte("<!doctype html><title>fastygo bot</title><p>The web client is not built: run <code>make web</code>.</p>")
	}
	return b
}
