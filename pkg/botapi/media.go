package botapi

// OutgoingPhoto identifies a photo for delivery.Message. Use InputFile() for
// sendPhoto (file_id, URL, or raw bytes).
type OutgoingPhoto struct {
	FileID   string `json:"file_id,omitempty"`
	URL      string `json:"url,omitempty"`
	Filename string `json:"filename,omitempty"`
	Data     []byte `json:"-"`
	Caption  string `json:"caption,omitempty"`
}

// FileRef returns the Bot API sendPhoto "photo" string (file_id, else URL).
func (p *OutgoingPhoto) FileRef() string {
	if p == nil {
		return ""
	}
	if p.FileID != "" {
		return p.FileID
	}
	return p.URL
}

// InputFile is the sendPhoto photo field (file_id, URL, or raw upload).
func (p *OutgoingPhoto) InputFile() InputFile {
	if p == nil {
		return InputFile{}
	}
	if len(p.Data) > 0 {
		name := p.Filename
		if name == "" {
			name = "photo.jpg"
		}
		return FileBytes(name, p.Data)
	}
	if p.FileID != "" {
		return FileID(p.FileID)
	}
	return FileURL(p.URL)
}

// OutgoingDocument identifies a document for delivery.Message.
type OutgoingDocument struct {
	FileID   string `json:"file_id,omitempty"`
	URL      string `json:"url,omitempty"`
	Filename string `json:"filename,omitempty"`
	Data     []byte `json:"-"`
	Caption  string `json:"caption,omitempty"`
}

// FileRef returns the file_id or URL to send, if any.
func (d *OutgoingDocument) FileRef() string {
	if d == nil {
		return ""
	}
	if d.FileID != "" {
		return d.FileID
	}
	return d.URL
}

// InputFile converts the document reference into a Bot API InputFile.
func (d *OutgoingDocument) InputFile() InputFile {
	if d == nil {
		return InputFile{}
	}
	if len(d.Data) > 0 {
		name := d.Filename
		if name == "" {
			name = "file"
		}
		return FileBytes(name, d.Data)
	}
	if d.FileID != "" {
		return FileID(d.FileID)
	}
	return FileURL(d.URL)
}

// OutgoingVideo identifies a video for delivery.Message.
type OutgoingVideo struct {
	FileID   string `json:"file_id,omitempty"`
	URL      string `json:"url,omitempty"`
	Filename string `json:"filename,omitempty"`
	Data     []byte `json:"-"`
	Caption  string `json:"caption,omitempty"`
}

// FileRef returns the file_id or URL to send, if any.
func (v *OutgoingVideo) FileRef() string {
	if v == nil {
		return ""
	}
	if v.FileID != "" {
		return v.FileID
	}
	return v.URL
}

// InputFile converts the video reference into a Bot API InputFile.
func (v *OutgoingVideo) InputFile() InputFile {
	if v == nil {
		return InputFile{}
	}
	if len(v.Data) > 0 {
		name := v.Filename
		if name == "" {
			name = "video.mp4"
		}
		return FileBytes(name, v.Data)
	}
	if v.FileID != "" {
		return FileID(v.FileID)
	}
	return FileURL(v.URL)
}
