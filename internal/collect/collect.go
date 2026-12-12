// Package collect собирает выдачу Avito: полный обход с нарезкой по цене
// (потолок Avito — 1500 результатов на запрос) и быстрый инкрементальный.
package collect

import (
	"errors"
	"fmt"
	"log"
	"time"

	"goprowatch/internal/config"
	"goprowatch/internal/model"
	"goprowatch/internal/source"
)

// Shard — один ценовой диапазон, который обошли целиком.
type Shard struct {
	Lo      int
	Hi      int
	Total   int
	Fetched int
}

// Result — итог полного сбора.
type Result struct {
	Listings  []model.Listing
	Shards    []Shard
	SiteTotal int
	Err       error
}

const (
	maxDepth    = 8
	pagesPerRun = 30
	pageSize    = 50
)

type span struct {
	lo, hi, depth int
}

// search делает один повтор при сбое: одна потерянная страница в полном
// сборе — это 50 пропавших объявлений и смещённая медиана.
func search(src source.Source, p source.SearchParams) (source.Page, error) {
	pg, err := src.Search(p)
	if err == nil {
		return pg, nil
	}
	time.Sleep(3 * time.Second)
	return src.Search(p)
}

// Full обходит всю выдачу, деля диапазон цены пополам, пока он
// не станет меньше потолка Avito. Объявления дедуплицируются по ID.
func Full(src source.Source, cfg config.Config) Result {
	res := Result{}
	priceMax := cfg.PriceMax
	if priceMax <= 0 {
		priceMax = 200000
	}
	limit := cfg.ShardLimit
	if limit <= 0 {
		limit = 1500
	}

	seen := map[string]bool{}
	add := func(list []model.Listing) int {
		added := 0
		for _, l := range list {
			if l.ID == "" || seen[l.ID] {
				continue
			}
			seen[l.ID] = true
			res.Listings = append(res.Listings, l)
			added++
		}
		return added
	}

	queue := []span{{0, priceMax, 0}}
	consecutiveErrs := 0

	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]

		p1, err := search(src, source.SearchParams{Page: 1, Sort: cfg.Sort, PriceMin: s.lo, PriceMax: s.hi})
		if err != nil {
			if errors.Is(err, source.ErrFirewall) {
				res.Err = err
				log.Print("Сбор остановлен: Avito требует проверку IP — пройдите её в открытом окне Chrome")
				return res
			}
			consecutiveErrs++
			if res.Err == nil {
				res.Err = err
			}
			if consecutiveErrs >= 3 {
				log.Printf("Сбор остановлен: %d ошибок подряд", consecutiveErrs)
				return res
			}
			log.Printf("Диапазон %d–%d ₽: ошибка первой страницы — %v", s.lo, s.hi, err)
			continue
		}
		consecutiveErrs = 0
		// Пустой корень — это проверка доступа, а не отсутствие объявлений.
		if len(p1.Listings) == 0 && s.depth == 0 && s.lo == 0 && s.hi == priceMax {
			res.Err = fmt.Errorf("пустая выдача на корневом запросе: возможно, Avito показал проверку")
			log.Print("Сбор остановлен: Avito вернул пустую выдачу (похоже на проверку)")
			return res
		}
		if p1.SiteTotal > res.SiteTotal {
			res.SiteTotal = p1.SiteTotal
		}
		if s.depth == 0 {
			log.Printf("Полный сбор: на сайте %s объявлений, потолок выдачи — %s. Режу по цене.",
				rub(res.SiteTotal), rub(limit))
		}
		pace(cfg)

		// Диапазон упёрся в потолок — делим, пока есть куда.
		if p1.Total >= limit && s.lo < s.hi && s.depth < maxDepth {
			mid := (s.lo + s.hi) / 2
			log.Printf("Диапазон %d–%d ₽: %s объявлений — больше потолка выдачи, делю пополам",
				s.lo, s.hi, rub(p1.Total))
			queue = append(queue,
				span{s.lo, mid, s.depth + 1},
				span{mid + 1, s.hi, s.depth + 1})
			continue
		}

		pages := pagesPerRun
		if p1.Total > 0 {
			pages = (p1.Total + pageSize - 1) / pageSize
			if pages > pagesPerRun {
				pages = pagesPerRun
			}
		}

		fetched := add(p1.Listings)
		splitAt30 := false
		for p := 2; p <= pages; p++ {
			pg, err := search(src, source.SearchParams{Page: p, Sort: cfg.Sort, PriceMin: s.lo, PriceMax: s.hi})
			if err != nil {
				if errors.Is(err, source.ErrFirewall) {
					res.Err = err
					log.Print("Сбор остановлен: Avito требует проверку IP — пройдите её в открытом окне Chrome")
					return res
				}
				consecutiveErrs++
				if res.Err == nil {
					res.Err = err
				}
				if consecutiveErrs >= 3 {
					log.Printf("Сбор остановлен: %d ошибок подряд", consecutiveErrs)
					return res
				}
				log.Printf("Диапазон %d–%d ₽, страница %d: %v", s.lo, s.hi, p, err)
				continue
			}
			consecutiveErrs = 0
			pace(cfg)
			if len(pg.Listings) == 0 {
				break
			}
			fetched += add(pg.Listings)
			// 30-я страница полна — упор в потолок Avito, даже если
			// счётчик в шапке занижен или отсутствует.
			if p == pagesPerRun && len(pg.Listings) >= pageSize && s.lo < s.hi && s.depth < maxDepth {
				mid := (s.lo + s.hi) / 2
				log.Printf("Диапазон %d–%d ₽: 30-я страница полна — делю пополам", s.lo, s.hi)
				queue = append(queue,
					span{s.lo, mid, s.depth + 1},
					span{mid + 1, s.hi, s.depth + 1})
				splitAt30 = true
				break
			}
		}
		if splitAt30 {
			continue
		}

		res.Shards = append(res.Shards, Shard{Lo: s.lo, Hi: s.hi, Total: p1.Total, Fetched: fetched})
		log.Printf("Диапазон %d–%d ₽: собрано %s из %s", s.lo, s.hi, rub(fetched), rub(p1.Total))
		if res.SiteTotal > 0 {
			pct := len(res.Listings) * 100 / res.SiteTotal
			if pct > 100 {
				pct = 100
			}
			log.Printf("Прогресс: %s из %s (%d%%)", rub(len(res.Listings)), rub(res.SiteTotal), pct)
		}
		// Между диапазонами выдерживаем паузу подольше: серия запросов
		// подряд — главная причина блокировки по IP.
		if len(queue) > 0 && cfg.DelaySec > 0 {
			time.Sleep(time.Duration(cfg.DelaySec*2) * time.Second)
		}
	}
	return res
}

// RecentResult — итог быстрого скана свежих страниц.
type RecentResult struct {
	Listings []model.Listing
	NewIDs   map[string]bool
	Pages    int // сколько страниц реально прочитано
	Checked  int // сколько уникальных объявлений просмотрено
}

// Recent листает свежие страницы (сортировка по дате).
//
// Раньше скан останавливался на первой странице без новых ID, и это давало
// ложное «новых 0»: верх выдачи Avito забит закреплёнными и повторно
// показанными карточками, а действительно новые объявления лежат ниже.
// Поэтому теперь читаем все настроенные страницы и считаем новые на каждой,
// останавливаясь только когда страница пустая.
func Recent(src source.Source, cfg config.Config, seen map[string]int64) (RecentResult, error) {
	pages := cfg.ScanPages
	if pages < 1 {
		pages = 1
	}
	res := RecentResult{NewIDs: map[string]bool{}}
	local := map[string]bool{}

	for p := 1; p <= pages; p++ {
		pg, err := src.Search(source.SearchParams{Page: p, Sort: cfg.Sort})
		if err != nil {
			if p == 1 {
				return res, err
			}
			log.Printf("Быстрый скан: страница %d — %v", p, err)
			break
		}
		pace(cfg)

		if len(pg.Listings) == 0 {
			if p == 1 {
				// Пустая первая страница почти всегда означает проверку
				// Avito, а не отсутствие объявлений. Без ошибки UI показывал
				// старые данные и молчал о том, что скан не удался.
				return res, fmt.Errorf("страница 1 пустая — Avito не отдал объявления (возможно, проверка)")
			}
			log.Printf("Быстрый скан: страница %d пустая — дальше листать нечего", p)
			break
		}
		res.Pages = p

		pageNew := 0
		// Одна и та же карточка не должна считаться дважды, даже если
		// Avito повторил её на соседних страницах.
		for _, l := range pg.Listings {
			if l.ID != "" {
				if local[l.ID] {
					continue
				}
				local[l.ID] = true
			}
			res.Listings = append(res.Listings, l)
			res.Checked++
			if _, ok := seen[l.ID]; !ok {
				if l.ID != "" {
					res.NewIDs[l.ID] = true
				}
				pageNew++
			}
		}
		log.Printf("Быстрый скан: страница %d/%d — %s объявлений, новых %d",
			p, pages, rub(len(pg.Listings)), pageNew)
	}
	return res, nil
}

// rub форматирует число с разделителями разрядов: 2941 -> «2 941».
func rub(v int) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := fmt.Sprint(v)
	var out []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ' ')
		}
		out = append(out, c)
	}
	if neg {
		return "-" + string(out)
	}
	return string(out)
}

func pace(cfg config.Config) {
	if cfg.DelaySec > 0 {
		time.Sleep(time.Duration(cfg.DelaySec) * time.Second)
	}
}
