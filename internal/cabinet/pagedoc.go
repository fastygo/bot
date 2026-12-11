package cabinet

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

// ValidatePageDocument checks a buildytech/chat page-contract v2 document ({version: 2, title, slug, locale, seo,
// blocks: [{id, item, variant, props}]}) against the structural rules of page-spec-v2 and the shape smartycab checks
// (version 2, unique block ids, items). Props are not judged per item: the constructor's gates do that.
func ValidatePageDocument(raw json.RawMessage) error {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
		return fmt.Errorf("документ не JSON-объект")
	}
	for k := range doc {
		switch k {
		case "version", "id", "slug", "status", "title", "locale", "seo", "createdAt", "updatedAt", "blocks":
		default:
			return fmt.Errorf("лишнее поле %q", k)
		}
	}
	if v, _ := doc["version"].(float64); v != 2 {
		return fmt.Errorf("version должен быть 2")
	}
	for _, f := range []string{"title", "slug", "locale"} {
		s, ok := doc[f].(string)
		if !ok || strings.TrimSpace(s) == "" {
			return fmt.Errorf("%s обязателен", f)
		}
	}
	title := doc["title"].(string)
	if utf8.RuneCountInString(title) > 160 || !safeText(title) {
		return fmt.Errorf("title: до 160 символов обычного текста")
	}
	if slug := doc["slug"].(string); len(slug) > 48 || !reSlug.MatchString(slug) {
		return fmt.Errorf("slug: латиница в нижнем регистре и дефисы, до 48 символов")
	}
	if loc := doc["locale"].(string); len(loc) > 16 || !reLocale.MatchString(loc) {
		return fmt.Errorf("locale: код языка, например ru")
	}
	if seo, ok := doc["seo"]; ok {
		if _, ok := seo.(map[string]any); !ok {
			return fmt.Errorf("seo должен быть объектом")
		}
	}
	if id, ok := doc["id"]; ok {
		if s, _ := id.(string); !reID.MatchString(s) {
			return fmt.Errorf("id страницы: %s", idRule)
		}
	}
	if st, ok := doc["status"]; ok {
		s, _ := st.(string)
		switch s {
		case "draft", "pending", "scheduled", "published", "archived", "trashed":
		default:
			return fmt.Errorf("status: неизвестное значение")
		}
	}
	blocks, ok := doc["blocks"].([]any)
	if !ok {
		return fmt.Errorf("blocks должен быть массивом")
	}
	if len(blocks) == 0 || len(blocks) > 64 {
		return fmt.Errorf("blocks: от 1 до 64 блоков")
	}
	ids := map[string]bool{}
	for i, b := range blocks {
		m, ok := b.(map[string]any)
		if !ok {
			return fmt.Errorf("blocks[%d] должен быть объектом", i)
		}
		for k := range m {
			switch k {
			case "id", "item", "variant", "props":
			default:
				return fmt.Errorf("blocks[%d]: лишнее поле %q", i, k)
			}
		}
		id, _ := m["id"].(string)
		if !reID.MatchString(id) {
			return fmt.Errorf("blocks[%d].id: %s", i, idRule)
		}
		if ids[id] {
			return fmt.Errorf("blocks[%d].id %q повторяется", i, id)
		}
		ids[id] = true
		item, _ := m["item"].(string)
		if len(item) > 80 || !reItem.MatchString(item) {
			return fmt.Errorf("blocks[%d].item: имя блока реестра, например hero-simple", i)
		}
		if v, ok := m["variant"]; ok {
			s, _ := v.(string)
			if len(s) > 40 || !reVariant.MatchString(s) {
				return fmt.Errorf("blocks[%d].variant: имя варианта", i)
			}
		}
		if p, ok := m["props"]; ok {
			pm, ok := p.(map[string]any)
			if !ok {
				return fmt.Errorf("blocks[%d].props должен быть объектом", i)
			}
			if err := checkProps(pm, 1); err != nil {
				return fmt.Errorf("blocks[%d].props: %w", i, err)
			}
		}
	}
	return nil
}

const idRule = "строчная латиница, цифры и дефисы, начинается с буквы, до 63 символов"

var (
	reID      = regexp.MustCompile(`^[a-z][a-z0-9-]{0,62}$`)
	reItem    = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	reVariant = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]*$`)
	reSlug    = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	reLocale  = regexp.MustCompile(`^[a-z]{2,3}(?:-[A-Za-z0-9]{2,8})*$`)
	rePropKey = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,47}$`)
	reScheme  = regexp.MustCompile(`^\s*[A-Za-z][A-Za-z0-9+.\-]*://`)
)

func safeText(s string) bool {
	for _, r := range s {
		if r == '<' || r == '>' || (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || (r >= 0x7f && r <= 0x9f && r != 0x85) {
			return false
		}
	}
	t := strings.TrimLeft(s, "\x00\t\n\v\f\r ")
	lt := strings.ToLower(t)
	if strings.HasPrefix(lt, "tel:") || strings.HasPrefix(lt, "mailto:") {
		return true
	}
	l := strings.ToLower(strings.Map(func(r rune) rune {
		if r <= 0x20 {
			return -1
		}
		return r
	}, t))
	for _, bad := range []string{"javascript:", "data:", "vbscript:", "file:"} {
		if strings.HasPrefix(l, bad) {
			return false
		}
	}
	if reScheme.MatchString(t) && !strings.HasPrefix(strings.ToLower(t), "http://") && !strings.HasPrefix(strings.ToLower(t), "https://") {
		return false
	}
	return utf8.RuneCountInString(s) <= 2000
}

func checkProps(v any, depth int) error {
	if depth > 8 {
		return fmt.Errorf("слишком глубокая вложенность")
	}
	switch x := v.(type) {
	case string:
		if !safeText(x) {
			return fmt.Errorf("текст содержит < >, управляющие символы или опасную ссылку")
		}
	case map[string]any:
		if len(x) > 64 {
			return fmt.Errorf("больше 64 ключей")
		}
		for k, e := range x {
			if !rePropKey.MatchString(k) {
				return fmt.Errorf("недопустимый ключ %q", k)
			}
			if err := checkProps(e, depth+1); err != nil {
				return err
			}
		}
	case []any:
		if len(x) > 24 {
			return fmt.Errorf("больше 24 элементов списка")
		}
		for _, e := range x {
			if err := checkProps(e, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}
