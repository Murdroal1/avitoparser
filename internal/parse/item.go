package parse

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"goprowatch/internal/model"
)

var (
	resultCountRE = regexp.MustCompile(`\\?"totalCount\\?"\s*:\s*(\d+)`)
	siteCountRE   = regexp.MustCompile(`([0-9][0-9 \x{00A0}\x{202F}]*)\s*(?:объявлен)`)
	// Живая страница 2026-12-07: число результатов лежит в заголовке.
	siteCountMarkerRE = regexp.MustCompile(`data-marker="page-title/count"[^>]*>([^<]*)<`)
	ldJSONRE          = regexp.MustCompile(`(?is)<script[^>]*type="application/ld\+json"[^>]*>(.*?)</script>`)

	itemTitleRE   = regexp.MustCompile(`(?s)data-marker="item-view/title-info"[^>]*>(.*?)</`)
	itemH1RE      = regexp.MustCompile(`(?s)<h1[^>]*>(.*?)</h1>`)
	itemPriceRE   = regexp.MustCompile(`data-marker="item-view/item-price"[^>]*content="(\d+)"`)
	itemPriceTxt  = regexp.MustCompile(`(?s)data-marker="item-view/item-price"[^>]*>(.*?)</`)
	itemDescRE    = regexp.MustCompile(`(?s)data-marker="item-view/item-description"[^>]*>(.*?)</div>`)
	itemAddressRE = regexp.MustCompile(`(?s)data-marker="item-view/item-address"[^>]*>(.*?)</`)
	sellerRE      = regexp.MustCompile(`(?s)data-marker="seller-info/name"[^>]*>(.*?)</`)
)

// ResultCount возвращает заявленное число результатов поиска (totalCount).
// Avito ограничивает его значением 1500 на один запрос, поэтому по нему
// видно, что диапазон цен упёрся в потолок и его надо делить.
func ResultCount(doc string) int {
	return atoi(firstGroup(resultCountRE, doc))
}

// SiteCount достаёт из шапки поиска число объявлений по запросу.
// Сначала ищет data-marker="page-title/count" («2 907»), затем текст
// «Найдено 3 207 объявлений». 0, если счётчика на странице нет.
func SiteCount(doc string) int {
	if raw := firstGroup(siteCountMarkerRE, doc); raw != "" {
		if n := digitsOnly(entityRE.Replace(raw)); n > 0 {
			return n
		}
	}

	plain := strings.NewReplacer("\u00a0", " ", "\u202f", " ").Replace(text(doc))
	m := siteCountRE.FindStringSubmatch(plain)
	if len(m) < 2 {
		return 0
	}
	return digitsOnly(m[1])
}

// digitsOnly склеивает цифры из строки вроде «2&nbsp;907» или «2 907».
func digitsOnly(s string) int {
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	if digits == "" {
		return 0
	}
	n, err := strconv.Atoi(digits)
	if err != nil {
		return 0
	}
	return n
}

// Item разбирает страницу объявления: берёт заголовок, цену и описание
// из JSON-LD, при его отсутствии — из data-marker-разметки.
func Item(doc string) (model.Listing, error) {
	var l model.Listing

	if p, ok := itemFromJSONLD(doc); ok {
		l = p
	}

	if l.Title == "" {
		l.Title = text(firstGroup(itemTitleRE, doc))
	}
	if l.Title == "" {
		l.Title = text(firstGroup(itemH1RE, doc))
	}
	if l.Price <= 0 {
		if p := atoi(firstGroup(itemPriceRE, doc)); p > 0 {
			l.Price = p
		} else {
			l.Price = money(entityRE.Replace(firstGroup(itemPriceTxt, doc)))
		}
	}
	if l.Desc == "" {
		l.Desc = text(firstGroup(itemDescRE, doc))
	}
	if l.Location == "" {
		l.Location = text(firstGroup(itemAddressRE, doc))
	}
	if l.Seller == "" {
		l.Seller = text(firstGroup(sellerRE, doc))
	}

	if l.Title == "" {
		return l, fmt.Errorf("объявление: не найден заголовок")
	}
	if l.Price <= 0 {
		return l, fmt.Errorf("объявление: не найдена цена")
	}
	return l, nil
}

// itemFromJSONLD ищет Product в блоках application/ld+json.
func itemFromJSONLD(doc string) (model.Listing, bool) {
	for _, m := range ldJSONRE.FindAllStringSubmatch(doc, -1) {
		var root any
		if err := json.Unmarshal([]byte(strings.TrimSpace(m[1])), &root); err != nil {
			continue
		}
		if l, ok := findProduct(root); ok {
			return l, true
		}
	}
	return model.Listing{}, false
}

func findProduct(v any) (model.Listing, bool) {
	switch x := v.(type) {
	case map[string]any:
		if isProduct(x) {
			if l, ok := productListing(x); ok {
				return l, true
			}
		}
		for _, vv := range x {
			if l, ok := findProduct(vv); ok {
				return l, true
			}
		}
	case []any:
		for _, vv := range x {
			if l, ok := findProduct(vv); ok {
				return l, true
			}
		}
	}
	return model.Listing{}, false
}

func isProduct(m map[string]any) bool {
	switch t := m["@type"].(type) {
	case string:
		return strings.EqualFold(t, "Product")
	case []any:
		for _, v := range t {
			if s, ok := v.(string); ok && strings.EqualFold(s, "Product") {
				return true
			}
		}
	}
	return false
}

func productListing(m map[string]any) (model.Listing, bool) {
	title, _ := m["name"].(string)
	title = strings.TrimSpace(title)
	if title == "" {
		return model.Listing{}, false
	}
	price := jsonPrice(m["offers"])
	if price <= 0 {
		price = jsonPrice(m["price"])
	}
	if price <= 0 {
		return model.Listing{}, false
	}
	desc, _ := m["description"].(string)
	return model.Listing{
		Title: strings.TrimSpace(title),
		Desc:  strings.TrimSpace(desc),
		Price: price,
	}, true
}

// jsonPrice достаёт цену из offers (объект или массив) или голого значения.
func jsonPrice(v any) int {
	switch x := v.(type) {
	case map[string]any:
		if p := priceScalar(x["price"]); p > 0 {
			return p
		}
		if p := jsonPrice(x["priceSpecification"]); p > 0 {
			return p
		}
	case []any:
		for _, vv := range x {
			if p := jsonPrice(vv); p > 0 {
				return p
			}
		}
	default:
		return priceScalar(x)
	}
	return 0
}

func priceScalar(v any) int {
	switch x := v.(type) {
	case string:
		return money(x)
	case float64:
		return int(x)
	case json.Number:
		if n, err := x.Int64(); err == nil {
			return int(n)
		}
	}
	return 0
}
