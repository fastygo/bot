package grokbot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/fastygo/bot/internal/cabinet"
	"github.com/fastygo/bot/internal/xai"
	"github.com/fastygo/bot/pkg/botapi"
)

// PagesShown is how many pages /pages lists.
const PagesShown = 10

// pageSystem tells Grok the page-contract v2 shape and the registry items it may use.
const pageSystem = `Ты составляешь черновик страницы для конструктора BuildY. Ответь ТОЛЬКО одним JSON-объектом, закрой все скобки:
{"name": "<короткое имя страницы>", "document": {"version": 2, "title": "...", "slug": "...", "locale": "ru", "seo": {}, "blocks": [{"id": "...", "item": "...", "variant": "...", "props": {...}}]}}

Правила page-contract v2:
- version всегда 2; title — заголовок страницы (до 160 символов); slug — латиница в нижнем регистре и дефисы; locale — язык текстов (ru, en).
- В блоке: id уникален на странице (строчная латиница, цифры, дефисы, начинается с буквы), item — блок из списка ниже, variant — необязателен, только из списка вариантов блока, props — только поля этого блока.
- Тексты без HTML, без < и >. Ссылки — относительные (#menu, /contacts), tel:, mailto: или https://.
- variant пиши только если нужен конкретный вариант из списка; не пиши variant: null и не добавляй имена вариантов как props (centered, mediaEnd). Картинки не придумывай: поля image и photos не заполняй.
- Страница короткая: 3–6 блоков, обычно header-simple, hero-simple, 1–3 содержательных блока, cta-simple, footer-simple.
- Пиши на языке описания.

Блоки (поля props; варианты):
- header-simple: brand, brandHref, links [{label, href}], actionLabel, actionHref; inline, linksEnd, centered
- hero-simple: badge, title, description, actionLabel, actionHref, secondaryActionLabel, secondaryActionHref; mediaEnd, mediaStart, mediaTop, mediaBottom
- intro-simple: badge, title, description, actionLabel, actionHref; center, start
- features-simple: title, description, items [{title, description}] (1–8); cols3, cols2, cols4
- services-simple: title, description, items [{title, description, price, href}]; cards3, cards2, rows
- menu-simple: title, description, items [{title, weight, price, description, badge}]; cards3, cards2, rows
- pricing-simple: title, description, plans [{title, price, description, badge, actionLabel, actionHref}] (1–4); cards3, cards2, rows
- steps-simple: title, description, steps [{label, title, description}]; row4, row3, column
- faq-simple: title, description, items [{title, description}] (вопрос и ответ); grid2, list
- testimonials-simple: title, description, quotes [{quote, title, description}]; cols3, cards2
- contacts-simple: title, description, items [{title, description, actionLabel, actionHref}]; cards3, cards2, rows
- hours-simple: title, description, address, phone, phoneHref, items; columns, stack
- cta-simple: badge, title, description, actionLabel, actionHref; center, start, between
- footer-simple: brand, description, links [{label, href}], copyright; brandLinks, linkGrid, centered
- article-simple: title, description, sections; column, twoColumns
- stats-simple: title, description, items; cols4, cols3, cards4`

var reSlugName = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

type pageDraft struct {
	Name     string          `json:"name"`
	Document json.RawMessage `json:"document"`
}

// parseDraft extracts the JSON object from the model's answer. The answer may be wrapped in a code fence or
// prose, and grok-4.7 sometimes drops the final closing braces; those are restored when the braces balance.
func parseDraft(s string) (pageDraft, error) {
	var d pageDraft
	obj, err := extractObject(s)
	if err != nil {
		return d, err
	}
	if err := json.Unmarshal([]byte(obj), &d); err != nil {
		return d, err
	}
	if len(d.Document) == 0 || string(d.Document) == "null" {
		// The model may answer with the bare document.
		var probe map[string]json.RawMessage
		if json.Unmarshal([]byte(obj), &probe) == nil && probe["blocks"] != nil {
			d.Document, d.Name = json.RawMessage(obj), ""
		}
	}
	d.Document = dropNullVariants(d.Document)
	return d, nil
}

// extractObject returns the first balanced {...} in s, closing brackets left open at the end.
func extractObject(s string) (string, error) {
	start := strings.IndexByte(s, '{')
	if start < 0 {
		return "", errors.New("в ответе нет JSON-объекта")
	}
	var stack []byte
	inStr, esc := false, false
	for i := start; i < len(s); i++ {
		c := s[i]
		switch {
		case inStr && esc:
			esc = false
		case inStr && c == '\\':
			esc = true
		case inStr && c == '"':
			inStr = false
		case inStr:
		case c == '"':
			inStr = true
		case c == '{' || c == '[':
			stack = append(stack, c)
		case c == '}' || c == ']':
			if len(stack) == 0 {
				return "", errors.New("лишняя закрывающая скобка")
			}
			stack = stack[:len(stack)-1]
			if len(stack) == 0 {
				return s[start : i+1], nil
			}
		}
	}
	if inStr {
		return "", errors.New("unexpected end of JSON input")
	}
	out := strings.TrimRight(s[start:], " \t\r\n,`")
	for i := len(stack) - 1; i >= 0; i-- {
		if stack[i] == '{' {
			out += "}"
		} else {
			out += "]"
		}
	}
	return out, nil
}

// dropNullVariants removes "variant": null, which the model writes for the default variant.
func dropNullVariants(doc json.RawMessage) json.RawMessage {
	var m map[string]any
	if len(doc) == 0 || json.Unmarshal(doc, &m) != nil {
		return doc
	}
	blocks, _ := m["blocks"].([]any)
	changed := false
	for _, b := range blocks {
		if bm, ok := b.(map[string]any); ok {
			if v, ok := bm["variant"]; ok && v == nil {
				delete(bm, "variant")
				changed = true
			}
		}
	}
	if !changed {
		return doc
	}
	out, err := json.Marshal(m)
	if err != nil {
		return doc
	}
	return out
}

func (b *Bot) cmdPage(ctx context.Context, m *botapi.Message, desc string) {
	chatID := m.Chat.ID
	if b.Cabinet == nil {
		b.send(ctx, chatID, NotConnected, nil, 0)
		return
	}
	desc = strings.TrimSpace(desc)
	if desc == "" || len([]rune(desc)) > 1000 {
		b.send(ctx, chatID, "Опишите страницу: /page лендинг доставки шашлыка на Новый год.", nil, 0)
		return
	}
	if !b.allow(m.From.ID) {
		b.send(ctx, chatID, fmt.Sprintf("Дневной лимит запросов к Grok исчерпан (%d в день). Он обновится завтра — до встречи!", b.DailyLimit), nil, 0)
		return
	}
	_ = b.API.Call(ctx, "sendChatAction", map[string]any{"chat_id": chatID, "action": "typing"}, nil)
	wait := b.send(ctx, chatID, "⏳ Составляю черновик страницы…", nil, 0)
	res, err := b.LLM.Complete(ctx, xai.Request{Model: b.Model, MaxTokens: 16000, Messages: []xai.Message{
		{Role: "system", Content: pageSystem}, {Role: "user", Content: desc}}})
	b.countAsk(err != nil)
	if err != nil {
		b.edit(ctx, chatID, wait, politeError(err), nil)
		return
	}
	draft, perr := parseDraft(res.Content)
	if perr == nil {
		perr = cabinet.ValidatePageDocument(draft.Document)
	}
	if perr != nil {
		b.edit(ctx, chatID, wait, "Grok вернул документ, который не проходит проверку page-contract v2: "+perr.Error()+". Страница не сохранена, попробуйте ещё раз.", nil)
		return
	}
	var doc struct {
		Title  string `json:"title"`
		Slug   string `json:"slug"`
		Blocks []any  `json:"blocks"`
	}
	_ = json.Unmarshal(draft.Document, &doc)
	name := strings.TrimSpace(draft.Name)
	if name == "" || (reSlugName.MatchString(name) && strings.TrimSpace(doc.Title) != "") {
		name = strings.TrimSpace(doc.Title) // the model sometimes puts a slug into name
	}
	if r := []rune(name); len(r) > 120 {
		name = string(r[:120])
	}
	page, err := b.Cabinet.CreatePage(ctx, name, draft.Document)
	if err != nil {
		b.edit(ctx, chatID, wait, pageError(err), nil)
		return
	}
	text := fmt.Sprintf("📄 Страница «%s» сохранена в кабинете.\n• id: %s\n• slug: %s\n• блоков: %d\n• версия: %d\n\nОткрыть конструктор: %s/constructor\nСписок страниц: /pages",
		page.Name, page.ID, doc.Slug, len(doc.Blocks), page.Version, b.Cabinet.BaseURL)
	b.edit(ctx, chatID, wait, text, nil)
}

func pageError(err error) string {
	var ce *cabinet.Error
	if errors.As(err, &ce) && ce.Status >= 400 && ce.Status < 500 {
		switch ce.Status {
		case 403:
			return "Кабинет отказал: токену бота не хватает прав на страницы (нужен scope pages:write). " + short(ce.Message)
		case 422:
			return "Кабинет не принял документ страницы: " + short(ce.Message)
		}
	}
	return cabinetError(err)
}

func short(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	if s == "" {
		return "без подробностей"
	}
	return s
}

func (b *Bot) cmdPages(ctx context.Context, chatID int64) {
	if b.Cabinet == nil {
		b.send(ctx, chatID, NotConnected, nil, 0)
		return
	}
	_, total, err := b.Cabinet.Pages(ctx, 1, 0)
	if err != nil {
		b.send(ctx, chatID, pageError(err), nil, 0)
		return
	}
	if total == 0 {
		b.send(ctx, chatID, "📄 Страниц пока нет. Создайте: /page описание.", nil, 0)
		return
	}
	offset := max(total-PagesShown, 0)
	items, total, err := b.Cabinet.Pages(ctx, PagesShown, offset)
	if err != nil {
		b.send(ctx, chatID, pageError(err), nil, 0)
		return
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "📄 Последние страницы (%d из %d), новые сверху:", len(items), total)
	for i := len(items) - 1; i >= 0; i-- {
		p := items[i]
		title := p.Title
		if title == "" {
			title = p.Name
		}
		fmt.Fprintf(&sb, "\n• %s — %s (%d бл., v%d)", p.Name, p.ID, p.Blocks, p.Version)
		if title != p.Name {
			sb.WriteString(" «" + title + "»")
		}
	}
	sb.WriteString("\n\nКонструктор: " + b.Cabinet.BaseURL + "/constructor")
	b.send(ctx, chatID, sb.String(), nil, 0)
}
