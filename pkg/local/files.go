package local

import (
	"fmt"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/fastygo/bot/pkg/botapi"
)

type storedFile struct {
	Meta botapi.File
	Name string
	MIME string
	Data []byte
}

func (b *botInst) putFile(kind, name, mimeType string, data []byte) *storedFile {
	b.nextFile++
	id := fmt.Sprintf("localfile-%d", b.nextFile)
	if kind == "" {
		kind = "files"
	}
	if name == "" {
		name = id
	}
	if mimeType == "" {
		mimeType = mimeFromName(name, data)
	}
	filePath := kind + "/" + id
	sf := &storedFile{
		Meta: botapi.File{
			FileID:       id,
			FileUniqueID: id,
			FileSize:     int64(len(data)),
			FilePath:     filePath,
		},
		Name: name,
		MIME: mimeType,
		Data: data,
	}
	if b.files == nil {
		b.files = make(map[string]*storedFile)
	}
	if b.filesByPath == nil {
		b.filesByPath = make(map[string]*storedFile)
	}
	b.files[id] = sf
	b.filesByPath[filePath] = sf
	return sf
}

func mimeFromName(name string, data []byte) string {
	if ext := path.Ext(name); ext != "" {
		if t := mime.TypeByExtension(ext); t != "" {
			return t
		}
	}
	if len(data) > 0 {
		return http.DetectContentType(data)
	}
	return "application/octet-stream"
}

func resolveInputFile(b *botInst, kind string, in botapi.InputFile) (fileID, fileName, mimeType string, size int64, ok bool) {
	if in.IsUpload() {
		sf := b.putFile(kind, in.Name, "", in.Data)
		return sf.Meta.FileID, sf.Name, sf.MIME, sf.Meta.FileSize, true
	}
	if in.Ref == "" || strings.HasPrefix(in.Ref, "attach://") {
		return "", "", "", 0, false
	}
	if sf := b.files[in.Ref]; sf != nil {
		return sf.Meta.FileID, sf.Name, sf.MIME, sf.Meta.FileSize, true
	}
	return in.Ref, in.Name, "", 0, true
}
