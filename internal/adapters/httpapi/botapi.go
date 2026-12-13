package httpapi

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"go.laravel.com/web"

	"github.com/fastygo/bot/internal/messenger"
	"github.com/fastygo/bot/pkg/botapi"
)

// ParseBotPath splits /bot<token>/<method>.
func ParseBotPath(path string) (token, method string, ok bool) {
	rest, found := strings.CutPrefix(path, "/bot")
	if !found {
		return "", "", false
	}
	i := strings.LastIndex(rest, "/")
	if i <= 0 || i == len(rest)-1 {
		return "", "", false
	}
	return rest[:i], rest[i+1:], true
}

// BotAPI answers a Telegram-shaped Bot API call: POST/GET /bot<token>/<method> with JSON, form or query params.
// The token never appears in the answer or logs.
func BotAPI(m *messenger.Service, r *web.Request, token, method string) *web.Response {
	params, err := readParams(r)
	var resp botapi.Response
	if err != nil {
		resp = botapi.ErrorResult(400, "Bad Request: "+err.Error())
	} else {
		resp = m.CallAPI(r.Context(), token, method, params)
	}
	status := http.StatusOK
	if !resp.OK {
		status = resp.ErrorCode
		if status < 400 || status > 599 {
			status = http.StatusBadRequest
		}
	}
	return web.JSON(v1(resp)).WithStatus(status).WithHeader("Cache-Control", "no-store")
}

// readParams reads a method's parameters from the query string and a JSON, x-www-form-urlencoded or multipart body
// (github.com/go-telegram/bot sends every call as multipart/form-data).
func readParams(r *web.Request) (json.RawMessage, error) {
	values := map[string][]string(r.URL.Query())
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	switch media {
	case "application/json":
		b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(string(b)) == "" {
			return botapi.FormParams(values), nil
		}
		return normalizeJSON(b), nil
	case "multipart/form-data":
		if err := r.ParseMultipartForm(1 << 20); err == nil && r.MultipartForm != nil {
			for k, v := range r.MultipartForm.Value {
				values[k] = v
			}
			break
		}
		// The framework reads a multipart body into the request input before the handler runs, so r.Body is
		// drained: take the fields from the parsed input instead.
		if err := r.ParseInput(); err != nil {
			return nil, err
		}
		body := map[string][]string{}
		r.Transform(func(key string, v any) any {
			if s, ok := v.(string); ok {
				body[key] = append(body[key], s)
			}
			return v
		})
		for k, v := range body {
			values[k] = v
		}
	case "application/x-www-form-urlencoded":
		if err := r.ParseForm(); err == nil {
			for k, v := range r.PostForm {
				values[k] = v
			}
		}
	}
	return botapi.FormParams(values), nil
}

// nested are parameters that libraries often send JSON-encoded inside a string, even in a JSON body.
var nested = map[string]bool{"reply_markup": true, "commands": true, "results": true, "allowed_updates": true,
	"entities": true, "reply_parameters": true, "link_preview_options": true, "scope": true, "button": true}

// normalizeJSON decodes JSON-in-a-string parameters and numeric-string ids, as the Bot API accepts both.
func normalizeJSON(b []byte) json.RawMessage {
	var obj map[string]json.RawMessage
	if json.Unmarshal(b, &obj) != nil {
		return b
	}
	changed := false
	for k, v := range obj {
		var str string
		if len(v) == 0 || v[0] != '"' || json.Unmarshal(v, &str) != nil {
			continue
		}
		t := strings.TrimSpace(str)
		switch {
		case nested[k] && (strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[")) && json.Valid([]byte(t)):
			obj[k], changed = json.RawMessage(t), true
		case (k == "chat_id" || k == "message_id" || k == "offset" || k == "limit" || k == "timeout") && isInt(t):
			obj[k], changed = json.RawMessage(t), true
		}
	}
	if !changed {
		return b
	}
	out, err := json.Marshal(obj)
	if err != nil {
		return b
	}
	return out
}

func isInt(s string) bool {
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil
}
