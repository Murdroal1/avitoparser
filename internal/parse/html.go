package parse

import (
	"regexp"
	"strconv"
	"strings"

	"goprowatch/internal/model"
)

var (
	// Начало карточки объявления: в ней есть data-item-id.
	itemStartRE = regexp.MustCompile(`<div[^>]*data-marker="item"[^>]*>`)
	itemIDRE    = regexp.MustCompile(`data-item-id="(\d+)"`)
	titleRE     = regexp.MustCompile(`(?s)data-marker="item-title"[^>]*>(.*?)</a>`)
	titleAltRE  = regexp.MustCompile(`(?s)data-marker="item-title"[^>]*title="([^"]*)"`)
	priceMetaRE = regexp.MustCompile(`itemprop="price"[^>]*content="(\d+)"`)
	priceRE     = regexp.MustCompile(`data-marker="item-price-value"[^>]*content="(\d+)"`)
	priceAltRE  = regexp.MustCompile(`(?s)data-marker="item-price-value"[^>]*>([^<]*)<`)
	locRE       = regexp.MustCompile(`(?s)data-marker="item-location"[^>]*>(.*?)</`)
	// В живой ссылке после ID идёт query-строка (?slocation=…), её отбрасываем.
	linkRE     = regexp.MustCompile(`href="(/[^"?]*_\d{9,})[^"]*"`)
	tagRE      = regexp.MustCompile(`<[^>]*>`)
	spaceRunRE = regexp.MustCompile(`\s+`)
	entityRE   = strings.NewReplacer(
		"&nbsp;", " ",
		"&amp;", "&",
		"&quot;", `"`,
		"&#x27;", "'",
		"&lt;", "<",
		"&gt;", ">",
	)
)

// HTML разбирает отрисованную браузером страницу поиска Avito.
func HTML(doc string, base string) []model.Listing {
	starts := itemStartRE.FindAllStringIndex(doc, -1)
	if len(starts) == 0 {
		return nil
	}

	out := make([]model.Listing, 0, len(starts))
	seen := map[string]bool{}

	for i, s := range starts {
		end := len(doc)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		block := doc[s[0]:end]

		id := firstGroup(itemIDRE, block)
		if id == "" || seen[id] {
			continue
		}

		title := text(firstGroup(titleRE, block))
		if title == "" {
			title = entityRE.Replace(firstGroup(titleAltRE, block))
		}
		if title == "" {
			continue
		}

		price := atoi(firstGroup(priceMetaRE, block))
		if price == 0 {
			price = atoi(firstGroup(priceRE, block))
		}
		if price == 0 {
			price = money(entityRE.Replace(firstGroup(priceAltRE, block)))
		}
		if price <= 0 {
			continue
		}

		link := firstGroup(linkRE, block)
		if strings.HasPrefix(link, "/") {
			link = base + link
		}

		seen[id] = true
		out = append(out, model.Listing{
			ID:       id,
			Title:    title,
			Price:    price,
			URL:      link,
			Location: text(firstGroup(locRE, block)),
		})
	}
	return out
}

func firstGroup(re *regexp.Regexp, s string) string {
	m := re.FindStringSubmatch(s)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

func text(s string) string {
	s = tagRE.ReplaceAllString(s, " ")
	s = entityRE.Replace(s)
	return strings.TrimSpace(spaceRunRE.ReplaceAllString(s, " "))
}

func atoi(s string) int {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	if err != nil {
		return 0
	}
	return n
}
