package local

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/fastygo/bot/pkg/botapi"
)

// BotAPI returns an http.Handler serving Telegram's
//
//	POST /bot<token>/<method>
//	GET  /file/bot<token>/<file_path>
//
// path layout (token is "<digits>:<secret>").
func (h *Hub) BotAPI() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, _, ok := parseFilePath(r.URL.Path); ok {
			h.ServeFile(w, r)
			return
		}
		h.ServeBotAPI(w, r)
	})
}

// ServeBotAPI implements http.Handler for /bot<token>/<method>.
func (h *Hub) ServeBotAPI(w http.ResponseWriter, r *http.Request) {
	token, method, ok := parseBotPath(r.URL.Path)
	if !ok {
		writeAPI(w, botapi.ErrorResult(404, "Not Found"))
		return
	}
	params, files, err := readParams(r)
	if err != nil {
		writeAPI(w, botapi.ErrorResult(400, "Bad Request: "+err.Error()))
		return
	}
	resp := h.CallWithFiles(r.Context(), token, method, params, files)
	writeAPI(w, resp)
}

// ServeFile implements GET /file/bot<token>/<file_path>.
func (h *Hub) ServeFile(w http.ResponseWriter, r *http.Request) {
	token, filePath, ok := parseFilePath(r.URL.Path)
	if !ok {
		http.Error(w, "Not Found", http.StatusNotFound)
		return
	}
	h.mu.Lock()
	b, err := h.botLocked(token)
	var sf *storedFile
	if err == nil {
		sf = b.filesByPath[filePath]
	}
	h.mu.Unlock()
	if err != nil {
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if sf == nil {
		http.Error(w, "Not Found", http.StatusNotFound)
		return
	}
	if sf.MIME != "" {
		w.Header().Set("Content-Type", sf.MIME)
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	if sf.Name != "" && !strings.ContainsAny(sf.Name, `"`) {
		w.Header().Set("Content-Disposition", `inline; filename="`+sf.Name+`"`)
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(sf.Data)))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(sf.Data)
}

func parseFilePath(path string) (token, filePath string, ok bool) {
	path = strings.TrimPrefix(path, "/")
	if !strings.HasPrefix(path, "file/bot") {
		return "", "", false
	}
	rest := strings.TrimPrefix(path, "file/bot")
	idx := strings.Index(rest, "/")
	if idx <= 0 || idx == len(rest)-1 {
		return "", "", false
	}
	token, filePath = rest[:idx], rest[idx+1:]
	if !ValidToken(token) || filePath == "" {
		return "", "", false
	}
	return token, filePath, true
}

func parseBotPath(path string) (token, method string, ok bool) {
	path = strings.TrimPrefix(path, "/")
	if !strings.HasPrefix(path, "bot") {
		return "", "", false
	}
	rest := strings.TrimPrefix(path, "bot")
	idx := strings.LastIndex(rest, "/")
	if idx <= 0 || idx == len(rest)-1 {
		return "", "", false
	}
	token, method = rest[:idx], rest[idx+1:]
	if !ValidToken(token) || method == "" {
		return "", "", false
	}
	if i := strings.IndexByte(method, '?'); i >= 0 {
		method = method[:i]
	}
	return token, method, true
}

func writeAPI(w http.ResponseWriter, resp botapi.Response) {
	w.Header().Set("Content-Type", "application/json")
	status := http.StatusOK
	if !resp.OK && resp.ErrorCode != 0 {
		status = resp.ErrorCode
		if status < 400 || status > 599 {
			status = http.StatusBadRequest
		}
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func readParams(r *http.Request) (json.RawMessage, map[string]botapi.InputFile, error) {
	ct := r.Header.Get("Content-Type")
	media, _, _ := mime.ParseMediaType(ct)
	switch media {
	case "application/json":
		defer r.Body.Close()
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, nil, err
		}
		if len(strings.TrimSpace(string(b))) == 0 {
			return []byte("{}"), nil, nil
		}
		return b, nil, nil
	case "multipart/form-data":
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			// go-telegram/bot getMe sends an empty multipart body.
			return []byte("{}"), nil, nil
		}
		files := map[string]botapi.InputFile{}
		if r.MultipartForm != nil {
			for field, fhs := range r.MultipartForm.File {
				if len(fhs) == 0 {
					continue
				}
				fh := fhs[0]
				f, err := fh.Open()
				if err != nil {
					return nil, nil, err
				}
				data, err := io.ReadAll(f)
				_ = f.Close()
				if err != nil {
					return nil, nil, err
				}
				files[field] = botapi.FileBytes(fh.Filename, data)
			}
		}
		params := formValuesToJSON(r.MultipartForm.Value)
		return params, files, nil
	default:
		if err := r.ParseForm(); err != nil {
			return []byte("{}"), nil, nil
		}
		vals := map[string][]string(r.Form)
		return formValuesToJSON(vals), nil, nil
	}
}

func formValuesToJSON(values map[string][]string) json.RawMessage {
	obj := make(map[string]any, len(values))
	for k, vs := range values {
		if len(vs) == 0 {
			continue
		}
		v := vs[0]
		var decoded any
		if json.Unmarshal([]byte(v), &decoded) == nil {
			obj[k] = decoded
			continue
		}
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			obj[k] = n
			continue
		}
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			obj[k] = f
			continue
		}
		if v == "true" || v == "false" {
			obj[k] = v == "true"
			continue
		}
		obj[k] = v
	}
	raw, _ := json.Marshal(obj)
	if len(raw) == 0 {
		return []byte("{}")
	}
	return raw
}
