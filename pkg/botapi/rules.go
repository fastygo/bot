package botapi

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// The rules every Bot API server in this module applies (internal/messenger and pkg/local), so a bot sees the same
// 400s on both and on api.telegram.org. contracts/botapi.yaml lists them; tests/parity checks them with
// github.com/go-telegram/bot.

// MaxTextLength is Telegram's limit for a message text, in characters.
const MaxTextLength = 4096

// MaxCallbackData is Telegram's limit for InlineKeyboardButton.callback_data, in bytes.
const MaxCallbackData = 64

// CheckText trims trailing whitespace and rejects an empty or too long message text.
func CheckText(text string) (string, error) {
	text = strings.TrimRight(text, " \n\t")
	if strings.TrimSpace(text) == "" {
		return "", errors.New("message text is empty")
	}
	if len([]rune(text)) > MaxTextLength {
		return "", errors.New("message is too long")
	}
	return text, nil
}

// CheckInlineKeyboard rejects buttons Telegram rejects: no text, callback_data over 64 bytes, or no action.
func CheckInlineKeyboard(m *InlineKeyboardMarkup) error {
	if m == nil {
		return nil
	}
	for _, row := range m.InlineKeyboard {
		for _, btn := range row {
			if btn.Text == "" {
				return errors.New("inline keyboard button text is empty")
			}
			if len(btn.CallbackData) > MaxCallbackData {
				return errors.New("BUTTON_DATA_INVALID")
			}
			if btn.CallbackData == "" && btn.URL == "" && btn.SwitchInlineQuery == nil && btn.SwitchInlineQueryCurrentChat == nil && btn.CopyText == nil {
				return errors.New("inline keyboard button must have callback_data, url, switch_inline_query* or copy_text")
			}
		}
	}
	return nil
}

// CheckInlineResults accepts at most 50 InlineQueryResultArticle results with input_message_content.message_text,
// the only kind the servers here can post.
func CheckInlineResults(raw json.RawMessage) error {
	var rs []struct {
		Type                string `json:"type"`
		ID                  string `json:"id"`
		Title               string `json:"title"`
		InputMessageContent *struct {
			MessageText string `json:"message_text"`
		} `json:"input_message_content"`
	}
	if err := json.Unmarshal(raw, &rs); err != nil {
		return errors.New("results must be an array of InlineQueryResult")
	}
	if len(rs) > 50 {
		return errors.New("too many inline query results")
	}
	for _, r := range rs {
		if r.Type != "article" || r.ID == "" || r.Title == "" || r.InputMessageContent == nil || r.InputMessageContent.MessageText == "" {
			return errors.New("only InlineQueryResultArticle with id, title and input_message_content.message_text is supported")
		}
	}
	return nil
}

var commandRe = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)

// CheckCommands normalises and validates a command list (Telegram rules: 1-32 characters a-z0-9_, description 1-256,
// at most 100).
func CheckCommands(cmds []BotCommand) ([]BotCommand, error) {
	if len(cmds) > 100 {
		return nil, errors.New("too many commands")
	}
	out := make([]BotCommand, 0, len(cmds))
	for _, c := range cmds {
		c.Command = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(c.Command), "/"))
		c.Description = strings.TrimSpace(c.Description)
		if !commandRe.MatchString(c.Command) {
			return nil, errors.New("command must be 1-32 characters: a-z, 0-9 and _")
		}
		if c.Description == "" || len([]rune(c.Description)) > 256 {
			return nil, errors.New("command description must be 1-256 characters")
		}
		out = append(out, c)
	}
	return out, nil
}

// StringParams are the method parameters of type String (or InputFile given as a file_id or URL). A form value
// (multipart/form-data or x-www-form-urlencoded, which github.com/go-telegram/bot and curl -F send) for one of them
// stays text even when it looks like a number, a boolean or JSON: text=42 is the message "42".
var StringParams = map[string]bool{
	"text": true, "caption": true, "parse_mode": true, "url": true, "secret_token": true, "ip_address": true,
	"callback_query_id": true, "inline_query_id": true, "next_offset": true, "action": true, "language_code": true,
	"business_connection_id": true, "message_effect_id": true, "inline_message_id": true, "file_id": true,
	"photo": true, "document": true, "video": true, "audio": true, "voice": true, "animation": true, "thumbnail": true,
}

// FormParams turns form values into the JSON object of a method's parameters: String parameters stay strings,
// JSON-serialized objects and arrays (reply_markup, commands, results, allowed_updates) decode, and integers, floats
// and booleans become JSON numbers and booleans, as the Bot API reads them.
func FormParams(values map[string][]string) json.RawMessage {
	obj := make(map[string]any, len(values))
	for k, vs := range values {
		if len(vs) == 0 {
			continue
		}
		obj[k] = formParam(k, vs[0])
	}
	raw, err := json.Marshal(obj)
	if err != nil || len(raw) == 0 {
		return json.RawMessage("{}")
	}
	return raw
}

func formParam(key, v string) any {
	if StringParams[key] {
		return v
	}
	if t := strings.TrimSpace(v); strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
		var decoded any
		if json.Unmarshal([]byte(t), &decoded) == nil {
			return decoded
		}
		return v
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil {
		return n
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil && !strings.ContainsAny(v, "xXpPnN_") {
		return f
	}
	if v == "true" || v == "false" {
		return v == "true"
	}
	return v
}
