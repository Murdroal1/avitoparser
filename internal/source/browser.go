package source

import (
	"errors"
	"fmt"
	"log"
	"math/rand"
	"strings"
	"sync"
	"time"

	"goprowatch/internal/browser"
	"goprowatch/internal/model"
	"goprowatch/internal/parse"
)

// BrowserSource получает объявления через настоящий Chrome:
// он сам проходит проверку безопасности, которую Avito показывает
// обычным HTTP-клиентам.
type BrowserSource struct {
	chrome   *browser.Chrome
	avito    *Avito
	regions  []string
	maxPages int
	delaySec int
	wait     time.Duration
	itemWait time.Duration

	// attention — уведомление человеку (Telegram), что Avito ограничил IP.
	attention func(string)
	// cooldown — сколько не трогать Avito после блокировки.
	cooldown time.Duration

	mu           sync.Mutex
	variant      URLVariant
	blockedUntil time.Time
	lastNotice   time.Time
	lastRequest  time.Time
	requests     int
}

// NewBrowserSource подключается к Chrome и возвращает источник.
// cooldownMin — пауза после блокировки IP в минутах (0 — 15 минут).
func NewBrowserSource(br browser.Options, regions []string, category, brandSlug, query, searchURL string, maxPages, delaySec, cooldownMin int) (*BrowserSource, error) {
	ch, err := browser.Start(br)
	if err != nil {
		return nil, err
	}
	if len(regions) == 0 {
		regions = []string{"all"}
	}
	if maxPages < 1 {
		maxPages = 1
	}
	if cooldownMin <= 0 {
		cooldownMin = 15
	}
	av := NewAvito(nil, regions, category, brandSlug, query, maxPages, delaySec)
	av.SetSearchURL(searchURL)
	return &BrowserSource{
		chrome:    ch,
		avito:     av,
		regions:   regions,
		maxPages:  maxPages,
		delaySec:  delaySec,
		wait:      25 * time.Second,
		itemWait:  15 * time.Second,
		attention: br.Attention,
		cooldown:  time.Duration(cooldownMin) * time.Minute,
		// Ссылку на новом запуске выбираем по времени: если IP уже
		// заблокирован, не стоит начинать с того же адреса, что и прошлый раз.
		variant: URLVariant(time.Now().Unix() / 1800 % int64(variantCount)),
	}, nil
}

// Close останавливает браузер.
func (b *BrowserSource) Close() { b.chrome.Close() }

// blocked сообщает, что Avito недавно ограничил IP и сейчас запросы
// только усилят блокировку.
func (b *BrowserSource) blocked() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return time.Now().Before(b.blockedUntil)
}

// markBlocked запоминает блокировку и один раз уведомляет человека.
func (b *BrowserSource) markBlocked(reason string) {
	b.mu.Lock()
	if time.Now().Before(b.blockedUntil) {
		b.mu.Unlock()
		return
	}
	b.blockedUntil = time.Now().Add(b.cooldown)
	// Уведомление не чаще раза в 10 минут: иначе Telegram заспамится
	// одинаковыми сообщениями при каждом проходе.
	notify := b.lastNotice.IsZero() || time.Since(b.lastNotice) > 10*time.Minute
	if notify {
		b.lastNotice = time.Now()
	}
	variant := b.variant
	until := b.blockedUntil
	b.mu.Unlock()

	log.Printf("Avito ограничил IP (%s): пауза до %s, потом попробую «%s»",
		reason, until.Format("15:04"), VariantName(variant))

	if notify && b.attention != nil {
		b.attention(fmt.Sprintf(
			"Avito ограничил IP и снова просит проверку.\n\n"+
				"Повторять тот же адрес бесполезно — приложение не будет долбить Avito.\n"+
				"Пауза до %s, затем попробую другой адрес: %s.\n"+
				"Если проверка всё же откроется, пройдите её один раз — приложение больше не будет предлагать её по кругу.",
			until.Format("15:04"), VariantName(variant)))
	}
}

// blockedError возвращает понятную ошибку с временем следующей попытки.
func (b *BrowserSource) blockedError() error {
	b.mu.Lock()
	until := b.blockedUntil
	variant := b.variant
	b.mu.Unlock()
	mins := int(time.Until(until).Minutes())
	if mins < 1 {
		mins = 1
	}
	return fmt.Errorf("%w (пауза ~%d мин, затем «%s»)", ErrFirewall, mins, VariantName(variant))
}

// nextVariant переключает ссылку для следующей попытки.
func (b *BrowserSource) nextVariant() {
	b.mu.Lock()
	b.variant = NextVariant(b.variant)
	b.mu.Unlock()
}

func (b *BrowserSource) currentVariant() URLVariant {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.variant
}

// pace выдерживает паузу между запросами: Avito считает серию открытий
// страниц подряд главным признаком бота. Каждые 12 запросов — длинная
// пауза, чтобы сессия успела «остыть».
func (b *BrowserSource) pace() {
	b.mu.Lock()
	now := time.Now()
	gap := 2500*time.Millisecond + time.Duration(rand.Intn(1500))*time.Millisecond
	wait := gap - now.Sub(b.lastRequest)
	b.requests++
	if b.requests%12 == 0 {
		wait += 15*time.Second + time.Duration(rand.Intn(10))*time.Second
	}
	if wait < 0 {
		wait = 0
	}
	b.lastRequest = now.Add(wait)
	b.mu.Unlock()

	if wait > 0 {
		time.Sleep(wait)
	}
}

// Search открывает страницу поиска в Chrome и разбирает её.
func (b *BrowserSource) Search(p SearchParams) (Page, error) {
	if b.blocked() {
		return Page{}, b.blockedError()
	}

	variant := b.currentVariant()
	url := b.avito.SearchURLVariant(variant, p.Region, p.Page, p.Sort, p.PriceMin, p.PriceMax)
	b.pace()
	html, err := b.chrome.Fetch(url, b.wait)
	if err != nil {
		return Page{}, err
	}
	// Проверка IP: fetch уже дал человеку один шанс пройти её. Если
	// заглушка осталась, повторять её бессмысленно.
	if isFirewallPage(html) {
		b.markBlocked("поиск")
		return Page{}, b.blockedError()
	}

	list := parse.HTML(html, base)
	if len(list) == 0 {
		// Отличаем настоящую проверку от пустой/недорисованной выдачи.
		// Раньше слово «captcha» в JS-бандле нормальной страницы
		// принималось за блокировку, и приложение зря повторяло запрос.
		if why := blockReason(html); why != "" {
			b.markBlocked(why)
			return Page{}, b.blockedError()
		}
		// Один повтор, но уже другой ссылкой — не тот же адрес.
		b.nextVariant()
		alt := b.currentVariant()
		pause := 8*time.Second + time.Duration(rand.Intn(7))*time.Second
		log.Printf("Avito: страница %d пустая (%d КБ, %s) — через %s повторю «%s»",
			p.Page, len(html)/1024, pageTitle(html), pause.Round(time.Second), VariantName(alt))
		time.Sleep(pause)

		b.pace()
		url2 := b.avito.SearchURLVariant(alt, p.Region, p.Page, p.Sort, p.PriceMin, p.PriceMax)
		html2, err2 := b.chrome.Fetch(url2, b.wait)
		if err2 != nil {
			return Page{}, err2
		}
		if isFirewallPage(html2) {
			b.markBlocked("поиск")
			return Page{}, b.blockedError()
		}
		if why := blockReason(html2); why != "" {
			b.markBlocked(why)
			return Page{}, b.blockedError()
		}
		if l2 := parse.HTML(html2, base); len(l2) > 0 {
			html, list = html2, l2
		}
	}
	if len(list) == 0 {
		return Page{}, fmt.Errorf("Avito не отдал объявления на странице %d (пустая выдача)", p.Page)
	}

	total, site := pageCounts(html)
	return Page{
		Listings:  list,
		Total:     total,
		SiteTotal: site,
	}, nil
}

// ErrFirewall — Avito показал проверку «Доступ ограничен: проблема с IP».
// Проходить её по кругу бессмысленно: приложение делает паузу, меняет
// ссылку и возвращается к Avito позже.
var ErrFirewall = fmt.Errorf("Avito ограничил IP — нужна пауза, а не повтор той же страницы")

// isFirewallPage распознаёт заглушку Avito с проверкой IP.
func isFirewallPage(html string) bool {
	low := strings.ToLower(html)
	// Самый надёжный признак — заголовок вкладки.
	if strings.Contains(extractTitle(low), "доступ ограничен") {
		return true
	}
	return strings.Contains(low, "доступ ограничен") &&
		(strings.Contains(low, "проблема с ip") ||
			strings.Contains(low, "проблем с ip") ||
			strings.Contains(low, "пройти проверку"))
}

// blockReason ищет признаки страницы-заглушки Avito (анти-бот, капча, блок IP).
// Важно проверять видимые заголовки, а не любое слово в HTML: «captcha»
// встречается в скриптах обычной страницы и давало ложные срабатывания.
func blockReason(html string) string {
	if isFirewallPage(html) {
		return "проверка IP"
	}
	low := strings.ToLower(html)
	if strings.Contains(extractTitle(low), "доступ ограничен") {
		return "доступ ограничен"
	}
	if strings.Contains(low, "подтвердите, что вы не робот") {
		return "проверка на робота"
	}
	return ""
}

// extractTitle достаёт <title> из HTML в нижнем регистре.
func extractTitle(low string) string {
	i := strings.Index(low, "<title")
	if i < 0 {
		return ""
	}
	rest := low[i:]
	if j := strings.Index(rest, ">"); j >= 0 {
		rest = rest[j+1:]
	}
	if j := strings.Index(rest, "</title>"); j >= 0 {
		rest = rest[:j]
	}
	return strings.TrimSpace(rest)
}

// pageTitle достаёт <title> из HTML для диагностики пустых страниц.
func pageTitle(html string) string {
	title := extractTitle(strings.ToLower(html))
	if title == "" {
		return "без заголовка"
	}
	// Возвращаем исходный регистр: ищем по исходной строке.
	if i := strings.Index(strings.ToLower(html), "<title"); i >= 0 {
		rest := html[i:]
		if j := strings.Index(rest, ">"); j >= 0 {
			rest = rest[j+1:]
		}
		if j := strings.Index(strings.ToLower(rest), "</title>"); j >= 0 {
			rest = rest[:j]
		}
		title = strings.TrimSpace(rest)
	}
	if len(title) > 120 {
		title = title[:120] + "…"
	}
	if title == "" {
		return "без заголовка"
	}
	return title
}

// Item открывает страницу объявления в Chrome и достаёт описание.
func (b *BrowserSource) Item(itemURL string) (model.Listing, error) {
	if b.blocked() {
		return model.Listing{}, b.blockedError()
	}
	b.pace()
	html, err := b.chrome.FetchItem(itemURL, b.itemWait)
	if err != nil {
		return model.Listing{}, err
	}
	if isFirewallPage(html) || blockReason(html) != "" {
		// Проверку уже пытались пройти в fetch. Повтор той же страницы
		// только усиливает блокировку, поэтому останавливаемся.
		b.markBlocked("объявление")
		return model.Listing{}, b.blockedError()
	}
	return parse.Item(html)
}

// Fetch обходит регионы и страницы поиска.
func (b *BrowserSource) Fetch() ([]model.Listing, error) {
	var all []model.Listing
	seen := map[string]bool{}
	var firstErr error

	for _, region := range b.regions {
		for p := 1; p <= b.maxPages; p++ {
			pg, err := b.Search(SearchParams{Region: region, Page: p})
			if err != nil {
				if firstErr == nil {
					firstErr = fmt.Errorf("%s, страница %d: %w", region, p, err)
				}
				if isBlocked(err) {
					return all, firstErr
				}
				continue
			}
			list := pg.Listings
			if len(list) == 0 {
				if firstErr == nil {
					firstErr = fmt.Errorf("%s, страница %d: объявления не найдены", region, p)
				}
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
			if b.delaySec > 0 {
				time.Sleep(time.Duration(b.delaySec) * time.Second)
			}
		}
	}
	return all, firstErr
}

// isBlocked — ошибка блокировки Avito (в т.ч. обёрнутая).
func isBlocked(err error) bool {
	return errors.Is(err, ErrFirewall)
}
