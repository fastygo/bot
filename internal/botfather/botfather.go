// Package botfather is the built-in system bot that creates and manages bots, like Telegram's @BotFather. It runs
// inside the messenger and talks through the same Bot API as every other bot (messenger.BotSession). Its use cases
// (create, list, re-token, edit, delete) are messenger.Service methods, shared with the CLI, HTTP API and MCP.
//
// Conversation state (waiting for a name, a username, a command list...) lives in memory: a restart only forgets
// a half-finished dialog.
package botfather

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/fastygo/bot/internal/messenger"
	"github.com/fastygo/bot/pkg/botapi"
)

// RunHint is shown after a token is issued: how to start a bot server for it. %s is the token placeholder.
var RunHint = "Run it on its own port:\n  bot run --logic grok --port 18141 --token <token>\nor let the server supervise it:\n  bot runner start --name %s --logic grok --port 18141 --token <token>"

// Father is the BotFather system bot.
type Father struct {
	Svc *messenger.Service

	mu    sync.Mutex
	state map[int64]dialog
}

type dialog struct {
	step  string // newbot.name, newbot.username, setname, setdescription, setabouttext, setcommands
	botID int64
	name  string
}

// New returns BotFather on svc.
func New(svc *messenger.Service) *Father {
	return &Father{Svc: svc, state: map[int64]dialog{}}
}

func (f *Father) get(uid int64) dialog {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.state[uid]
}

func (f *Father) set(uid int64, d dialog) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d.step == "" {
		delete(f.state, uid)
		return
	}
	f.state[uid] = d
}

// HandleUpdate implements messenger.SystemBot.
func (f *Father) HandleUpdate(ctx context.Context, api *messenger.BotSession, u botapi.Update) {
	switch {
	case u.Message != nil && u.Message.From != nil && u.Message.Chat.Type == messenger.ChatPrivate:
		f.onMessage(ctx, api, u.Message)
	case u.CallbackQuery != nil:
		f.onCallback(ctx, api, u.CallbackQuery)
	}
}

type out struct {
	api    *messenger.BotSession
	chatID int64
}

func (o out) send(ctx context.Context, text string, markup any) {
	p := map[string]any{"chat_id": o.chatID, "text": text}
	if markup != nil {
		p["reply_markup"] = markup
	}
	raw, _ := json.Marshal(p)
	_, _ = o.api.Call(ctx, "sendMessage", raw)
}

func (o out) edit(ctx context.Context, msgID int64, text string, markup any) {
	p := map[string]any{"chat_id": o.chatID, "message_id": msgID, "text": text}
	if markup != nil {
		p["reply_markup"] = markup
	}
	raw, _ := json.Marshal(p)
	if _, err := o.api.Call(ctx, "editMessageText", raw); err != nil {
		o.send(ctx, text, markup)
	}
}

func btn(text, data string) botapi.InlineKeyboardButton {
	return botapi.InlineKeyboardButton{Text: text, CallbackData: data}
}

func kb(rows ...[]botapi.InlineKeyboardButton) *botapi.InlineKeyboardMarkup {
	return &botapi.InlineKeyboardMarkup{InlineKeyboard: rows}
}

const help = `I can help you create and manage bots on this messenger.

You can control me by sending these commands:

/newbot - create a new bot
/mybots - edit your bots
/token - generate a new token (old one stops working)

Edit bots
/setname - change a bot's name
/setdescription - change bot description
/setabouttext - change bot about info
/setcommands - change the list of commands

/deletebot - delete a bot
/cancel - cancel the current operation`

func (f *Father) onMessage(ctx context.Context, api *messenger.BotSession, m *botapi.Message) {
	uid := m.From.ID
	o := out{api: api, chatID: m.Chat.ID}
	text := strings.TrimSpace(m.Text)
	d := f.get(uid)
	if cmd, _, ok := messenger.Command(m.Text, m.Entities); ok && !(cmd == "empty" && d.step != "") {
		f.set(uid, dialog{})
		switch cmd {
		case "start", "help":
			o.send(ctx, help, nil)
		case "newbot":
			f.set(uid, dialog{step: "newbot.name"})
			o.send(ctx, "Alright, a new bot. How are we going to call it? Please choose a name for your bot.", nil)
		case "mybots":
			f.listBots(ctx, o, uid, 0, "bot")
		case "token", "revoke":
			f.listBots(ctx, o, uid, 0, "tok")
		case "setname":
			f.listBots(ctx, o, uid, 0, "sn")
		case "setdescription":
			f.listBots(ctx, o, uid, 0, "sd")
		case "setabouttext":
			f.listBots(ctx, o, uid, 0, "sa")
		case "setcommands":
			f.listBots(ctx, o, uid, 0, "sc")
		case "deletebot":
			f.listBots(ctx, o, uid, 0, "del")
		case "cancel":
			o.send(ctx, "The command was cancelled. Anything else I can do for you?\n\nSend /help for a list of commands.", nil)
		default:
			o.send(ctx, "Unrecognized command. Say what?\n\nSend /help for a list of commands.", nil)
		}
		return
	}
	switch d.step {
	case "newbot.name":
		if text == "" || len([]rune(text)) > 64 {
			o.send(ctx, "Sorry, the name must be 1-64 characters. Try again.", nil)
			return
		}
		f.set(uid, dialog{step: "newbot.username", name: text})
		o.send(ctx, "Good. Now let's choose a username for your bot. It must end in `bot`. Like this, for example: TetrisBot or tetris_bot.", nil)
	case "newbot.username":
		nb, err := f.Svc.CreateBot(ctx, uid, d.name, text)
		if err != nil {
			o.send(ctx, "Sorry, "+err.Error()+". Try another username.", nil)
			return
		}
		f.set(uid, dialog{})
		o.send(ctx, fmt.Sprintf("Done! Congratulations on your new bot. You will find it at @%s. You can now add a description, about section and commands with /mybots.\n\nUse this token to access the HTTP API:\n%s\nKeep your token secure and store it safely, it can be used by anyone to control your bot. It is stored here only as a hash: I can't show it again, only issue a new one.\n\n%s",
			nb.Bot.Username, nb.Token, fmt.Sprintf(RunHint, strings.ToLower(nb.Bot.Username))),
			kb([]botapi.InlineKeyboardButton{btn("Manage @"+nb.Bot.Username, "bot:"+id(nb.Bot.ID))}))
	case "setname", "setdescription", "setabouttext":
		info, err := f.botByID(ctx, uid, d.botID)
		if err != nil {
			f.set(uid, dialog{})
			o.send(ctx, err.Error(), nil)
			return
		}
		var e messenger.BotEdit
		v := text
		if v == "/empty" {
			v = ""
		}
		switch d.step {
		case "setname":
			e.Name = &v
		case "setdescription":
			e.Description = &v
		default:
			e.About = &v
		}
		if _, err := f.Svc.EditBot(ctx, uid, info.Username, e); err != nil {
			o.send(ctx, "Sorry, "+err.Error()+". Try again or /cancel.", nil)
			return
		}
		f.set(uid, dialog{})
		o.send(ctx, "Success! Bot updated.", kb([]botapi.InlineKeyboardButton{btn("« Back to @"+info.Username, "bot:"+id(info.ID))}))
	case "setcommands":
		info, err := f.botByID(ctx, uid, d.botID)
		if err != nil {
			f.set(uid, dialog{})
			o.send(ctx, err.Error(), nil)
			return
		}
		var cmds []botapi.BotCommand
		if text != "/empty" {
			if cmds, err = messenger.ParseCommandList(m.Text); err != nil {
				o.send(ctx, "Sorry, "+err.Error()+". Try again or /cancel.", nil)
				return
			}
		}
		if _, err := f.Svc.EditBot(ctx, uid, info.Username, messenger.BotEdit{Commands: &cmds}); err != nil {
			o.send(ctx, "Sorry, "+err.Error()+".", nil)
			return
		}
		f.set(uid, dialog{})
		o.send(ctx, "Success! Command list updated. /help", kb([]botapi.InlineKeyboardButton{btn("« Back to @"+info.Username, "bot:"+id(info.ID))}))
	default:
		o.send(ctx, "I don't understand. Send /help for a list of commands.", nil)
	}
}

func id(n int64) string { return strconv.FormatInt(n, 10) }

func (f *Father) botByID(ctx context.Context, uid, botID int64) (messenger.BotInfo, error) {
	bots, err := f.Svc.MyBots(ctx, uid)
	if err != nil {
		return messenger.BotInfo{}, err
	}
	for _, b := range bots {
		if b.ID == botID {
			return b, nil
		}
	}
	return messenger.BotInfo{}, fmt.Errorf("this bot no longer exists")
}

// listBots shows the owner's bots as buttons with the given action prefix; msgID != 0 edits that message.
func (f *Father) listBots(ctx context.Context, o out, uid, msgID int64, action string) {
	bots, err := f.Svc.MyBots(ctx, uid)
	if err != nil || len(bots) == 0 {
		o.send(ctx, "You have currently no bots. Use the /newbot command to create a new bot first.", nil)
		return
	}
	var rows [][]botapi.InlineKeyboardButton
	var row []botapi.InlineKeyboardButton
	for _, b := range bots {
		row = append(row, btn("@"+b.Username, action+":"+id(b.ID)))
		if len(row) == 2 {
			rows, row = append(rows, row), nil
		}
	}
	if row != nil {
		rows = append(rows, row)
	}
	text := "Choose a bot from the list below:"
	if msgID != 0 {
		o.edit(ctx, msgID, text, kb(rows...))
		return
	}
	o.send(ctx, text, kb(rows...))
}

func (f *Father) answer(ctx context.Context, api *messenger.BotSession, q *botapi.CallbackQuery, text string, alert bool) {
	raw, _ := json.Marshal(map[string]any{"callback_query_id": q.ID, "text": text, "show_alert": alert})
	_, _ = api.Call(ctx, "answerCallbackQuery", raw)
}

func (f *Father) onCallback(ctx context.Context, api *messenger.BotSession, q *botapi.CallbackQuery) {
	if q.Message == nil {
		f.answer(ctx, api, q, "", false)
		return
	}
	uid, o, msgID := q.From.ID, out{api: api, chatID: q.Message.Chat.ID}, q.Message.MessageID
	action, arg, _ := strings.Cut(q.Data, ":")
	if action == "list" {
		f.answer(ctx, api, q, "", false)
		f.listBots(ctx, o, uid, msgID, "bot")
		return
	}
	botID, _ := strconv.ParseInt(arg, 10, 64)
	info, err := f.botByID(ctx, uid, botID)
	if err != nil {
		f.answer(ctx, api, q, err.Error(), true)
		return
	}
	at := "@" + info.Username
	back := btn("« Back to "+at, "bot:"+arg)
	switch action {
	case "bot":
		f.answer(ctx, api, q, "", false)
		desc := info.Description
		if desc == "" {
			desc = "—"
		}
		var cmds []string
		for _, c := range info.Commands {
			cmds = append(cmds, "/"+c.Command+" - "+c.Description)
		}
		cmdText := "—"
		if len(cmds) > 0 {
			cmdText = strings.Join(cmds, "\n")
		}
		o.edit(ctx, msgID, fmt.Sprintf("Here it is: %s %s.\n\nDescription: %s\nCommands:\n%s\nPending updates: %d\n\nWhat do you want to do with the bot?", info.Name, at, desc, cmdText, info.Pending),
			kb([]botapi.InlineKeyboardButton{btn("API Token", "tok:"+arg), btn("Edit Bot", "edit:"+arg)},
				[]botapi.InlineKeyboardButton{btn("Edit Commands", "sc:"+arg), btn("Delete Bot", "del:"+arg)},
				[]botapi.InlineKeyboardButton{btn("« Back to Bots List", "list:")}))
	case "tok":
		f.answer(ctx, api, q, "", false)
		o.edit(ctx, msgID, "Tokens are stored only as a hash, so I can't show the current one. Generate a new token for "+at+"? The old token stops working immediately (running bot servers must be restarted with the new one).",
			kb([]botapi.InlineKeyboardButton{btn("Generate new token", "rev:"+arg)}, []botapi.InlineKeyboardButton{back}))
	case "rev":
		nb, err := f.Svc.RegenerateToken(ctx, uid, info.Username)
		if err != nil {
			f.answer(ctx, api, q, err.Error(), true)
			return
		}
		f.answer(ctx, api, q, "Token revoked", false)
		o.edit(ctx, msgID, "The old token was revoked. New token for "+at+":\n"+nb.Token+"\n\nIt is shown only now.", kb([]botapi.InlineKeyboardButton{back}))
	case "edit":
		f.answer(ctx, api, q, "", false)
		o.edit(ctx, msgID, "Edit "+at+" info.",
			kb([]botapi.InlineKeyboardButton{btn("Edit Name", "sn:"+arg), btn("Edit Description", "sd:"+arg)},
				[]botapi.InlineKeyboardButton{btn("Edit About", "sa:"+arg), btn("Edit Commands", "sc:"+arg)},
				[]botapi.InlineKeyboardButton{back}))
	case "sn":
		f.answer(ctx, api, q, "", false)
		f.set(uid, dialog{step: "setname", botID: botID})
		o.send(ctx, "OK. Send me the new name for your bot "+at+".", nil)
	case "sd":
		f.answer(ctx, api, q, "", false)
		f.set(uid, dialog{step: "setdescription", botID: botID})
		o.send(ctx, "OK. Send me the new description for "+at+" (what the bot can do; up to 512 characters). Send /empty to clear it.", nil)
	case "sa":
		f.answer(ctx, api, q, "", false)
		f.set(uid, dialog{step: "setabouttext", botID: botID})
		o.send(ctx, "OK. Send me the new 'About' text for "+at+" (up to 120 characters). Send /empty to clear it.", nil)
	case "sc":
		f.answer(ctx, api, q, "", false)
		f.set(uid, dialog{step: "setcommands", botID: botID})
		o.send(ctx, "OK. Send me a list of commands for "+at+". Please use this format:\n\ncommand1 - Description\ncommand2 - Another description\n\nSend /empty to keep the list empty.", nil)
	case "del":
		f.answer(ctx, api, q, "", false)
		o.edit(ctx, msgID, "You are about to delete your bot "+at+". Is that correct?",
			kb([]botapi.InlineKeyboardButton{btn("Yes, delete the bot", "delyes:"+arg)}, []botapi.InlineKeyboardButton{btn("Nope, nevermind", "bot:"+arg)}))
	case "delyes":
		if err := f.Svc.DeleteBot(ctx, uid, info.Username); err != nil {
			f.answer(ctx, api, q, err.Error(), true)
			return
		}
		f.answer(ctx, api, q, "Deleted", false)
		o.edit(ctx, msgID, "Done! The bot is gone. /help", kb([]botapi.InlineKeyboardButton{btn("« Back to Bots List", "list:")}))
	default:
		f.answer(ctx, api, q, "Unknown button", false)
	}
}
