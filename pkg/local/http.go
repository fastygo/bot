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
//
// path layout (token is "<digits>:<secret>").
func (h *Hub) BotAPI() http.Handler {
	return http.HandlerFunc(h.ServeBotAPI)
}

// ServeBotAPI implements http.Handler for /bot<token>/<method>.
func (h *Hub) ServeBotAPI(w http.ResponseWriter, r *http.Request) {
	token, method, ok := parseBotPath(r.URL.Path)
	if !ok {
		writeAPI(w, botapi.ErrorResult(404, "Not Found"))
		return
	}
	params, err := readParams(r)
	if err != nil {
		writeAPI(w, botapi.ErrorResult(400, "Bad Request: "+err.Error()))
		return
	}
	resp := h.Call(r.Context(), token, method, params)
	writeAPI(w, resp)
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

func readParams(r *http.Request) (json.RawMessage, error) {
	ct := r.Header.Get("Content-Type")
	media, _, _ := mime.ParseMediaType(ct)
	switch media {
	case "application/json":
		defer r.Body.Close()
		b, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		if len(strings.TrimSpace(string(b))) == 0 {
			return []byte("{}"), nil
		}
		return b, nil
	case "multipart/form-data":
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			// go-telegram/bot getMe sends an empty multipart body.
			return []byte("{}"), nil
		}
		return formValuesToJSON(r.MultipartForm.Value), nil
	default:
		if err := r.ParseForm(); err != nil {
			return []byte("{}"), nil
		}
		vals := map[string][]string(r.Form)
		return formValuesToJSON(vals), nil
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
