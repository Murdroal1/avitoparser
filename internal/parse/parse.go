// Package parse извлекает объявления из JSON-ответа Avito.
//
// Формат внутреннего API Avito меняется, поэтому парсер не привязан
// к схеме: он рекурсивно ищет объекты, похожие на объявление
// (есть заголовок, идентификатор и цена).
package parse

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"goprowatch/internal/model"
)

// Listings разбирает тело ответа и возвращает найденные объявления.
func Listings(body []byte, baseURL string) ([]model.Listing, error) {
	payload := extractJSON(body)

	var root any
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return nil, err
	}

	var out []model.Listing
	seen := map[string]bool{}

	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if l, ok := asListing(x, baseURL); ok && !seen[l.ID] {
				seen[l.ID] = true
				out = append(out, l)
			}
			for _, vv := range x {
				walk(vv)
			}
		case []any:
			for _, vv := range x {
				walk(vv)
			}
		}
	}
	walk(root)
	return out, nil
}

// extractJSON принимает как чистый JSON, так и JSON, вложенный в HTML.
func extractJSON(body []byte) []byte {
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
		return trimmed
	}
	start := bytes.IndexByte(trimmed, '{')
	end := bytes.LastIndexByte(trimmed, '}')
	if start >= 0 && end > start {
		return trimmed[start : end+1]
	}
	return trimmed
}

func asListing(m map[string]any, base string) (model.Listing, bool) {
	title := firstString(m, "title")
	if title == "" {
		return model.Listing{}, false
	}
	id := firstString(m, "id", "itemId", "item_id")
	if id == "" {
		return model.Listing{}, false
	}
	price := priceOf(m)
	if price <= 0 {
		return model.Listing{}, false
	}

	u := firstString(m, "urlPath", "url", "uri")
	if strings.HasPrefix(u, "/") {
		u = base + u
	}

	return model.Listing{
		ID:       id,
		Title:    title,
		Desc:     firstString(m, "description", "desc"),
		Price:    price,
		URL:      u,
		Seller:   firstString(m, "sellerName", "seller", "owner_name"),
		Location: firstString(m, "location", "locationName", "address"),
	}, true
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok {
			if s, ok := scalar(v); ok {
				return s
			}
		}
	}
	return ""
}

func scalar(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		s := strings.TrimSpace(x)
		return s, s != ""
	case json.Number:
		return x.String(), true
	case float64:
		return strconv.FormatInt(int64(x), 10), true
	}
	return "", false
}

func priceOf(m map[string]any) int {
	if v, ok := m["priceDetailed"]; ok {
		if pm, ok := v.(map[string]any); ok {
			if p := toInt(pm["value"]); p > 0 {
				return p
			}
		}
	}
	for _, k := range []string{"price", "priceValue", "price_value"} {
		v, ok := m[k]
		if !ok {
			continue
		}
		if p := toInt(v); p > 0 {
			return p
		}
		if s, ok := scalar(v); ok {
			if p := money(s); p > 0 {
				return p
			}
		}
	}
	return 0
}

func toInt(v any) int {
	switch x := v.(type) {
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return int(n)
		}
		if f, err := x.Float64(); err == nil {
			return int(f)
		}
	case float64:
		return int(x)
	case int:
		return x
	}
	return 0
}

// money вытаскивает число из строки вроде "4 500 ₽" или "12 000 руб.".
func money(s string) int {
	var digits []byte
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			digits = append(digits, s[i])
		}
	}
	if len(digits) == 0 {
		return 0
	}
	n, err := strconv.Atoi(string(digits))
	if err != nil {
		return 0
	}
	return n
}
