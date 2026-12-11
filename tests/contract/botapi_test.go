// Contract tests for the Telegram-compatible Bot API (/bot<token>/<method>) and the BotFather flow, against the real
// application (tests/testapp).
package contract

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/fastygo/bot/tests/testapp"
)

type update struct {
	UpdateID      int64            `json:"update_id"`
	Message       *testapp.Message `json:"message"`
	EditedMessage *testapp.Message `json:"edited_message"`
	CallbackQuery *struct {
		ID      string           `json:"id"`
		Data    string           `json:"data"`
		Message *testapp.Message `json:"message"`
		From    struct {
			ID int64 `json:"id"`
		} `json:"from"`
	} `json:"callback_query"`
	InlineQuery *struct {
		ID    string `json:"id"`
		Query string `json:"query"`
	} `json:"inline_query"`
	MyChatMember *struct {
		NewChatMember struct {
			Status string `json:"status"`
		} `json:"new_chat_member"`
	} `json:"my_chat_member"`
}

func updates(t *testing.T, a *testapp.App, tok string, params map[string]any) []update {
	t.Helper()
	var us []update
	a.BotOK(t, tok, "getUpdates", params, &us)
	return us
}

// drain acknowledges everything pending and returns the next offset.
func drain(t *testing.T, a *testapp.App, tok string) int64 {
	t.Helper()
	us := updates(t, a, tok, map[string]any{"timeout": 0})
	if len(us) == 0 {
		return 0
	}
	next := us[len(us)-1].UpdateID + 1
	updates(t, a, tok, map[string]any{"offset": next, "timeout": 0})
	return next
}

func TestBotFatherIssuesAWorkingTokenThatIsStoredOnlyAsAHash(t *testing.T) {
	a := testapp.New(t)
	tok := a.NewBot(t, "Echo", "echo_bot")
	id, secret, ok := strings.Cut(tok, ":")
	if !ok || len(secret) < 30 {
		t.Fatalf("token %q is not <id>:<secret>", tok)
	}
	var me struct {
		ID       int64  `json:"id"`
		IsBot    bool   `json:"is_bot"`
		Username string `json:"username"`
	}
	a.BotOK(t, tok, "getMe", nil, &me)
	if !me.IsBot || me.Username != "echo_bot" || strconv.FormatInt(me.ID, 10) != id {
		t.Fatalf("getMe = %+v", me)
	}
	// The stored BotFather message has the token redacted.
	bf := a.Private(t, "BotFather")
	h := a.History(t, bf.ID)
	if last := h[len(h)-1].Text; strings.Contains(last, secret) || !strings.Contains(last, id+":***") {
		t.Fatalf("stored BotFather answer: %q", last)
	}
	// The database file never contains the secret part.
	raw, err := os.ReadFile(filepath.Join(a.DataDir, "bot.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	wal, _ := os.ReadFile(filepath.Join(a.DataDir, "bot.sqlite-wal"))
	if strings.Contains(string(raw)+string(wal), secret) {
		t.Fatal("the bot token secret is stored in the database")
	}
	// A wrong secret for the right id is rejected like Telegram does.
	status, r := a.Bot(t, id+":"+strings.Repeat("x", len(secret)), "getMe", nil)
	if status != 401 || r.OK || r.ErrorCode != 401 {
		t.Fatalf("wrong token: %d %+v", status, r)
	}
}

func TestTokenIsNeverEchoed(t *testing.T) {
	a := testapp.New(t)
	tok := a.NewBot(t, "Quiet", "quiet_bot")
	_, secret, _ := strings.Cut(tok, ":")
	for _, path := range []string{"/api/v1/bots", "/api/v1/bots/quiet_bot", "/api/v1/chats"} {
		_, body := a.Do(t, http.MethodGet, path, a.Host, nil)
		if strings.Contains(string(body), secret) {
			t.Errorf("%s echoes the bot token", path)
		}
	}
	a.BotOK(t, tok, "getMe", nil, nil)
	a.Bot(t, tok, "noSuchMethod", nil)
	a.Bot(t, tok+"x", "getMe", nil)
	if strings.Contains(a.Logs(), secret) {
		t.Error("the framework log contains the bot token: " + a.Logs()[max(0, strings.Index(a.Logs(), secret)-400):strings.Index(a.Logs(), secret)+50])
	}
	out, _ := a.CLI(t, "botfather", "mybots")
	if strings.Contains(out, secret) {
		t.Error("`botfather mybots` prints the token")
	}
	// Regenerating gives a new token; the old one stops working.
	out, _ = a.CLI(t, "botfather", "token", "quiet_bot")
	fresh := strings.TrimSpace(out)
	if fresh == tok || !strings.HasPrefix(fresh, strings.Split(tok, ":")[0]+":") {
		t.Fatalf("botfather token printed %q", out)
	}
	if status, _ := a.Bot(t, tok, "getMe", nil); status != 401 {
		t.Fatalf("old token still works: %d", status)
	}
	a.BotOK(t, fresh, "getMe", nil, nil)
}

func TestBotFatherRejectsUsernamesNotEndingInBot(t *testing.T) {
	a := testapp.New(t)
	bf := a.Private(t, "BotFather")
	a.Say(t, bf.ID, "/newbot")
	a.Say(t, bf.ID, "Shop")
	a.Say(t, bf.ID, "shopper")
	h := a.History(t, bf.ID)
	if last := h[len(h)-1].Text; !strings.Contains(strings.ToLower(last), "bot") || strings.Contains(last, "Done!") {
		t.Fatalf("BotFather accepted a username without the bot suffix: %q", last)
	}
	var bots struct {
		Bots []json.RawMessage `json:"bots"`
	}
	a.Owner(t, http.MethodGet, "/api/v1/bots", nil, &bots)
	if len(bots.Bots) != 0 {
		t.Fatalf("a bot was created: %s", bots.Bots)
	}
}

func TestGetUpdatesOffsetsAcknowledgeAndLongPollWakes(t *testing.T) {
	a := testapp.New(t)
	tok := a.NewBot(t, "Echo", "echo_bot")
	c := a.Private(t, "echo_bot")
	for _, s := range []string{"one", "two", "three"} {
		a.Say(t, c.ID, s)
	}
	us := updates(t, a, tok, map[string]any{"timeout": 0})
	if len(us) != 3 || us[0].Message.Text != "one" || us[2].Message.Text != "three" {
		t.Fatalf("updates = %+v", us)
	}
	if us[0].Message.Chat.ID != 100 || us[0].Message.From.ID != 100 {
		t.Fatalf("a private chat's id for the bot is the person's id: %+v", us[0].Message.Chat)
	}
	// Without an offset nothing is acknowledged.
	if again := updates(t, a, tok, map[string]any{"timeout": 0}); len(again) != 3 {
		t.Fatalf("unacknowledged updates = %d, want 3", len(again))
	}
	// limit and offset.
	if two := updates(t, a, tok, map[string]any{"offset": us[1].UpdateID, "limit": 1}); len(two) != 1 || two[0].Message.Text != "two" {
		t.Fatalf("offset/limit = %+v", two)
	}
	if rest := updates(t, a, tok, map[string]any{"offset": us[2].UpdateID + 1, "timeout": 0}); len(rest) != 0 {
		t.Fatalf("after ack = %d updates", len(rest))
	}
	// A long poll wakes up on a new message.
	go func() {
		time.Sleep(300 * time.Millisecond)
		a.Say(t, c.ID, "four")
	}()
	start := time.Now()
	got := updates(t, a, tok, map[string]any{"offset": us[2].UpdateID + 1, "timeout": 10})
	if len(got) != 1 || got[0].Message.Text != "four" || time.Since(start) > 5*time.Second {
		t.Fatalf("long poll = %+v after %s", got, time.Since(start))
	}
	// allowed_updates filters.
	a.Say(t, c.ID, "five")
	if f := updates(t, a, tok, map[string]any{"offset": got[0].UpdateID + 1, "timeout": 0, "allowed_updates": []string{"callback_query"}}); len(f) != 0 {
		t.Fatalf("allowed_updates ignored: %+v", f)
	}
}

func TestBotCommandEntitiesAndEditedMessage(t *testing.T) {
	a := testapp.New(t)
	tok := a.NewBot(t, "Echo", "echo_bot")
	c := a.Private(t, "echo_bot")
	m := a.Say(t, c.ID, "/start@echo_bot hello")
	var raw []map[string]any
	a.BotOK(t, tok, "getUpdates", map[string]any{"timeout": 0}, &raw)
	ents := raw[0]["message"].(map[string]any)["entities"].([]any)
	e := ents[0].(map[string]any)
	if e["type"] != "bot_command" || e["offset"].(float64) != 0 || e["length"].(float64) != 15 {
		t.Fatalf("entities = %v", ents)
	}
	next := int64(raw[0]["update_id"].(float64)) + 1
	a.Owner(t, http.MethodPatch, "/api/v1/chats/"+strconv.FormatInt(c.ID, 10)+"/messages/"+strconv.FormatInt(m.MessageID, 10), map[string]any{"text": "/start edited"}, nil)
	us := updates(t, a, tok, map[string]any{"offset": next, "timeout": 0})
	if len(us) != 1 || us[0].EditedMessage == nil || us[0].EditedMessage.Text != "/start edited" || us[0].EditedMessage.EditDate == 0 {
		t.Fatalf("edited_message = %+v", us)
	}
}

func TestKeyboardsReachTheClientAndCanBeRemoved(t *testing.T) {
	a := testapp.New(t)
	tok := a.NewBot(t, "Kb", "kb_bot")
	c := a.Private(t, "kb_bot")
	inline := map[string]any{"inline_keyboard": [][]map[string]any{{{"text": "Yes", "callback_data": "y"}, {"text": "Site", "url": "https://example.com"}}}}
	var sent testapp.Message
	a.BotOK(t, tok, "sendMessage", map[string]any{"chat_id": 100, "text": "Pick", "reply_markup": inline}, &sent)
	if sent.Chat.ID != 100 || !strings.Contains(string(sent.ReplyMarkup), `"callback_data":"y"`) {
		t.Fatalf("sendMessage result = %+v", sent)
	}
	h := a.History(t, c.ID)
	if got := string(h[len(h)-1].ReplyMarkup); !strings.Contains(got, `"callback_data":"y"`) || !strings.Contains(got, `"url":"https://example.com"`) {
		t.Fatalf("client sees reply_markup %s", got)
	}
	// reply_markup as a JSON string (what form-encoding libraries send) works too.
	kb := `{"keyboard":[[{"text":"A"},{"text":"B"}]],"resize_keyboard":true,"is_persistent":true}`
	a.BotOK(t, tok, "sendMessage", map[string]any{"chat_id": 100, "text": "Keyboard", "reply_markup": kb}, nil)
	var view testapp.ChatView
	a.Owner(t, http.MethodGet, "/api/v1/chats/"+strconv.FormatInt(c.ID, 10), nil, &view)
	if !strings.Contains(string(view.ReplyKeyboard), `"text":"A"`) {
		t.Fatalf("reply keyboard = %s", view.ReplyKeyboard)
	}
	a.BotOK(t, tok, "sendMessage", map[string]any{"chat_id": 100, "text": "Gone", "reply_markup": map[string]any{"remove_keyboard": true}}, nil)
	view = testapp.ChatView{}
	a.Owner(t, http.MethodGet, "/api/v1/chats/"+strconv.FormatInt(c.ID, 10), nil, &view)
	if len(view.ReplyKeyboard) != 0 && string(view.ReplyKeyboard) != "null" {
		t.Fatalf("ReplyKeyboardRemove left %s", view.ReplyKeyboard)
	}
	// editMessageReplyMarkup and editMessageText.
	a.BotOK(t, tok, "editMessageReplyMarkup", map[string]any{"chat_id": 100, "message_id": sent.MessageID, "reply_markup": map[string]any{"inline_keyboard": [][]map[string]any{{{"text": "No", "callback_data": "n"}}}}}, nil)
	a.BotOK(t, tok, "editMessageText", map[string]any{"chat_id": 100, "message_id": sent.MessageID, "text": "Picked"}, nil)
	h = a.History(t, c.ID)
	for _, m := range h {
		if m.MessageID == sent.MessageID {
			if m.Text != "Picked" || m.EditDate == 0 || strings.Contains(string(m.ReplyMarkup), `"y"`) {
				t.Fatalf("edited message = %+v %s", m, m.ReplyMarkup)
			}
		}
	}
	// Invalid markup is a 400.
	if status, r := a.Bot(t, tok, "sendMessage", map[string]any{"chat_id": 100, "text": "x", "reply_markup": map[string]any{"inline_keyboard": [][]map[string]any{{{"text": "no action"}}}}}); status != 400 || r.OK {
		t.Fatalf("a button without an action: %d %+v", status, r)
	}
	// deleteMessage.
	a.BotOK(t, tok, "deleteMessage", map[string]any{"chat_id": 100, "message_id": sent.MessageID}, nil)
	for _, m := range a.History(t, c.ID) {
		if m.MessageID == sent.MessageID {
			t.Fatal("deleteMessage left the message")
		}
	}
}

func TestCallbackQueryRoundTrip(t *testing.T) {
	a := testapp.New(t)
	tok := a.NewBot(t, "Cb", "cb_bot")
	c := a.Private(t, "cb_bot")
	next := drain(t, a, tok)
	var sent testapp.Message
	a.BotOK(t, tok, "sendMessage", map[string]any{"chat_id": 100, "text": "Pick", "reply_markup": map[string]any{"inline_keyboard": [][]map[string]any{{{"text": "Yes", "callback_data": "yes"}}}}}, &sent)

	type answer struct {
		Answered  bool   `json:"answered"`
		Text      string `json:"text"`
		ShowAlert bool   `json:"show_alert"`
	}
	done := make(chan answer, 1)
	go func() {
		var ans answer
		a.Owner(t, http.MethodPost, "/api/v1/chats/"+strconv.FormatInt(c.ID, 10)+"/messages/"+strconv.FormatInt(sent.MessageID, 10)+"/callback", map[string]string{"data": "yes"}, &ans)
		done <- ans
	}()
	us := updates(t, a, tok, map[string]any{"offset": next, "timeout": 5})
	if len(us) != 1 || us[0].CallbackQuery == nil || us[0].CallbackQuery.Data != "yes" || us[0].CallbackQuery.Message.MessageID != sent.MessageID || us[0].CallbackQuery.From.ID != 100 {
		t.Fatalf("callback update = %+v", us)
	}
	a.BotOK(t, tok, "answerCallbackQuery", map[string]any{"callback_query_id": us[0].CallbackQuery.ID, "text": "Saved", "show_alert": true}, nil)
	select {
	case ans := <-done:
		if !ans.Answered || ans.Text != "Saved" || !ans.ShowAlert {
			t.Fatalf("client got %+v", ans)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the press did not return after answerCallbackQuery")
	}
	// A button the message does not have is rejected.
	status, _ := a.Do(t, http.MethodPost, "/api/v1/chats/"+strconv.FormatInt(c.ID, 10)+"/messages/"+strconv.FormatInt(sent.MessageID, 10)+"/callback", a.Host, map[string]string{"data": "forged"})
	if status != 422 && status != 404 {
		t.Fatalf("forged callback data: %d", status)
	}
}

func TestInlineQueryRoundTrip(t *testing.T) {
	a := testapp.New(t)
	tok := a.NewBot(t, "In", "in_bot")
	bf := a.Private(t, "BotFather")
	next := drain(t, a, tok)
	type results struct {
		QueryID  string `json:"query_id"`
		Answered bool   `json:"answered"`
		Results  []struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"results"`
	}
	done := make(chan results, 1)
	go func() {
		var r results
		a.Owner(t, http.MethodPost, "/api/v1/inline", map[string]any{"chat_id": bf.ID, "bot": "in_bot", "query": "cats"}, &r)
		done <- r
	}()
	us := updates(t, a, tok, map[string]any{"offset": next, "timeout": 5})
	if len(us) != 1 || us[0].InlineQuery == nil || us[0].InlineQuery.Query != "cats" {
		t.Fatalf("inline update = %+v", us)
	}
	a.BotOK(t, tok, "answerInlineQuery", map[string]any{"inline_query_id": us[0].InlineQuery.ID, "results": []map[string]any{
		{"type": "article", "id": "a1", "title": "Cats!", "input_message_content": map[string]any{"message_text": "🐱 cats"}},
	}}, nil)
	var r results
	select {
	case r = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("inline query did not return")
	}
	if !r.Answered || len(r.Results) != 1 || r.Results[0].Title != "Cats!" {
		t.Fatalf("results = %+v", r)
	}
	var m testapp.Message
	a.Owner(t, http.MethodPost, "/api/v1/inline/"+r.QueryID+"/choose", map[string]any{"chat_id": bf.ID, "result_id": "a1"}, &m)
	if m.Text != "🐱 cats" || m.ViaBot == nil || m.ViaBot.Username != "in_bot" {
		t.Fatalf("chosen result posted %+v", m)
	}
}

func TestGroupPrivacyModeAndMyChatMember(t *testing.T) {
	a := testapp.New(t)
	tok := a.NewBot(t, "Grp", "grp_bot")
	var g testapp.ChatView
	a.Owner(t, http.MethodPost, "/api/v1/chats/group", map[string]any{"title": "Team", "members": []string{"grp_bot"}}, &g)
	if g.Type != "group" || g.ID >= 0 {
		t.Fatalf("group = %+v (Telegram group ids are negative)", g)
	}
	us := updates(t, a, tok, map[string]any{"timeout": 0})
	if len(us) == 0 || us[0].MyChatMember == nil || us[0].MyChatMember.NewChatMember.Status != "member" {
		t.Fatalf("my_chat_member on join: %+v", us)
	}
	next := us[len(us)-1].UpdateID + 1
	a.Say(t, g.ID, "just chatting")
	a.Say(t, g.ID, "/help@grp_bot")
	a.Say(t, g.ID, "hey @grp_bot look")
	var sent testapp.Message
	a.BotOK(t, tok, "sendMessage", map[string]any{"chat_id": g.ID, "text": "I am here"}, &sent)
	var reply testapp.Message
	a.Owner(t, http.MethodPost, "/api/v1/chats/"+strconv.FormatInt(g.ID, 10)+"/messages", map[string]any{"text": "answering you", "reply_to": sent.MessageID}, &reply)
	got := updates(t, a, tok, map[string]any{"offset": next, "timeout": 0})
	var texts []string
	for _, u := range got {
		if u.Message != nil {
			texts = append(texts, u.Message.Text)
		}
	}
	want := []string{"/help@grp_bot", "hey @grp_bot look", "answering you"}
	if strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Fatalf("bot saw %q, want %q (privacy mode)", texts, want)
	}
}

func TestWebhookExcludesGetUpdatesAndOnlyAllowsSafeURLs(t *testing.T) {
	a := testapp.New(t)
	tok := a.NewBot(t, "Hook", "hook_bot")
	if status, r := a.Bot(t, tok, "setWebhook", map[string]any{"url": "http://example.com/hook"}); status != 400 || r.OK {
		t.Fatalf("plain-http public webhook accepted: %d %+v", status, r)
	}
	a.BotOK(t, tok, "setWebhook", map[string]any{"url": "http://127.0.0.1:1/hook", "secret_token": "s3cr3t"}, nil)
	if status, r := a.Bot(t, tok, "getUpdates", map[string]any{"timeout": 0}); status != 409 || r.OK {
		t.Fatalf("getUpdates with a webhook: %d %+v", status, r)
	}
	var info struct {
		URL string `json:"url"`
	}
	a.BotOK(t, tok, "getWebhookInfo", nil, &info)
	if info.URL != "http://127.0.0.1:1/hook" {
		t.Fatalf("webhook info = %+v", info)
	}
	a.BotOK(t, tok, "deleteWebhook", nil, nil)
	a.BotOK(t, tok, "getUpdates", map[string]any{"timeout": 0}, nil)
}

func TestCommandsMenuAndMethodErrors(t *testing.T) {
	a := testapp.New(t)
	tok := a.NewBot(t, "Cmd", "cmd_bot")
	a.BotOK(t, tok, "setMyCommands", map[string]any{"commands": []map[string]string{{"command": "start", "description": "begin"}, {"command": "help", "description": "how"}}}, nil)
	var cmds []map[string]string
	a.BotOK(t, tok, "getMyCommands", nil, &cmds)
	if len(cmds) != 2 || cmds[1]["command"] != "help" {
		t.Fatalf("getMyCommands = %v", cmds)
	}
	if status, _ := a.Bot(t, tok, "setMyCommands", map[string]any{"commands": []map[string]string{{"command": "Bad Command", "description": "x"}}}); status != 400 {
		t.Fatalf("invalid command accepted: %d", status)
	}
	if status, r := a.Bot(t, tok, "sendSticker", nil); status != 404 || r.OK {
		t.Fatalf("unknown method: %d %+v", status, r)
	}
	if status, r := a.Bot(t, tok, "sendMessage", map[string]any{"chat_id": 999999, "text": "x"}); status != 403 || !strings.Contains(r.Description, "initiate") {
		t.Fatalf("a person who never wrote to the bot: %d %s", status, r.Description)
	}
	if status, _ := a.Bot(t, tok, "sendMessage", map[string]any{"chat_id": -42, "text": "x"}); status != 400 {
		t.Fatalf("unknown group: %d", status)
	}
	// Form encoding, as curl -d and many libraries send it.
	status, body := a.Do(t, http.MethodPost, "/bot"+tok+"/getMe", "", nil)
	if status != 200 || !strings.Contains(string(body), `"ok":true`) {
		t.Fatalf("getMe without a body: %d %s", status, body)
	}
}

func TestBotFatherInlineManagementAnswersButtons(t *testing.T) {
	a := testapp.New(t)
	a.NewBot(t, "Mgr", "mgr_bot")
	bf := a.Private(t, "BotFather")
	a.Say(t, bf.ID, "/mybots")
	h := a.History(t, bf.ID)
	list := h[len(h)-1]
	if !strings.Contains(string(list.ReplyMarkup), "@mgr_bot") {
		t.Fatalf("/mybots keyboard = %s", list.ReplyMarkup)
	}
	press := func(msgID int64, data string) map[string]any {
		var ans map[string]any
		a.Owner(t, http.MethodPost, "/api/v1/chats/"+strconv.FormatInt(bf.ID, 10)+"/messages/"+strconv.FormatInt(msgID, 10)+"/callback", map[string]string{"data": data}, &ans)
		return ans
	}
	var data string
	var kb struct {
		InlineKeyboard [][]struct {
			CallbackData string `json:"callback_data"`
		} `json:"inline_keyboard"`
	}
	_ = json.Unmarshal(list.ReplyMarkup, &kb)
	data = kb.InlineKeyboard[0][0].CallbackData
	if ans := press(list.MessageID, data); ans["answered"] != true {
		t.Fatalf("BotFather did not answer the button: %v", ans)
	}
	h = a.History(t, bf.ID)
	if menu := h[len(h)-1]; !strings.Contains(menu.Text, "@mgr_bot") || !strings.Contains(string(menu.ReplyMarkup), "tok:") {
		t.Fatalf("bot menu = %q %s", menu.Text, menu.ReplyMarkup)
	}
}
