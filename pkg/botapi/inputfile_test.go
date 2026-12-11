package botapi

import (
	"bytes"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"strings"
	"testing"
)

func TestInputFileJSONFileIDAndURL(t *testing.T) {
	raw, err := json.Marshal(FileID("AgAC-photo"))
	if err != nil || string(raw) != `"AgAC-photo"` {
		t.Fatalf("file_id: %s %v", raw, err)
	}
	raw, err = json.Marshal(FileURL("https://example/a.png"))
	if err != nil || string(raw) != `"https://example/a.png"` {
		t.Fatalf("url: %s %v", raw, err)
	}
	var f InputFile
	if err := json.Unmarshal([]byte(`"AgAC-1"`), &f); err != nil || f.Ref != "AgAC-1" {
		t.Fatalf("unmarshal: %+v %v", f, err)
	}
}

func TestInputFileMarshalAttach(t *testing.T) {
	raw, err := json.Marshal(FileBytes("clip.png", []byte("PNG")))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `"attach://clip.png"` {
		t.Fatalf("attach: %s", raw)
	}
}

func TestEncodeMethodJSONWhenNoUpload(t *testing.T) {
	ct, body, err := EncodeMethod(&SendPhoto{ChatID: NewChatID(1), Photo: FileID("AgAC")})
	if err != nil {
		t.Fatal(err)
	}
	if ct != "application/json" {
		t.Fatalf("ct %q", ct)
	}
	if !strings.Contains(string(body), `"photo":"AgAC"`) {
		t.Fatalf("body %s", body)
	}
}

func TestEncodeMethodMultipartUpload(t *testing.T) {
	m := &SendDocument{
		ChatID:   NewChatID(9),
		Document: FileBytes("note.txt", []byte("hello")),
		Caption:  "cap",
	}
	ct, body, err := EncodeMethod(m)
	if err != nil {
		t.Fatal(err)
	}
	mediatype, params, err := mime.ParseMediaType(ct)
	if err != nil || mediatype != "multipart/form-data" || params["boundary"] == "" {
		t.Fatalf("ct %q %v", ct, err)
	}
	r := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	got := map[string]string{}
	var file bytes.Buffer
	var filename string
	for {
		part, err := r.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(part)
		if part.FileName() != "" {
			filename = part.FileName()
			file.Write(b)
			got[part.FormName()] = "FILE"
			continue
		}
		got[part.FormName()] = string(b)
	}
	if got["chat_id"] != "9" || got["caption"] != "cap" {
		t.Fatalf("fields %+v", got)
	}
	if got["document"] != "FILE" || filename != "note.txt" || file.String() != "hello" {
		t.Fatalf("file %+v name=%q body=%q", got, filename, file.String())
	}
}

func TestBufferFilesMakesReaderRetrySafe(t *testing.T) {
	m := &SendPhoto{ChatID: NewChatID(1), Photo: FileReader("a.bin", bytes.NewReader([]byte("abc")))}
	if err := BufferFiles(m); err != nil {
		t.Fatal(err)
	}
	if string(m.Photo.Data) != "abc" || m.Photo.Reader != nil {
		t.Fatalf("%+v", m.Photo)
	}
	ct1, body1, err := EncodeMethod(m)
	if err != nil {
		t.Fatal(err)
	}
	ct2, body2, err := EncodeMethod(m)
	if err != nil {
		t.Fatal(err)
	}
	if filePartBytes(t, ct1, body1, "photo") != "abc" || filePartBytes(t, ct2, body2, "photo") != "abc" {
		t.Fatal("retry did not resend upload bytes")
	}
}

func filePartBytes(t *testing.T, ct string, body []byte, field string) string {
	t.Helper()
	_, params, err := mime.ParseMediaType(ct)
	if err != nil {
		t.Fatal(err)
	}
	r := multipart.NewReader(bytes.NewReader(body), params["boundary"])
	for {
		part, err := r.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(part)
		if part.FormName() == field {
			return string(b)
		}
	}
	t.Fatalf("missing part %s", field)
	return ""
}

func TestApplyUploadsFieldAndAttach(t *testing.T) {
	files := map[string]InputFile{
		"photo": FileBytes("a.png", []byte("P")),
		"clip":  FileBytes("clip.mp4", []byte("V")),
	}
	photo := &SendPhoto{Photo: FileID("ignored-if-field-upload")}
	ApplyUploads(photo, files)
	if !photo.Photo.IsUpload() || string(photo.Photo.Data) != "P" {
		t.Fatalf("field merge %+v", photo.Photo)
	}
	video := &SendVideo{Video: InputFile{Ref: "attach://clip"}}
	ApplyUploads(video, files)
	if string(video.Video.Data) != "V" {
		t.Fatalf("attach merge %+v", video.Video)
	}
}

func TestDecodeMethodSendPhotoString(t *testing.T) {
	m, err := DecodeMethod("sendPhoto", []byte(`{"chat_id":1,"photo":"AgAC-x","caption":"c"}`))
	if err != nil {
		t.Fatal(err)
	}
	sp := m.(*SendPhoto)
	if sp.Photo.Ref != "AgAC-x" || sp.Caption != "c" || sp.ChatID.Int64() != 1 {
		t.Fatalf("%+v", sp)
	}
}
