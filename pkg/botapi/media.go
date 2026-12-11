package botapi

// OutgoingPhoto identifies a photo for delivery.Message. Method JSON uses
// file_id or an HTTP URL (FileRef). Raw byte uploads are not part of Method.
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

// OutgoingDocument identifies a document for delivery.Message.
type OutgoingDocument struct {
	FileID   string `json:"file_id,omitempty"`
	URL      string `json:"url,omitempty"`
	Filename string `json:"filename,omitempty"`
	Data     []byte `json:"-"`
	Caption  string `json:"caption,omitempty"`
}

func (d *OutgoingDocument) FileRef() string {
	if d == nil {
		return ""
	}
	if d.FileID != "" {
		return d.FileID
	}
	return d.URL
}

// OutgoingVideo identifies a video for delivery.Message.
type OutgoingVideo struct {
	FileID   string `json:"file_id,omitempty"`
	URL      string `json:"url,omitempty"`
	Filename string `json:"filename,omitempty"`
	Data     []byte `json:"-"`
	Caption  string `json:"caption,omitempty"`
}

func (v *OutgoingVideo) FileRef() string {
	if v == nil {
		return ""
	}
	if v.FileID != "" {
		return v.FileID
	}
	return v.URL
}
