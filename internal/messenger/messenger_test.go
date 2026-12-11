package messenger

import (
	"bytes"
	"strings"
	"testing"

	"github.com/fastygo/bot/pkg/botapi"
)

func TestParseEntitiesUsesUTF16Offsets(t *testing.T) {
	text := "😀 /start@grok_bot hi @alice see https://x.ai"
	ents := ParseEntities(text)
	var kinds []string
	for _, e := range ents {
		kinds = append(kinds, e.Type+"="+EntityText(text, e))
	}
	want := "bot_command=/start@grok_bot|mention=@alice|url=https://x.ai"
	if got := strings.Join(kinds, "|"); got != want {
		t.Fatalf("entities = %s, want %s", got, want)
	}
	if ents[0].Offset != 3 { // the emoji is two UTF-16 units, then a space
		t.Fatalf("offset = %d, want 3", ents[0].Offset)
	}
	name, target, ok := Command(text[len("😀 "):], ParseEntities(text[len("😀 "):]))
	if !ok || name != "start" || target != "grok_bot" {
		t.Fatalf("Command = %q %q %v", name, target, ok)
	}
	if m := Mentions(text, ents); len(m) != 1 || m[0] != "alice" {
		t.Fatalf("Mentions = %v", m)
	}
}

func TestTokensAreRandomHashedAndRedacted(t *testing.T) {
	a, err := NewToken(101, bytes.NewReader(bytes.Repeat([]byte{1}, 64)))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := NewToken(101, bytes.NewReader(bytes.Repeat([]byte{2}, 64)))
	if a == b || !strings.HasPrefix(a, "101:") {
		t.Fatalf("tokens %q %q", a, b)
	}
	if id, ok := SplitToken(a); !ok || id != 101 {
		t.Fatalf("SplitToken = %d %v", id, ok)
	}
	for _, bad := range []string{"", "101", ":abc", "x:abc", "101:"} {
		if _, ok := SplitToken(bad); ok {
			t.Errorf("SplitToken(%q) accepted", bad)
		}
	}
	h := HashToken(a)
	if strings.Contains(h, strings.TrimPrefix(a, "101:")) || !TokenMatches(a, h) || TokenMatches(b, h) {
		t.Fatal("hash does not hide or match the token")
	}
	if r := RedactToken("GET /bot" + a + "/getMe"); strings.Contains(r, a[4:]) || !strings.Contains(r, "101:***") {
		t.Fatalf("RedactToken = %q", r)
	}
}

func TestUsernames(t *testing.T) {
	for u, want := range map[string]bool{"grok_bot": true, "GrokBot": true, "grokbot": true, "grok": false, "bot": false, "1bot": false, "ab_bot": true, "x y bot": false} {
		if got := ValidBotUsername(u); got != want {
			t.Errorf("ValidBotUsername(%q) = %v", u, got)
		}
	}
}

func TestCommandList(t *testing.T) {
	cmds, err := ParseCommandList("start - begin\n/help — how it works\n\n")
	if err != nil || len(cmds) != 2 || cmds[1].Command != "help" || cmds[1].Description != "how it works" {
		t.Fatalf("ParseCommandList = %+v %v", cmds, err)
	}
	if _, err := CheckCommands([]botapi.BotCommand{{Command: "Bad-One", Description: "x"}}); err == nil {
		t.Fatal("invalid command accepted")
	}
	if _, err := CheckCommands([]botapi.BotCommand{{Command: "ok", Description: ""}}); err == nil {
		t.Fatal("empty description accepted")
	}
}

func TestGroupPrivacyMode(t *testing.T) {
	cmd := Message{FromID: 100, Text: "/help", Entities: ParseEntities("/help")}
	other := Message{FromID: 100, Text: "/help@other_bot", Entities: ParseEntities("/help@other_bot")}
	mention := Message{FromID: 100, Text: "hi @grok_bot", Entities: ParseEntities("hi @grok_bot")}
	plain := Message{FromID: 100, Text: "hello all", Entities: ParseEntities("hello all")}
	joined := Message{FromID: 100, Service: ServiceMemberAdded, ServiceUser: 101}
	for name, c := range map[string]struct {
		m       Message
		replyTo int64
		want    bool
	}{
		"command": {cmd, 0, true}, "someone else's command": {other, 0, false}, "mention": {mention, 0, true},
		"plain": {plain, 0, false}, "reply to the bot": {plain, 101, true}, "member service": {joined, 0, true},
	} {
		if got := BotSeesGroupMessage("grok_bot", 101, c.m, c.replyTo); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

func TestWebhookURLs(t *testing.T) {
	for u, want := range map[string]bool{"https://example.com/h": true, "http://127.0.0.1:8080/h": true, "http://localhost/h": true,
		"http://example.com/h": false, "ftp://x": false, "": false, "http://[::1]:1/h": true} {
		if got := WebhookAllowed(u); got != want {
			t.Errorf("WebhookAllowed(%q) = %v", u, got)
		}
	}
}
