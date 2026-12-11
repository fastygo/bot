package messenger

import (
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/fastygo/bot/pkg/botapi"
)

// ParseEntities finds bot_command (/start, /help@grokbot), mention (@username) and url entities in text. Offsets and
// lengths are in UTF-16 code units, as in the Telegram Bot API.
func ParseEntities(text string) []botapi.MessageEntity {
	var out []botapi.MessageEntity
	runes := []rune(text)
	u16 := 0 // UTF-16 offset of runes[i]
	for i := 0; i < len(runes); {
		r := runes[i]
		atWordStart := i == 0 || unicode.IsSpace(runes[i-1])
		if atWordStart && (r == '/' || r == '@') {
			j := i + 1
			for j < len(runes) && isNameRune(runes[j]) {
				j++
			}
			if r == '/' && j < len(runes) && runes[j] == '@' { // /cmd@botname
				k := j + 1
				for k < len(runes) && isNameRune(runes[k]) {
					k++
				}
				if k > j+1 {
					j = k
				}
			}
			if j > i+1 && (j == len(runes) || !isNameRune(runes[j])) {
				kind := "mention"
				if r == '/' {
					kind = "bot_command"
				}
				n := utf16Len(runes[i:j])
				out = append(out, botapi.MessageEntity{Type: kind, Offset: u16, Length: n})
				u16 += n
				i = j
				continue
			}
		}
		if atWordStart && (strings.HasPrefix(string(runes[i:min(i+8, len(runes))]), "https://") || strings.HasPrefix(string(runes[i:min(i+7, len(runes))]), "http://")) {
			j := i
			for j < len(runes) && !unicode.IsSpace(runes[j]) {
				j++
			}
			n := utf16Len(runes[i:j])
			out = append(out, botapi.MessageEntity{Type: "url", Offset: u16, Length: n})
			u16 += n
			i = j
			continue
		}
		u16 += utf16Len(runes[i : i+1])
		i++
	}
	return out
}

func isNameRune(r rune) bool {
	return r == '_' || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func utf16Len(rs []rune) int { return len(utf16.Encode(rs)) }

// EntityText returns the part of text an entity covers.
func EntityText(text string, e botapi.MessageEntity) string {
	u := utf16.Encode([]rune(text))
	if e.Offset < 0 || e.Offset+e.Length > len(u) {
		return ""
	}
	return string(utf16.Decode(u[e.Offset : e.Offset+e.Length]))
}

// Command returns the command name and its @target (both lower-case, without / and @) when text starts with a
// bot_command entity, e.g. "/help@GrokBot x" is ("help", "grokbot", true).
func Command(text string, entities []botapi.MessageEntity) (name, target string, ok bool) {
	if len(entities) == 0 || entities[0].Type != "bot_command" || entities[0].Offset != 0 {
		return "", "", false
	}
	cmd := strings.TrimPrefix(EntityText(text, entities[0]), "/")
	name, target, _ = strings.Cut(cmd, "@")
	return strings.ToLower(name), strings.ToLower(target), name != ""
}

// Mentions returns the lower-case usernames mentioned in text (without @).
func Mentions(text string, entities []botapi.MessageEntity) []string {
	var out []string
	for _, e := range entities {
		if e.Type == "mention" {
			out = append(out, strings.ToLower(strings.TrimPrefix(EntityText(text, e), "@")))
		}
	}
	return out
}
