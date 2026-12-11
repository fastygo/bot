package botapi

import "strings"

// Parse modes accepted by Telegram for text and captions.
const (
	ParseModeHTML       = "HTML"
	ParseModeMarkdownV2 = "MarkdownV2"
	ParseModeMarkdown   = "Markdown"
)

const markdownV2Specials = `_*[]()~` + "`" + `>#+-=|{}.!`

// EscapeHTML escapes &, < and > for Telegram HTML parse_mode.
func EscapeHTML(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	return s
}

// EscapeMarkdownV2 escapes plain text for Telegram MarkdownV2 parse_mode.
// Use it for user input and other dynamic text, not for already-formatted markup.
func EscapeMarkdownV2(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r == '\\' || strings.ContainsRune(markdownV2Specials, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}
