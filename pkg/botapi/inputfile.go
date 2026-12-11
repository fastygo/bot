package botapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"sort"
	"strconv"
	"strings"
)

const attachPrefix = "attach://"

// InputFile is a Bot API InputFile: a file_id, an HTTP URL, or raw bytes /
// an io.Reader uploaded as multipart/form-data (attach://name).
// https://core.telegram.org/bots/api#sending-files
type InputFile struct {
	Ref    string    // file_id or HTTP URL
	Name   string    // upload filename (form part)
	Data   []byte    // upload bytes (retry-safe once buffered)
	Reader io.Reader // optional; Buffer copies into Data
}

// FileID is a previously uploaded Telegram file_id.
func FileID(id string) InputFile { return InputFile{Ref: id} }

// FileURL is a publicly reachable HTTP URL for Telegram to fetch.
func FileURL(u string) InputFile { return InputFile{Ref: u} }

// FileBytes is a raw upload. name is the form filename (defaults to "file").
func FileBytes(name string, data []byte) InputFile {
	if name == "" {
		name = "file"
	}
	return InputFile{Name: name, Data: append([]byte(nil), data...)}
}

// FileReader is a raw upload from r. Call Buffer (or EncodeMethod) before a
// 429 retry; the reader is consumed once.
func FileReader(name string, r io.Reader) InputFile {
	if name == "" {
		name = "file"
	}
	return InputFile{Name: name, Reader: r}
}

// IsUpload reports whether this value must be sent as a multipart file part.
func (f InputFile) IsUpload() bool {
	return len(f.Data) > 0 || f.Reader != nil
}

// IsZero reports a missing file.
func (f InputFile) IsZero() bool {
	return f.Ref == "" && !f.IsUpload()
}

// AttachName is the multipart part name / attach:// reference.
func (f InputFile) AttachName(field string) string {
	if f.Name != "" {
		return f.Name
	}
	if field != "" {
		return field
	}
	return "file"
}

// Buffer reads Reader into Data so the body can be rebuilt on retry.
func (f *InputFile) Buffer() error {
	if f == nil {
		return nil
	}
	if len(f.Data) > 0 {
		f.Reader = nil
		return nil
	}
	if f.Reader == nil {
		return nil
	}
	b, err := io.ReadAll(f.Reader)
	if err != nil {
		return err
	}
	f.Data = b
	f.Reader = nil
	return nil
}

// MarshalJSON encodes a file_id/URL string, or attach://name for uploads.
func (f InputFile) MarshalJSON() ([]byte, error) {
	if f.IsUpload() {
		return json.Marshal(attachPrefix + f.AttachName(""))
	}
	return json.Marshal(f.Ref)
}

// UnmarshalJSON accepts a Bot API string (file_id, URL, or attach://name).
func (f *InputFile) UnmarshalJSON(data []byte) error {
	*f = InputFile{}
	if len(data) == 0 || string(data) == "null" {
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return err
	}
	f.Ref = s
	return nil
}

// FileField is a named InputFile on a Method (photo, document, …).
type FileField struct {
	Field string
	File  *InputFile
}

// MethodFileFields returns the InputFile slots on m (if any).
func MethodFileFields(m Method) []FileField {
	switch v := m.(type) {
	case *SendPhoto:
		return []FileField{{"photo", &v.Photo}}
	case *SendDocument:
		return []FileField{{"document", &v.Document}}
	case *SendVideo:
		return []FileField{{"video", &v.Video}}
	case *SendAudio:
		return []FileField{{"audio", &v.Audio}}
	case *SendVoice:
		return []FileField{{"voice", &v.Voice}}
	case *SendAnimation:
		return []FileField{{"animation", &v.Animation}}
	default:
		return nil
	}
}

// BufferFiles reads every upload Reader on m into Data.
func BufferFiles(m Method) error {
	for _, f := range MethodFileFields(m) {
		if err := f.File.Buffer(); err != nil {
			return err
		}
	}
	return nil
}

// MethodHasUpload reports whether m carries raw bytes / a reader.
func MethodHasUpload(m Method) bool {
	for _, f := range MethodFileFields(m) {
		if f.File.IsUpload() {
			return true
		}
	}
	return false
}

// ApplyUploads merges multipart file parts into m. Parts named after the
// JSON field (photo, document, …) or after an attach:// reference are accepted.
func ApplyUploads(m Method, files map[string]InputFile) {
	if len(files) == 0 {
		return
	}
	for _, f := range MethodFileFields(m) {
		*f.File = mergeInputFile(*f.File, files, f.Field)
	}
}

func mergeInputFile(cur InputFile, files map[string]InputFile, field string) InputFile {
	if cur.IsUpload() {
		return cur
	}
	if strings.HasPrefix(cur.Ref, attachPrefix) {
		name := strings.TrimPrefix(cur.Ref, attachPrefix)
		if up, ok := files[name]; ok {
			if up.Name == "" {
				up.Name = name
			}
			return up
		}
	}
	if up, ok := files[field]; ok {
		return up
	}
	return cur
}

// EncodeMethod marshals m as application/json, or as multipart/form-data when
// any field is a raw upload. Call BufferFiles first so retries can rebuild the
// same body from Data.
func EncodeMethod(m Method) (contentType string, body []byte, err error) {
	if m == nil {
		return "", nil, fmt.Errorf("botapi: nil method")
	}
	if err := BufferFiles(m); err != nil {
		return "", nil, err
	}
	if !MethodHasUpload(m) {
		raw, err := json.Marshal(m)
		if err != nil {
			return "", nil, err
		}
		return "application/json", raw, nil
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return "", nil, err
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return "", nil, err
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for _, f := range MethodFileFields(m) {
		if !f.File.IsUpload() {
			continue
		}
		filename := f.File.Name
		if filename == "" {
			filename = f.Field
		}
		part, err := w.CreateFormFile(f.Field, filename)
		if err != nil {
			return "", nil, err
		}
		if _, err := part.Write(f.File.Data); err != nil {
			return "", nil, err
		}
		delete(obj, f.Field)
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := w.WriteField(k, formValue(obj[k])); err != nil {
			return "", nil, err
		}
	}
	if err := w.Close(); err != nil {
		return "", nil, err
	}
	return w.FormDataContentType(), buf.Bytes(), nil
}

func formValue(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		return strconv.FormatBool(t)
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case json.Number:
		return t.String()
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(b)
	}
}
