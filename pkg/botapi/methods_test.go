package botapi

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMethodNames(t *testing.T) {
	cases := []struct {
		m    Method
		name string
	}{
		{&SendMessage{}, "sendMessage"},
		{&EditMessageText{}, "editMessageText"},
		{&EditMessageReplyMarkup{}, "editMessageReplyMarkup"},
		{&AnswerCallbackQuery{}, "answerCallbackQuery"},
		{&AnswerInlineQuery{}, "answerInlineQuery"},
		{&SendPhoto{}, "sendPhoto"},
		{&SendDocument{}, "sendDocument"},
		{&SendVideo{}, "sendVideo"},
		{&SendAudio{}, "sendAudio"},
		{&SendVoice{}, "sendVoice"},
		{&SendAnimation{}, "sendAnimation"},
		{&GetFile{}, "getFile"},
		{&SendChatAction{}, "sendChatAction"},
		{&DeleteMessage{}, "deleteMessage"},
		{&SetMyCommands{}, "setMyCommands"},
		{&GetMe{}, "getMe"},
		{&SetWebhook{}, "setWebhook"},
		{&DeleteWebhook{}, "deleteWebhook"},
		{&GetWebhookInfo{}, "getWebhookInfo"},
		{&GetUpdates{}, "getUpdates"},
		{&SetChatMenuButton{}, "setChatMenuButton"},
	}
	for _, tc := range cases {
		if got := tc.m.MethodName(); got != tc.name {
			t.Errorf("%T.MethodName() = %q, want %q", tc.m, got, tc.name)
		}
	}
}

func TestSendMessageJSONFieldNames(t *testing.T) {
	m := &SendMessage{
		ChatID: NewChatID(42),
		Text:   "hello",
		ReplyMarkup: &InlineKeyboardMarkup{
			InlineKeyboard: [][]InlineKeyboardButton{
				{{Text: "OK", CallbackData: "ok"}},
			},
		},
	}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		t.Fatal(err)
	}
	if _, ok := obj["chat_id"]; !ok {
		t.Fatalf("missing chat_id: %s", raw)
	}
	if obj["text"] != "hello" {
		t.Fatalf("text: %s", raw)
	}
	rm, ok := obj["reply_markup"].(map[string]any)
	if !ok {
		t.Fatalf("reply_markup: %s", raw)
	}
	if _, ok := rm["inline_keyboard"]; !ok {
		t.Fatalf("inline_keyboard missing: %s", raw)
	}
	if _, ok := rm["keyboard"]; ok {
		t.Fatalf("mixed keyboard keys on inline markup: %s", raw)
	}
}

func TestReplyMarkupShapes(t *testing.T) {
	cases := []struct {
		name   string
		markup ReplyMarkup
		key    string
	}{
		{"inline", &InlineKeyboardMarkup{InlineKeyboard: [][]InlineKeyboardButton{{{Text: "A", CallbackData: "a"}}}}, "inline_keyboard"},
		{"reply", &ReplyKeyboardMarkup{Keyboard: [][]KeyboardButton{{{Text: "Hi"}}}, ResizeKeyboard: true}, "keyboard"},
		{"remove", &ReplyKeyboardRemove{RemoveKeyboard: true}, "remove_keyboard"},
		{"force", &ForceReply{ForceReply: true}, "force_reply"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.markup)
			if err != nil {
				t.Fatal(err)
			}
			var obj map[string]any
			if err := json.Unmarshal(raw, &obj); err != nil {
				t.Fatal(err)
			}
			if _, ok := obj[tc.key]; !ok {
				t.Fatalf("missing %s: %s", tc.key, raw)
			}
			got, err := UnmarshalReplyMarkup(raw)
			if err != nil {
				t.Fatal(err)
			}
			again, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var a, b map[string]any
			_ = json.Unmarshal(raw, &a)
			_ = json.Unmarshal(again, &b)
			if !jsonScalarMapsEqual(a, b) {
				t.Fatalf("round-trip markup\n %s\n %s", raw, again)
			}
		})
	}
}

func jsonScalarMapsEqual(a, b map[string]any) bool {
	ab, _ := json.Marshal(a)
	bb, _ := json.Marshal(b)
	var x, y any
	_ = json.Unmarshal(ab, &x)
	_ = json.Unmarshal(bb, &y)
	return jsonScalarDeepEqual(x, y)
}

func jsonScalarDeepEqual(a, b any) bool {
	switch av := a.(type) {
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for k, v := range av {
			if !jsonScalarDeepEqual(v, bv[k]) {
				return false
			}
		}
		return true
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return false
		}
		for i := range av {
			if !jsonScalarDeepEqual(av[i], bv[i]) {
				return false
			}
		}
		return true
	default:
		return jsonScalarEqual(a, b)
	}
}

func TestDecodeMethodSendMessage(t *testing.T) {
	raw := []byte(`{"chat_id":"99","text":"hi","reply_markup":{"force_reply":true}}`)
	m, err := DecodeMethod("sendMessage", raw)
	if err != nil {
		t.Fatal(err)
	}
	sm, ok := m.(*SendMessage)
	if !ok {
		t.Fatalf("type %T", m)
	}
	if sm.ChatID.Int64() != 99 || sm.Text != "hi" {
		t.Fatalf("%+v", sm)
	}
	if _, ok := sm.ReplyMarkup.(*ForceReply); !ok {
		t.Fatalf("markup %T", sm.ReplyMarkup)
	}
}

func TestResponseEnvelope(t *testing.T) {
	ok := OKResult(User{ID: 1, IsBot: true, FirstName: "B"})
	if !ok.OK || len(ok.Result) == 0 {
		t.Fatalf("%+v", ok)
	}
	raw, _ := json.Marshal(ok)
	var env Response
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	var u User
	if err := env.Decode(&u); err != nil || u.FirstName != "B" {
		t.Fatalf("%v %+v", err, u)
	}

	fail := ErrorResultRetry("Too Many Requests: retry after 3", 3)
	raw, _ = json.Marshal(fail)
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	if env.OK || env.ErrorCode != 429 || env.Parameters == nil || env.Parameters.RetryAfter != 3 {
		t.Fatalf("%+v %s", env, raw)
	}
	apiErr := ErrFromResponse("sendMessage", env).(*APIError)
	if apiErr.RetryAfter().Seconds() != 3 {
		t.Fatalf("retry %s", apiErr.RetryAfter())
	}
}

func TestChatIDJSON(t *testing.T) {
	n := NewChatID(42)
	raw, _ := json.Marshal(n)
	if string(raw) != "42" {
		t.Fatalf("numeric %s", raw)
	}
	u := UsernameChatID("mybot")
	raw, _ = json.Marshal(u)
	if string(raw) != `"@mybot"` {
		t.Fatalf("username %s", raw)
	}
	var c ChatID
	if err := json.Unmarshal([]byte(`"1001"`), &c); err != nil || c.Int64() != 1001 {
		t.Fatalf("string number: %v %+v", err, c)
	}
}

func TestSetChatMenuButtonOmitsZeroChatID(t *testing.T) {
	m := &SetChatMenuButton{MenuButton: &MenuButton{Type: MenuButtonWebApp, Text: "App"}}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "chat_id") {
		t.Fatalf("zero chat_id should be omitted: %s", raw)
	}
	m.ChatID = NewChatID(9)
	raw, err = json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"chat_id":9`) {
		t.Fatalf("expected chat_id: %s", raw)
	}
}
