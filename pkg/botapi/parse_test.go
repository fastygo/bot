package botapi

import "testing"

func TestEscapeHTML(t *testing.T) {
	got := EscapeHTML(`5 < 7 & "ok"`)
	want := `5 &lt; 7 &amp; "ok"`
	if got != want {
		t.Fatalf("EscapeHTML() = %q, want %q", got, want)
	}
}

func TestEscapeMarkdownV2(t *testing.T) {
	got := EscapeMarkdownV2(`Hello_world (v1.0)`)
	want := `Hello\_world \(v1\.0\)`
	if got != want {
		t.Fatalf("EscapeMarkdownV2() = %q, want %q", got, want)
	}
	if EscapeMarkdownV2(`a\b`) != `a\\b` {
		t.Fatalf("EscapeMarkdownV2 did not escape backslash: %q", EscapeMarkdownV2(`a\b`))
	}
}

func TestMediaFileRefAndWebAppHelpers(t *testing.T) {
	photo := OutgoingPhoto{FileID: "file", Caption: "cap"}
	if photo.FileRef() != "file" {
		t.Fatalf("photo ref %q", photo.FileRef())
	}
	doc := OutgoingDocument{URL: "https://example/file.pdf"}
	if doc.FileRef() != "https://example/file.pdf" {
		t.Fatalf("doc ref %q", doc.FileRef())
	}
	video := OutgoingVideo{Data: []byte("vid"), Filename: "a.mp4"}
	if video.FileRef() != "" {
		t.Fatalf("raw bytes are not a Method file ref: %q", video.FileRef())
	}
	in := video.InputFile()
	if !in.IsUpload() || in.Name != "a.mp4" || string(in.Data) != "vid" {
		t.Fatalf("InputFile from bytes: %+v", in)
	}
	if photo.InputFile().Ref != "file" {
		t.Fatalf("photo InputFile %+v", photo.InputFile())
	}
	btn := WebAppInlineButton("Open", "https://example/app")
	if btn.WebApp == nil || btn.WebApp.URL != "https://example/app" {
		t.Fatalf("WebAppInlineButton: %+v", btn)
	}
	kb := WebAppKeyboardButton("Open", "https://example/app")
	if kb.WebApp == nil {
		t.Fatalf("WebAppKeyboardButton: %+v", kb)
	}
	menu := MenuButtonWebAppValue("App", "https://example/app")
	if menu.Type != MenuButtonWebApp || menu.WebApp.URL == "" {
		t.Fatalf("menu: %+v", menu)
	}
}
