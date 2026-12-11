package grokbot

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fastygo/bot/internal/cabinet"
	"github.com/fastygo/bot/pkg/botapi"
)

// NotConnected is the answer of every cabinet command without SMARTYCAB_URL / SMARTYCAB_API_TOKEN.
const NotConnected = "Кабинет ещё не подключён. Владельцу: запустите бота с SMARTYCAB_URL и SMARTYCAB_API_TOKEN (API-токен smartycab со scope read,boards:write)."

// TasksPerPage is the /tasks page size.
const TasksPerPage = 5

func cabinetError(err error) string {
	var ce *cabinet.Error
	if errors.As(err, &ce) {
		switch {
		case ce.Status == 401:
			return "Кабинет не принял токен бота. Проверьте SMARTYCAB_API_TOKEN."
		case ce.Status == 403:
			return "Токену бота не хватает прав в кабинете (" + ce.Message + "). Нужен scope read,boards:write."
		case ce.Status == 404:
			return "В кабинете нет такого раздела или записи (" + ce.Message + ")."
		}
		return "Кабинет ответил ошибкой: " + ce.Message
	}
	return "Кабинет сейчас недоступен. Попробуйте позже."
}

func (b *Bot) cmdState(ctx context.Context, chatID int64) {
	if b.Cabinet == nil {
		b.send(ctx, chatID, NotConnected, nil, 0)
		return
	}
	st, err := b.Cabinet.State(ctx)
	if err != nil {
		b.send(ctx, chatID, cabinetError(err), nil, 0)
		return
	}
	b.send(ctx, chatID, FormatState(st), inlineKB([]botapi.InlineKeyboardButton{btn("✅ Задачи", "t:p:0"), btn("🔄 Обновить", "t:s")}), 0)
}

// FormatState renders the cabinet summary: one block per module with its scalar fields.
func FormatState(st cabinet.State) string {
	var sb strings.Builder
	sb.WriteString("📊 Кабинет")
	if t, err := time.Parse(time.RFC3339, st.At); err == nil {
		sb.WriteString(" на " + t.Local().Format("02.01 15:04"))
	}
	sb.WriteString("\n")
	names := make([]string, 0, len(st.Modules))
	for n := range st.Modules {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		sb.WriteString("\n• " + n + ": ")
		fields := st.Modules[n]
		keys := make([]string, 0, len(fields))
		for k := range fields {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var parts []string
		for _, k := range keys {
			switch v := fields[k].(type) {
			case bool:
				parts = append(parts, k+" "+map[bool]string{true: "да", false: "нет"}[v])
			case float64:
				parts = append(parts, k+" "+strconv.FormatFloat(v, 'f', -1, 64))
			case string:
				if v != "" && len(v) < 60 {
					parts = append(parts, k+" "+v)
				}
			case []any:
				parts = append(parts, k+" "+strconv.Itoa(len(v)))
			}
		}
		if len(parts) == 0 {
			parts = []string{"—"}
		}
		sb.WriteString(strings.Join(parts, ", "))
	}
	return sb.String()
}

func (b *Bot) tasksPage(ctx context.Context, offset int) (string, botapi.InlineKeyboardMarkup, error) {
	open := true
	page, err := b.Cabinet.Cards(ctx, cabinet.CardFilter{Open: &open, Limit: TasksPerPage, Offset: offset})
	if err != nil {
		return "", botapi.InlineKeyboardMarkup{}, err
	}
	if page.Total == 0 {
		return "✅ Открытых задач нет. Добавьте: /add текст", inlineKB([]botapi.InlineKeyboardButton{btn("🔄 Обновить", "t:p:0")}), nil
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "✅ Открытые задачи: %d–%d из %d\n", offset+1, offset+len(page.Items), page.Total)
	var rows [][]botapi.InlineKeyboardButton
	for i, c := range page.Items {
		n := offset + i + 1
		line := fmt.Sprintf("\n%d. %s — %s", n, c.Title, c.Column)
		if c.Due != "" {
			line += ", до " + c.Due
		}
		if c.Priority == "high" || c.Priority == "urgent" {
			line += " ❗"
		}
		sb.WriteString(line)
		rows = append(rows, []botapi.InlineKeyboardButton{
			btn(fmt.Sprintf("✔️ Готово %d", n), "t:d:"+strconv.Itoa(offset)+":"+c.ID),
			btn(fmt.Sprintf("▶️ В работу %d", n), "t:w:"+strconv.Itoa(offset)+":"+c.ID),
		})
	}
	var nav []botapi.InlineKeyboardButton
	if offset > 0 {
		nav = append(nav, btn("« Назад", "t:p:"+strconv.Itoa(max(offset-TasksPerPage, 0))))
	}
	nav = append(nav, btn("🔄", "t:p:"+strconv.Itoa(offset)))
	if offset+len(page.Items) < page.Total {
		nav = append(nav, btn("Вперёд »", "t:p:"+strconv.Itoa(offset+TasksPerPage)))
	}
	rows = append(rows, nav)
	return sb.String(), inlineKB(rows...), nil
}

func (b *Bot) cmdTasks(ctx context.Context, chatID, msgID int64, offset int) {
	if b.Cabinet == nil {
		b.send(ctx, chatID, NotConnected, nil, 0)
		return
	}
	text, kb, err := b.tasksPage(ctx, offset)
	if err != nil {
		text, kb = cabinetError(err), botapi.InlineKeyboardMarkup{}
	}
	var markup any
	if len(kb.InlineKeyboard) > 0 {
		markup = kb
	}
	if msgID != 0 {
		b.edit(ctx, chatID, msgID, text, markup)
		return
	}
	b.send(ctx, chatID, text, markup, 0)
}

func (b *Bot) onTaskButton(ctx context.Context, q *botapi.CallbackQuery, cs *chatState, arg string) {
	chatID, msgID := q.Message.Chat.ID, q.Message.MessageID
	if b.Cabinet == nil {
		b.answerCallback(ctx, q.ID, "Кабинет не подключён")
		return
	}
	action, rest, _ := strings.Cut(arg, ":")
	switch action {
	case "p":
		off, _ := strconv.Atoi(rest)
		b.answerCallback(ctx, q.ID, "")
		b.cmdTasks(ctx, chatID, msgID, max(off, 0))
	case "s":
		b.answerCallback(ctx, q.ID, "Обновлено")
		if st, err := b.Cabinet.State(ctx); err == nil {
			b.edit(ctx, chatID, msgID, FormatState(st), inlineKB([]botapi.InlineKeyboardButton{btn("✅ Задачи", "t:p:0"), btn("🔄 Обновить", "t:s")}))
		}
	case "d", "w":
		offStr, id, _ := strings.Cut(rest, ":")
		off, _ := strconv.Atoi(offStr)
		column, done := "done", "Готово ✅"
		if action == "w" {
			column, done = "in progress", "В работе ▶️"
		}
		card, err := b.Cabinet.MoveCard(ctx, id, column)
		if err != nil {
			b.answerCallback(ctx, q.ID, cabinetError(err))
			return
		}
		b.answerCallback(ctx, q.ID, done+": "+card.Title)
		b.cmdTasks(ctx, chatID, msgID, off)
	default:
		b.answerCallback(ctx, q.ID, "")
	}
	_ = cs
}

func (b *Bot) cmdAdd(ctx context.Context, chatID int64, text string) {
	if b.Cabinet == nil {
		b.send(ctx, chatID, NotConnected, nil, 0)
		return
	}
	text = strings.TrimSpace(text)
	if text == "" || len([]rune(text)) > 200 {
		b.send(ctx, chatID, "Текст задачи должен быть от 1 до 200 символов.", nil, 0)
		return
	}
	card, err := b.Cabinet.AddCard(ctx, text)
	if err != nil {
		b.send(ctx, chatID, cabinetError(err), nil, 0)
		return
	}
	b.send(ctx, chatID, "➕ Задача добавлена: «"+card.Title+"» ("+card.Column+").",
		inlineKB([]botapi.InlineKeyboardButton{btn("▶️ В работу", "t:w:0:"+card.ID), btn("✅ Все задачи", "t:p:0")}), 0)
}

func (b *Bot) cmdActivity(ctx context.Context, chatID int64) {
	if b.Cabinet == nil {
		b.send(ctx, chatID, NotConnected, nil, 0)
		return
	}
	items, err := b.Cabinet.Activity(ctx, 10)
	if err != nil {
		b.send(ctx, chatID, cabinetError(err), nil, 0)
		return
	}
	if len(items) == 0 {
		b.send(ctx, chatID, "🕑 Событий пока нет.", nil, 0)
		return
	}
	var sb strings.Builder
	sb.WriteString("🕑 Последние события:\n")
	for _, a := range items {
		at := a.At
		if t, err := time.Parse(time.RFC3339, a.At); err == nil {
			at = t.Local().Format("02.01 15:04")
		}
		summary := a.Summary
		if summary == "" {
			summary = a.Action + " " + a.Entity
		}
		fmt.Fprintf(&sb, "\n• %s — %s (%s)", at, summary, a.Actor.Kind)
	}
	b.send(ctx, chatID, sb.String(), nil, 0)
}

func (b *Bot) cmdVault(ctx context.Context, chatID int64) {
	if b.Cabinet == nil {
		b.send(ctx, chatID, NotConnected, nil, 0)
		return
	}
	v, err := b.Cabinet.Vault(ctx)
	if err != nil {
		b.send(ctx, chatID, cabinetError(err), nil, 0)
		return
	}
	switch {
	case !v.Exists:
		b.send(ctx, chatID, "🔐 Хранилище ещё не создано (smartycab vault init).", nil, 0)
	case v.Locked:
		b.send(ctx, chatID, fmt.Sprintf("🔒 Хранилище заблокировано. Секретов: %d, паролей: %d. Значения я никогда не показываю.", v.Secrets, v.Passwords), nil, 0)
	default:
		b.send(ctx, chatID, fmt.Sprintf("🔓 Хранилище открыто. Секретов: %d, паролей: %d. Значения я никогда не показываю.", v.Secrets, v.Passwords), nil, 0)
	}
}
