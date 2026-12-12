// Package source получает объявления Avito.
package source

import (
	"fmt"
	"net/url"
	"strings"
	"time"

	"goprowatch/internal/fetch"
	"goprowatch/internal/model"
	"goprowatch/internal/parse"
)

const base = "https://www.avito.ru"

// Avito — источник объявлений со страниц поиска.
type Avito struct {
	client    *fetch.Client
	regions   []string
	category  string
	brandSlug string
	query     string
	maxPages  int
	delaySec  int

	// searchURL — готовая ссылка на выдачу, вставленная человеком.
	searchURL string
}

// Категория экшн-камер на Avito.
const categoryPath = "audio_i_video/videokamery/ekshn_kamery"

// BrandSlug — слаг бренда GoPro в URL поиска; без него запросы
// редиректятся на главную и не отдают карточки.
const defaultBrandSlug = "gopro-ASgBAgICA0SIAroJ0sYXtLKaA_qAGJTmxhU"

// NewAvito создаёт источник.
func NewAvito(c *fetch.Client, regions []string, category, brandSlug, query string, maxPages, delaySec int) *Avito {
	if len(regions) == 0 {
		regions = []string{"all"}
	}
	if category == "" {
		category = categoryPath
	}
	if brandSlug == "" {
		brandSlug = defaultBrandSlug
	}
	if maxPages < 1 {
		maxPages = 1
	}
	if delaySec < 0 {
		delaySec = 0
	}
	return &Avito{
		client:    c,
		regions:   regions,
		category:  category,
		brandSlug: brandSlug,
		query:     query,
		maxPages:  maxPages,
		delaySec:  delaySec,
	}
}

// SetSearchURL задаёт готовую ссылку на выдачу Avito. Пустая строка —
// работает обычная сборка адреса из региона, категории и запроса.
func (a *Avito) SetSearchURL(u string) { a.searchURL = strings.TrimSpace(u) }

// URLVariant — какой ссылкой запрашивать выдачу. Avito блокирует IP
// по совокупности запросов, поэтому после блокировки бессмысленно
// повторять тот же адрес: приложение переключается на другую ссылку.
type URLVariant int

const (
	// VariantSorted — обычная выдача с сортировкой (по дате).
	VariantSorted URLVariant = iota
	// VariantDefault — та же выдача без параметра сортировки: Avito
	// отдаёт её в порядке релевантности. Разметка и данные те же,
	// но адрес другой.
	VariantDefault
	// VariantNoQuery — та же выдача без параметра q: бренд уже задан
	// слагом в пути, поэтому набор объявлений тот же, а адрес другой.
	VariantNoQuery
	variantCount
)

// NextVariant возвращает следующую ссылку для попытки. Варианты идут
// по кругу, чтобы при повторных блокировках не долбить один и тот же адрес.
func NextVariant(v URLVariant) URLVariant {
	return (v + 1) % variantCount
}

// VariantName — человеческое описание ссылки для лога и Telegram.
func VariantName(v URLVariant) string {
	switch v {
	case VariantDefault:
		return "выдача без сортировки"
	case VariantNoQuery:
		return "выдача без параметра q"
	default:
		return "выдача с сортировкой по дате"
	}
}

// SearchURLVariant строит адрес поиска выбранного варианта.
func (a *Avito) SearchURLVariant(v URLVariant, region string, page int, sort string, pmin, pmax int) string {
	built := a.SearchURLParams(region, page, sort, pmin, pmax)
	switch v {
	case VariantDefault:
		return deleteQueryParam(a.SearchURLParams(region, page, "", pmin, pmax), "s")
	case VariantNoQuery:
		return a.withoutQuery(built)
	default:
		return built
	}
}

// deleteQueryParam убирает параметр из готовой ссылки, сохраняя остальные.
func deleteQueryParam(raw, key string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	if _, ok := q[key]; !ok {
		return raw
	}
	q.Del(key)
	u.RawQuery = q.Encode()
	return u.String()
}

// withoutQuery убирает параметр q, только если бренд задан слагом в пути:
// иначе можно получить совсем другую выдачу.
func (a *Avito) withoutQuery(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	if a.brandSlug == "" || !strings.Contains(u.Path, a.brandSlug) {
		return raw
	}
	q := u.Query()
	if _, ok := q["q"]; !ok {
		return raw
	}
	q.Del("q")
	u.RawQuery = q.Encode()
	return u.String()
}

// SearchURL строит рабочий адрес поиска: /{регион}/{категория}/{бренд}?q=...
func (a *Avito) SearchURL(region string, page int) string {
	return a.SearchURLParams(region, page, "", 0, 0)
}

// SearchURLParams строит адрес поиска с сортировкой и фильтром цены.
// sort "104" — по дате (новые сверху); pmin/pmax применяются только >0.
// Если человек дал готовую ссылку, параметры страницы/цены добавляются
// к ней, а регион из ссылки не трогается.
func (a *Avito) SearchURLParams(region string, page int, sort string, pmin, pmax int) string {
	if page < 1 {
		page = 1
	}
	if a.searchURL != "" {
		return withParams(a.searchURL, page, sort, pmin, pmax)
	}
	if region == "" {
		region = "all"
	}
	u := fmt.Sprintf("%s/%s/%s/%s", base, region, a.category, a.brandSlug)
	q := url.Values{}
	if a.query != "" {
		q.Set("q", a.query)
	}
	if page > 1 {
		q.Set("p", fmt.Sprint(page))
	}
	if sort != "" {
		q.Set("s", sort)
	}
	if pmin > 0 {
		q.Set("pmin", fmt.Sprint(pmin))
	}
	if pmax > 0 {
		q.Set("pmax", fmt.Sprint(pmax))
	}
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

// withParams добавляет к готовой ссылке страницу, сортировку и границы цены.
func withParams(raw string, page int, sort string, pmin, pmax int) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	q := u.Query()
	if page > 1 {
		q.Set("p", fmt.Sprint(page))
	} else {
		q.Del("p")
	}
	if sort != "" {
		q.Set("s", sort)
	}
	if pmin > 0 {
		q.Set("pmin", fmt.Sprint(pmin))
	}
	if pmax > 0 {
		q.Set("pmax", fmt.Sprint(pmax))
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// Search отдаёт одну страницу поиска вместе со счётчиками выдачи.
func (a *Avito) Search(p SearchParams) (Page, error) {
	body, err := a.client.Get(a.SearchURLParams(p.Region, p.Page, p.Sort, p.PriceMin, p.PriceMax))
	if err != nil {
		return Page{}, err
	}
	list, err := parse.Listings(body, base)
	if err != nil {
		return Page{}, err
	}
	doc := string(body)
	total, site := pageCounts(doc)
	return Page{Listings: list, Total: total, SiteTotal: site}, nil
}

// Item открывает страницу объявления и достаёт описание.
func (a *Avito) Item(itemURL string) (model.Listing, error) {
	body, err := a.client.Get(itemURL)
	if err != nil {
		return model.Listing{}, err
	}
	return parse.Item(string(body))
}

// Fetch проходит регионы и страницы, возвращая объявления без повторов.
// При блокировке возвращает уже собранное и ошибку.
func (a *Avito) Fetch() ([]model.Listing, error) {
	var all []model.Listing
	seen := map[string]bool{}
	var firstErr error

	for _, region := range a.regions {
		for p := 1; p <= a.maxPages; p++ {
			body, err := a.client.Get(a.SearchURL(region, p))
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				if fetch.IsBlocked(err) {
					return all, firstErr
				}
				continue
			}

			list, err := parse.Listings(body, base)
			if err != nil && firstErr == nil {
				firstErr = err
			}
			if len(list) == 0 {
				break
			}

			added := 0
			for _, l := range list {
				if !seen[l.ID] {
					seen[l.ID] = true
					all = append(all, l)
					added++
				}
			}
			if added == 0 {
				break
			}

			if a.delaySec > 0 {
				time.Sleep(time.Duration(a.delaySec) * time.Second)
			}
		}
	}
	return all, firstErr
}
