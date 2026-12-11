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

func TestOutgoingHelpers(t *testing.T) {
	photo := OutgoingSendPhoto(1, OutgoingPhoto{FileID: "file", Caption: "cap"}, nil)
	if photo.Kind != OutgoingPhotoKind || photo.Photo == nil || photo.Photo.FileID != "file" {
		t.Fatalf("SendPhoto: %+v", photo)
	}
	doc := OutgoingSendDocument(1, OutgoingDocument{URL: "https://example/file.pdf"}, nil)
	if doc.Kind != OutgoingDocumentKind || doc.Document.URL == "" {
		t.Fatalf("SendDocument: %+v", doc)
	}
	video := OutgoingSendVideo(1, OutgoingVideo{Data: []byte("vid"), Filename: "a.mp4"}, nil)
	if video.Kind != OutgoingVideoKind || len(video.Video.Data) == 0 {
		t.Fatalf("SendVideo: %+v", video)
	}
	inline := OutgoingInline("q", []InlineResult{InlineArticle("1", "T", "body")})
	if inline.Kind != OutgoingAnswerInlineKind || inline.InlineResults[0].Type != "article" {
		t.Fatalf("AnswerInlineQuery: %+v", inline)
	}
	edit := OutgoingEditInline("im-1", "edited", nil)
	if edit.Kind != OutgoingEditMessageKind || edit.InlineMessageID != "im-1" {
		t.Fatalf("EditInlineMessageText: %+v", edit)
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
