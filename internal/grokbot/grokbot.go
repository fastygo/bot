// Package grokbot is the first bot: Grok (xAI grok-4.7) in private chats and groups, with per-chat context,
// commands, inline and reply keyboards, inline mode, streaming by editMessageText, daily limits, and the owner's
// smartycab cabinet (state, tasks, activity, vault status) as commands and as read-only tools for the model.
// Plain Go: it talks to the messenger through the Bot API (API) and to xAI through LLM.
package grokbot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/fastygo/bot/internal/cabinet"
	"github.com/fastygo/bot/internal/xai"
	"github.com/fastygo/bot/pkg/botapi"
)

// API is the Bot API (botclient.Client).
type API interface {
	Call(ctx context.Context, method string, params, out any) error
}

// LLM is the model (xai.Client).
type LLM interface {
	Stream(ctx context.Context, req xai.Request, onDelta func(string)) (xai.Result, error)
	Complete(ctx context.Context, req xai.Request) (xai.Result, error)
}

// Reply keyboard buttons (quick actions).
const (
	BtnState   = "📊 Состояние"
	BtnTasks   = "✅ Задачи"
	BtnNewTask = "➕ Новая задача"
	BtnGrok    = "🤖 Grok"
	BtnReset   = "🧹 Новый диалог"
)

// Commands is the bot's command menu (setMyCommands).
var Commands = []botapi.BotCommand{
	{Command: "start", Description: "начать"},
	{Command: "help", Description: "что я умею"},
	{Command: "new", Description: "новый диалог (сбросить контекст)"},
	{Command: "model", Description: "выбрать модель Grok"},
	{Command: "state", Description: "состояние кабинета"},
	{Command: "tasks", Description: "задачи с досок"},
	{Command: "add", Description: "добавить задачу: /add текст"},
	{Command: "activity", Description: "последние события кабинета"},
	{Command: "vault", Description: "статус хранилища ключей"},
	{Command: "page", Description: "черновик страницы: /page описание"},
	{Command: "pages", Description: "последние страницы кабинета"},
}

// Bot is the Grok bot.
type Bot struct {
	API        API
	LLM        LLM
	Cabinet    *cabinet.Client // nil: not connected
	Me         botapi.User
	Model      string
	Models     []string
	DailyLimit int
	MaxHistory int
	EditEvery  time.Duration
	Now        func() time.Time
	Log        *slog.Logger

	mu     sync.Mutex
	chats  map[int64]*chatState
	usage  map[int64]usage
	asked  int
	errors int
}

type chatState struct {
	mu          sync.Mutex
	history     []xai.Message
	model       string
	awaitingAdd bool
}

type usage struct {
	day string
	n   int
}

// New returns a bot with defaults: grok-4.7, 200 requests per person per day, 20 remembered turns.
func New(api API, llm LLM, me botapi.User) *Bot {
	return &Bot{API: api, LLM: llm, Me: me, Model: "grok-4.7", Models: []string{"grok-4.7", "grok-4.20-0309-non-reasoning", "grok-4.20-0309-reasoning"},
		DailyLimit: 200, MaxHistory: 20, EditEvery: 700 * time.Millisecond, Now: time.Now, Log: slog.Default(),
		chats: map[int64]*chatState{}, usage: map[int64]usage{}}
}

// Status is shown on the bot server's /healthz.
func (b *Bot) Status() map[string]any {
	b.mu.Lock()
	defer b.mu.Unlock()
	return map[string]any{"model": b.Model, "chats": len(b.chats), "llm_requests": b.asked, "llm_errors": b.errors, "cabinet": b.Cabinet != nil}
}

func (b *Bot) chat(id int64) *chatState {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.chats[id]
	if c == nil {
		c = &chatState{model: b.Model}
		b.chats[id] = c
	}
	return c
}

// allow counts one model request for a person; false when the daily limit is reached.
func (b *Bot) allow(userID int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	day := b.Now().Format("2006-01-02")
	u := b.usage[userID]
	if u.day != day {
		u = usage{day: day}
	}
	if b.DailyLimit > 0 && u.n >= b.DailyLimit {
		return false
	}
	u.n++
	b.usage[userID] = u
	return true
}

// Setup publishes the command menu.
func (b *Bot) Setup(ctx context.Context) error {
	return b.API.Call(ctx, "setMyCommands", map[string]any{"commands": Commands}, nil)
}

// Handle handles one update.
func (b *Bot) Handle(ctx context.Context, u botapi.Update) {
	switch {
	case u.Message != nil:
		b.onMessage(ctx, u.Message)
	case u.CallbackQuery != nil:
		b.onCallback(ctx, u.CallbackQuery)
	case u.InlineQuery != nil:
		b.onInline(ctx, u.InlineQuery)
	case u.MyChatMember != nil:
		if u.MyChatMember.NewChatMember.Status == botapi.ChatMemberStatusMember {
			b.send(ctx, u.MyChatMember.Chat.ID, "Привет! Я Grok. В группе отвечаю, когда меня упоминают (@"+b.Me.Username+") или отвечают на мои сообщения. /help", nil, 0)
		}
	}
}

// ---- Bot API helpers -------------------------------------------------------------------------------------------

func (b *Bot) send(ctx context.Context, chatID int64, text string, markup any, replyTo int64) int64 {
	p := map[string]any{"chat_id": chatID, "text": clip(text)}
	if markup != nil {
		p["reply_markup"] = markup
	}
	if replyTo != 0 {
		p["reply_parameters"] = map[string]any{"message_id": replyTo, "allow_sending_without_reply": true}
	}
	var m botapi.Message
	if err := b.API.Call(ctx, "sendMessage", p, &m); err != nil {
		b.Log.Warn("sendMessage failed", "error", err.Error())
		return 0
	}
	return m.MessageID
}

func (b *Bot) edit(ctx context.Context, chatID, msgID int64, text string, markup any) {
	p := map[string]any{"chat_id": chatID, "message_id": msgID, "text": clip(text)}
	if markup != nil {
		p["reply_markup"] = markup
	}
	if err := b.API.Call(ctx, "editMessageText", p, nil); err != nil && !strings.Contains(err.Error(), "not modified") {
		b.Log.Warn("editMessageText failed", "error", err.Error())
	}
}

func (b *Bot) answerCallback(ctx context.Context, id, text string) {
	_ = b.API.Call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": text}, nil)
}

func clip(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "…"
	}
	if r := []rune(s); len(r) > 4000 {
		return string(r[:4000]) + "…"
	}
	return s
}

func btn(text, data string) botapi.InlineKeyboardButton {
	return botapi.InlineKeyboardButton{Text: text, CallbackData: data}
}

func inlineKB(rows ...[]botapi.InlineKeyboardButton) botapi.InlineKeyboardMarkup {
	return botapi.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// AnswerKeyboard goes under every Grok answer.
func AnswerKeyboard() botapi.InlineKeyboardMarkup {
	return inlineKB([]botapi.InlineKeyboardButton{btn("🔄 Ещё раз", "g:r"), btn("✂️ Короче", "g:s"), btn("➡️ Продолжить", "g:c")})
}

// QuickKeyboard is the reply keyboard with quick actions.
func QuickKeyboard() botapi.ReplyKeyboardMarkup {
	k := func(t string) botapi.KeyboardButton { return botapi.KeyboardButton{Text: t} }
	return botapi.ReplyKeyboardMarkup{
		Keyboard:       [][]botapi.KeyboardButton{{k(BtnState), k(BtnTasks)}, {k(BtnNewTask), k(BtnGrok)}, {k(BtnReset)}},
		ResizeKeyboard: true, IsPersistent: true, InputFieldPlaceholder: "Спросите Grok…",
	}
}

// ---- messages --------------------------------------------------------------------------------------------------

// command returns the command name when the message starts with /cmd or /cmd@thisbot.
func (b *Bot) command(m *botapi.Message) (string, string, bool) {
	if len(m.Entities) == 0 || m.Entities[0].Type != "bot_command" || m.Entities[0].Offset != 0 {
		return "", "", false
	}
	u := utf16.Encode([]rune(m.Text))
	e := m.Entities[0]
	if e.Length > len(u) {
		return "", "", false
	}
	cmd := strings.TrimPrefix(string(utf16.Decode(u[:e.Length])), "/")
	name, target, _ := strings.Cut(cmd, "@")
	if target != "" && !strings.EqualFold(target, b.Me.Username) {
		return "", "", false
	}
	return strings.ToLower(name), strings.TrimSpace(string(utf16.Decode(u[e.Length:]))), true
}

const help = `Я Grok (xAI) в вашем мессенджере.

• Просто напишите вопрос — отвечу и запомню контекст чата.
• Кнопки под ответом: 🔄 ещё раз, ✂️ короче, ➡️ продолжить.
• /new — новый диалог, /model — выбрать модель.
• Инлайн-режим: в любом чате наберите @%s вопрос.
• В группах отвечаю на упоминание или на ответ мне.

Кабинет smartycab:
/state — состояние, /tasks — задачи с кнопками,
/add текст — новая задача, /activity — события, /vault — статус хранилища,
/page описание — черновик страницы в конструктор, /pages — последние страницы.
Можно спросить «разбери мои задачи на сегодня» — я посмотрю кабинет сам.`

func (b *Bot) onMessage(ctx context.Context, m *botapi.Message) {
	if m.From == nil || m.From.IsBot || m.Text == "" {
		return
	}
	chatID := m.Chat.ID
	group := m.Chat.Type != botapi.ChatTypePrivate
	cs := b.chat(chatID)
	if name, arg, ok := b.command(m); ok {
		b.onCommand(ctx, m, name, arg)
		return
	}
	text := strings.TrimSpace(m.Text)
	mention := "@" + strings.ToLower(b.Me.Username)
	addressed := !group || strings.Contains(strings.ToLower(text), mention) ||
		(m.ReplyToMessage != nil && m.ReplyToMessage.From != nil && m.ReplyToMessage.From.ID == b.Me.ID)
	switch text {
	case BtnState:
		b.cmdState(ctx, chatID)
		return
	case BtnTasks:
		b.cmdTasks(ctx, chatID, 0, 0)
		return
	case BtnNewTask:
		cs.mu.Lock()
		cs.awaitingAdd = true
		cs.mu.Unlock()
		b.send(ctx, chatID, "Напишите текст новой задачи одним сообщением.", nil, m.MessageID)
		return
	case BtnGrok:
		b.send(ctx, chatID, "Спрашивайте что угодно — я на связи. Модель: "+cs.model, nil, 0)
		return
	case BtnReset:
		b.reset(cs)
		b.send(ctx, chatID, "🧹 Контекст очищен. Начнём заново.", nil, 0)
		return
	}
	cs.mu.Lock()
	awaiting := cs.awaitingAdd
	cs.awaitingAdd = false
	cs.mu.Unlock()
	if awaiting {
		b.cmdAdd(ctx, chatID, text)
		return
	}
	if !addressed {
		return
	}
	text = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(text, "@"+b.Me.Username, ""), mention, ""))
	if text == "" {
		b.send(ctx, chatID, "Да? Спросите что-нибудь.", nil, m.MessageID)
		return
	}
	if group {
		text = displayName(m.From) + ": " + text
	}
	b.ask(ctx, m.From.ID, chatID, cs, xai.Message{Role: "user", Content: text}, 0, m.MessageID)
}

func displayName(u *botapi.User) string {
	n := strings.TrimSpace(u.FirstName + " " + u.LastName)
	if n == "" {
		n = u.Username
	}
	return n
}

func (b *Bot) reset(cs *chatState) {
	cs.mu.Lock()
	cs.history, cs.awaitingAdd = nil, false
	cs.mu.Unlock()
}

func (b *Bot) onCommand(ctx context.Context, m *botapi.Message, name, arg string) {
	chatID := m.Chat.ID
	cs := b.chat(chatID)
	switch name {
	case "start":
		b.send(ctx, chatID, "Привет, "+displayName(m.From)+"! Я Grok ("+cs.model+"). Спросите что угодно или нажмите кнопку ниже.\n\n/help — что я умею.", QuickKeyboard(), 0)
	case "help":
		b.send(ctx, chatID, fmt.Sprintf(help, b.Me.Username), nil, 0)
	case "new":
		b.reset(cs)
		b.send(ctx, chatID, "🧹 Новый диалог. Контекст очищен.", nil, 0)
	case "model":
		var rows [][]botapi.InlineKeyboardButton
		for _, mdl := range b.Models {
			label := mdl
			if mdl == cs.model {
				label = "✓ " + mdl
			}
			rows = append(rows, []botapi.InlineKeyboardButton{btn(label, "m:"+mdl)})
		}
		b.send(ctx, chatID, "Текущая модель: "+cs.model+". Выберите другую:", inlineKB(rows...), 0)
	case "state":
		b.cmdState(ctx, chatID)
	case "tasks":
		b.cmdTasks(ctx, chatID, 0, 0)
	case "add":
		if arg == "" {
			cs.mu.Lock()
			cs.awaitingAdd = true
			cs.mu.Unlock()
			b.send(ctx, chatID, "Напишите текст новой задачи одним сообщением (или /add текст).", nil, m.MessageID)
			return
		}
		b.cmdAdd(ctx, chatID, arg)
	case "activity":
		b.cmdActivity(ctx, chatID)
	case "vault":
		b.cmdVault(ctx, chatID)
	case "page":
		b.cmdPage(ctx, m, arg)
	case "pages":
		b.cmdPages(ctx, chatID)
	default:
		b.send(ctx, chatID, "Не знаю такой команды. /help", nil, 0)
	}
}

// ---- Grok ------------------------------------------------------------------------------------------------------

func (b *Bot) system() xai.Message {
	s := "Ты Grok, ассистент в личном мессенджере владельца (fastygo bot, похож на Telegram). Отвечай на языке пользователя, " +
		"по делу и без лишней воды. Форматируй простым текстом: короткие абзацы и списки с «•», без таблиц и без markdown-заголовков. " +
		"Сегодня " + b.Now().Format("2006-01-02 (Monday)") + "."
	if b.Cabinet != nil {
		s += " У тебя есть инструменты только для чтения кабинета smartycab владельца (состояние, задачи с досок, события). " +
			"Когда спрашивают о задачах, делах, планах, состоянии кабинета — сначала вызови инструменты, потом отвечай по данным. " +
			"Никогда не выдумывай задачи."
	}
	return xai.Message{Role: "system", Content: s}
}

func (b *Bot) countAsk(failed bool) {
	b.mu.Lock()
	b.asked++
	if failed {
		b.errors++
	}
	b.mu.Unlock()
}

// ask runs one turn: msg is appended to the chat's history (unless empty: regenerate), the answer streams into
// editMsg (0: a new message replying to replyTo).
func (b *Bot) ask(ctx context.Context, userID, chatID int64, cs *chatState, msg xai.Message, editMsg, replyTo int64) {
	if !b.allow(userID) {
		b.send(ctx, chatID, fmt.Sprintf("Дневной лимит запросов к Grok исчерпан (%d в день). Он обновится завтра — до встречи!", b.DailyLimit), nil, replyTo)
		return
	}
	cs.mu.Lock()
	defer cs.mu.Unlock()
	_ = b.API.Call(ctx, "sendChatAction", map[string]any{"chat_id": chatID, "action": "typing"}, nil)
	msgID := editMsg
	if msgID == 0 {
		msgID = b.send(ctx, chatID, "⏳ Думаю…", nil, replyTo)
		if msgID == 0 {
			return
		}
	} else {
		b.edit(ctx, chatID, msgID, "⏳ Думаю заново…", nil)
	}
	if msg.Content != "" {
		cs.history = append(cs.history, msg)
	}
	conv := append([]xai.Message{b.system()}, cs.history...)
	var tools []xai.Tool
	if b.Cabinet != nil {
		tools = cabinetTools()
	}
	var last time.Time
	var shown string
	onDelta := func(text string) {
		if time.Since(last) < b.EditEvery || text == shown {
			return
		}
		last, shown = time.Now(), text
		b.edit(ctx, chatID, msgID, text+" ▍", nil)
	}
	var answer string
	for round := 0; ; round++ {
		res, err := b.LLM.Stream(ctx, xai.Request{Model: cs.model, Messages: conv, Tools: tools}, onDelta)
		if err != nil {
			b.countAsk(true)
			b.Log.Warn("grok request failed", "error", err.Error())
			b.edit(ctx, chatID, msgID, politeError(err), inlineKB([]botapi.InlineKeyboardButton{btn("🔄 Попробовать ещё раз", "g:r")}))
			return
		}
		if len(res.ToolCalls) == 0 || round >= 3 {
			answer = res.Content
			break
		}
		b.edit(ctx, chatID, msgID, "🔎 Смотрю кабинет…", nil)
		conv = append(conv, xai.Message{Role: "assistant", Content: res.Content, ToolCalls: res.ToolCalls})
		for _, tc := range res.ToolCalls {
			conv = append(conv, xai.Message{Role: "tool", ToolCallID: tc.ID, Content: b.runTool(ctx, tc)})
		}
	}
	b.countAsk(false)
	if strings.TrimSpace(answer) == "" {
		answer = "Пустой ответ. Попробуйте переформулировать вопрос."
	}
	cs.history = append(cs.history, xai.Message{Role: "assistant", Content: answer})
	if n := b.MaxHistory * 2; len(cs.history) > n {
		cs.history = cs.history[len(cs.history)-n:]
	}
	b.edit(ctx, chatID, msgID, answer, AnswerKeyboard())
}

func politeError(err error) string {
	var ae *xai.APIError
	switch {
	case errors.Is(err, xai.ErrNoKey):
		return "😔 Grok не настроен: у бота нет ключа xAI. Владельцу: задайте XAI_API_KEY и перезапустите бота."
	case errors.As(err, &ae) && ae.Status == 429:
		return "😔 Grok сейчас перегружен (лимит запросов xAI). Попробуйте через минуту."
	case errors.As(err, &ae) && (ae.Status == 401 || ae.Status == 403):
		return "😔 xAI отклонил ключ бота. Владельцу: проверьте XAI_API_KEY."
	}
	return "😔 Не получилось получить ответ от Grok. Попробуйте ещё раз чуть позже."
}

func (b *Bot) onCallback(ctx context.Context, q *botapi.CallbackQuery) {
	if q.Message == nil {
		b.answerCallback(ctx, q.ID, "")
		return
	}
	chatID, msgID := q.Message.Chat.ID, q.Message.MessageID
	cs := b.chat(chatID)
	kind, arg, _ := strings.Cut(q.Data, ":")
	switch kind {
	case "g":
		switch arg {
		case "r":
			b.answerCallback(ctx, q.ID, "Генерирую заново")
			cs.mu.Lock()
			if n := len(cs.history); n > 0 && cs.history[n-1].Role == "assistant" {
				cs.history = cs.history[:n-1]
			}
			empty := len(cs.history) == 0
			cs.mu.Unlock()
			if empty {
				b.edit(ctx, chatID, msgID, "Контекст пуст — задайте вопрос заново.", nil)
				return
			}
			b.ask(ctx, q.From.ID, chatID, cs, xai.Message{}, msgID, 0)
		case "s":
			b.answerCallback(ctx, q.ID, "Сокращаю")
			b.ask(ctx, q.From.ID, chatID, cs, xai.Message{Role: "user", Content: "Сформулируй свой предыдущий ответ короче: 2–3 предложения."}, 0, msgID)
		case "c":
			b.answerCallback(ctx, q.ID, "Продолжаю")
			b.ask(ctx, q.From.ID, chatID, cs, xai.Message{Role: "user", Content: "Продолжи свой предыдущий ответ с того места, где остановился."}, 0, msgID)
		default:
			b.answerCallback(ctx, q.ID, "")
		}
	case "m":
		ok := false
		for _, mdl := range b.Models {
			ok = ok || mdl == arg
		}
		if !ok {
			b.answerCallback(ctx, q.ID, "Неизвестная модель")
			return
		}
		cs.mu.Lock()
		cs.model = arg
		cs.mu.Unlock()
		b.answerCallback(ctx, q.ID, "Модель: "+arg)
		b.edit(ctx, chatID, msgID, "Модель для этого чата: "+arg, nil)
	case "t":
		b.onTaskButton(ctx, q, cs, arg)
	default:
		b.answerCallback(ctx, q.ID, "")
	}
}

func (b *Bot) onInline(ctx context.Context, q *botapi.InlineQuery) {
	query := strings.TrimSpace(q.Query)
	article := func(id, title, desc, text string) map[string]any {
		return map[string]any{"type": "article", "id": id, "title": title, "description": desc,
			"input_message_content": map[string]any{"message_text": clip(text)}}
	}
	answer := func(results ...map[string]any) {
		_ = b.API.Call(ctx, "answerInlineQuery", map[string]any{"inline_query_id": q.ID, "results": results, "cache_time": 0}, nil)
	}
	if query == "" {
		answer(article("help", "Спросите Grok", "Наберите вопрос после @"+b.Me.Username, "Спросите меня: @"+b.Me.Username+" ваш вопрос"))
		return
	}
	if !b.allow(q.From.ID) {
		answer(article("limit", "Дневной лимит исчерпан", "Попробуйте завтра", "Дневной лимит запросов к Grok исчерпан."))
		return
	}
	ictx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	res, err := b.LLM.Complete(ictx, xai.Request{Model: b.Model, MaxTokens: 600, Messages: []xai.Message{
		b.system(), {Role: "user", Content: "Ответь кратко (до 5 предложений): " + query},
	}})
	b.countAsk(err != nil)
	if err != nil {
		b.Log.Warn("inline grok failed", "error", err.Error())
		answer(article("err", "Grok недоступен", "Попробуйте позже", politeError(err)))
		return
	}
	desc := []rune(strings.ReplaceAll(res.Content, "\n", " "))
	if len(desc) > 100 {
		desc = append(desc[:100], '…')
	}
	answer(
		article("answer", "Ответ Grok", string(desc), "❓ "+query+"\n\n🤖 "+res.Content),
		article("question", "Отправить только вопрос", query, "❓ "+query),
	)
}

// ---- tools -----------------------------------------------------------------------------------------------------

func cabinetTools() []xai.Tool {
	obj := func(props map[string]any) map[string]any {
		return map[string]any{"type": "object", "properties": props}
	}
	return []xai.Tool{
		{Type: "function", Function: xai.ToolFunction{Name: "cabinet_state", Description: "Сводка кабинета smartycab: модули, счётчики, просроченные карточки, хранилище (без значений секретов).", Parameters: obj(map[string]any{})}},
		{Type: "function", Function: xai.ToolFunction{Name: "list_cards", Description: "Карточки (задачи) с канбан-досок кабинета.", Parameters: obj(map[string]any{
			"open":    map[string]any{"type": "boolean", "description": "true — только незавершённые"},
			"overdue": map[string]any{"type": "boolean", "description": "только просроченные"},
			"column":  map[string]any{"type": "string", "description": "имя колонки, например 'In progress'"},
			"q":       map[string]any{"type": "string", "description": "поиск по тексту"},
		})}},
		{Type: "function", Function: xai.ToolFunction{Name: "recent_activity", Description: "Последние события кабинета (кто что изменил).", Parameters: obj(map[string]any{
			"limit": map[string]any{"type": "integer", "description": "сколько событий, до 50"},
		})}},
	}
}

func (b *Bot) runTool(ctx context.Context, tc xai.ToolCall) string {
	var args struct {
		Open    *bool  `json:"open"`
		Overdue bool   `json:"overdue"`
		Column  string `json:"column"`
		Q       string `json:"q"`
		Limit   int    `json:"limit"`
	}
	_ = json.Unmarshal([]byte(tc.Function.Arguments), &args)
	var v any
	var err error
	switch tc.Function.Name {
	case "cabinet_state":
		v, err = b.Cabinet.State(ctx)
	case "list_cards":
		v, err = b.Cabinet.Cards(ctx, cabinet.CardFilter{Open: args.Open, Overdue: args.Overdue, Column: args.Column, Q: args.Q, Limit: 50})
	case "recent_activity":
		n := args.Limit
		if n <= 0 || n > 50 {
			n = 20
		}
		v, err = b.Cabinet.Activity(ctx, n)
	default:
		err = fmt.Errorf("unknown tool")
	}
	if err != nil {
		return `{"error":"` + strings.ReplaceAll(err.Error(), `"`, `'`) + `"}`
	}
	raw, _ := json.Marshal(v)
	if len(raw) > 30000 {
		raw = raw[:30000]
	}
	return string(raw)
}
