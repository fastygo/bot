package botapi

import "testing"

func TestOutgoingHelpers(t *testing.T) {
	photo := SendPhoto(1, OutgoingPhoto{FileID: "p", Caption: "c"}, nil)
	if photo.Kind != OutgoingPhotoKind || photo.Photo == nil || photo.Photo.FileID != "p" {
		t.Fatalf("%#v", photo)
	}
	doc := SendDocument(2, OutgoingDocument{URL: "https://ex"}, nil)
	if doc.Kind != OutgoingDocumentKind || doc.Document == nil {
		t.Fatalf("%#v", doc)
	}
	vid := SendVideo(3, OutgoingVideo{FileID: "v"}, nil)
	if vid.Kind != OutgoingVideoKind || vid.Video == nil {
		t.Fatalf("%#v", vid)
	}
	edit := EditInlineMessageText("inline", "text", nil)
	if edit.Kind != OutgoingEditMessageKind || edit.InlineMessageID != "inline" || edit.ChatID != 0 {
		t.Fatalf("%#v", edit)
	}
}
