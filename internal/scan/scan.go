// Package scan — полный цикл: получить объявления, отфильтровать,
// либо собрать базовые цены, либо найти выгодные предложения.
package scan

import (
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"goprowatch/internal/classify"
	"goprowatch/internal/collect"
	"goprowatch/internal/config"
	"goprowatch/internal/model"
	"goprowatch/internal/source"
	"goprowatch/internal/stats"
	"goprowatch/internal/store"
)

// Deal — предложение дешевле типичного диапазона.
// Для снижения цены Drop=true, а OldPrice — прежняя цена.
type Deal struct {
	Listing  model.Listing
	Model    string
	Range    stats.Range
	Floor    int
	Saving   int
	OldPrice int
	Drop     bool
}

// Result — итог одного прохода.
type Result struct {
	Fetched     int
	Pages       int // сколько страниц прочитано в быстром скане
	GoPro       int
	Working     int
	Skipped     int
	NewIDs      int
	Unknown     int
	Baselines   map[string]stats.Range
	Deals       []Deal
	Drops       []Deal
	UsedBase    bool
	Full        bool
	SiteTotal   int
	Shards      []collect.Shard
	UnknownList []model.Listing
	Err         error

	// List — объявления, полученные в этом проходе (для слияния с отчётом
	// быстрого скана). ModelOf — модель по ID объявления.
	List    []model.Listing
	ModelOf map[string]string
}

type filter struct {
	work  []model.Listing
	model map[string]string
	skip  int
}

func prepare(list []model.Listing) filter {
	f := filter{model: map[string]string{}}
	for _, l := range list {
		text := l.Text()
		if !model.IsGoPro(text) {
			f.skip++
			continue
		}
		// Аксессуар с именем модели не должен попасть в статистику цен.
		if classify.LooksAccessory(l.Title) {
			f.skip++
			continue
		}
		// Комплект из нескольких камер нельзя отнести к одной модели.
		if model.Multi(l.Title) {
			f.skip++
			continue
		}
		m := model.Detect(l.Title)
		if m == "" {
			m = model.Detect(text)
		}
		if m == "" {
			f.skip++
			continue
		}
		if !classify.OK(text) {
			f.skip++
			continue
		}
		f.work = append(f.work, l)
		f.model[l.ID] = m
	}
	return f
}

// Run выполняет один проход: полный сбор по расписанию или быстрый скан.
func Run(cfg config.Config, st *store.State, src source.Source, forceFull bool) Result {
	now := time.Now()
	full := forceFull || len(st.Baselines) == 0 || st.FetchedAt == 0
	if !full && cfg.BaselineHours > 0 {
		full = now.Sub(time.Unix(st.FetchedAt, 0)) > time.Duration(cfg.BaselineHours)*time.Hour
	}
	if full {
		return runFull(cfg, st, src)
	}
	return runRecent(cfg, st, src)
}

func runFull(cfg config.Config, st *store.State, src source.Source) Result {
	res := Result{Full: true, UsedBase: false}
	col := collect.Full(src, cfg)
	res.Err = col.Err
	res.Fetched = len(col.Listings)
	res.SiteTotal = col.SiteTotal
	res.Shards = col.Shards
	blocked := errors.Is(col.Err, source.ErrFirewall)

	f := prepare(col.Listings)
	res.GoPro = countGoPro(col.Listings)
	// После блокировки IP не открываем страницы объявлений: это только
	// усилит ограничение. Данные поиска уже собраны, их достаточно.
	if !blocked {
		res.UnknownList = enrichUnknown(cfg, st, src, col.Listings, &f)
	}
	res.Unknown = len(res.UnknownList)
	res.Working = len(f.work)
	res.Skipped = res.Fetched - res.Working

	res.Baselines = buildBaselines(f, cfg)
	// Неполный сбор не должен затирать прежние цены: если ошибка оборвала
	// обход в самом начале, старые диапазоны полезнее обрывков.
	incomplete := res.Err != nil && len(st.Baselines) > 0 && res.Fetched < st.SiteTotal/2
	if incomplete {
		log.Printf("сбор неполный (%d из %d): оставляю прежние базовые цены", res.Fetched, st.SiteTotal)
		res.Baselines = st.Baselines
	} else {
		st.Baselines = res.Baselines
	}
	buildWatch(st, f.work, f.model, cfg)
	logWatch(len(st.Watch))

	now := time.Now().Unix()
	// Новые — те, которых не было в прошлом состоянии. Считаем до того,
	// как пометить всё собранное просмотренным.
	for _, l := range col.Listings {
		if l.ID == "" {
			continue
		}
		if _, ok := st.Seen[l.ID]; !ok {
			res.NewIDs++
		}
		st.Seen[l.ID] = now
	}
	// При сбое не сдвигаем дату полного сбора: следующий запуск повторит
	// baseline, иначе дыра в покрытии останется на месяц.
	if res.Err == nil {
		st.FetchedAt = now
		st.SiteTotal = col.SiteTotal
	}

	if err := WriteReport(cfg, res, f.work, f.model); err != nil {
		log.Printf("Отчёт: %v", err)
	}
	log.Printf("Полный сбор готов: на сайте %s, собрано %s, новых %s, GoPro %s, рабочих %s, без модели %s",
		num(res.SiteTotal), num(res.Fetched), num(res.NewIDs),
		num(res.GoPro), num(res.Working), num(res.Unknown))
	log.Printf("Базовые цены обновлены: %d моделей", len(res.Baselines))
	return res
}

func runRecent(cfg config.Config, st *store.State, src source.Source) Result {
	res := Result{UsedBase: true}
	rec, err := collect.Recent(src, cfg, st.Seen)
	res.Err = err
	blocked := errors.Is(err, source.ErrFirewall)
	res.Fetched = len(rec.Listings)
	res.Pages = rec.Pages
	list := rec.Listings
	isNew := rec.NewIDs
	res.NewIDs = len(rec.NewIDs)
	if len(list) == 0 {
		if err != nil {
			log.Printf("Быстрый скан: объявлений не получено — %v", err)
		} else {
			log.Printf("Быстрый скан: объявлений не получено")
		}
		return res
	}

	f := prepare(list)
	res.GoPro = countGoPro(list)
	res.List = list
	res.ModelOf = f.model

	var fresh []model.Listing
	for _, l := range list {
		if isNew[l.ID] {
			fresh = append(fresh, l)
		}
	}
	if !blocked {
		res.UnknownList = enrichUnknown(cfg, st, src, fresh, &f)
	}
	res.Unknown = len(res.UnknownList)
	res.Working = len(f.work)
	res.Skipped = res.Fetched - res.Working

	now := time.Now().Unix()
	failed := map[string]bool{}

	for _, l := range f.work {
		if !isNew[l.ID] {
			continue
		}
		m := f.model[l.ID]
		r, ok := st.Baselines[m]
		if !ok || r.Count < cfg.MinSamples {
			continue
		}
		if l.Price < cfg.MinPrice || l.Price <= 0 {
			continue
		}
		floor := r.Floor(cfg.DealRatio)
		if l.Price > floor {
			continue
		}

		deal := Deal{Listing: l, Model: m, Range: r, Floor: floor, Saving: r.Median - l.Price}
		if cfg.VerifyDeals && !blocked {
			item, mm, good, err := verify(src, l)
			if err != nil {
				log.Printf("проверка %s: %v", l.ID, err)
				failed[l.ID] = true
				continue
			}
			if !good {
				continue
			}
			deal.Listing = item
			if mm != "" {
				deal.Model = mm
				if rr, ok := st.Baselines[mm]; ok {
					deal.Range = rr
					deal.Floor = rr.Floor(cfg.DealRatio)
				}
			}
			if deal.Listing.Price < cfg.MinPrice || deal.Listing.Price > deal.Floor {
				continue
			}
			deal.Saving = deal.Range.Median - deal.Listing.Price
		}
		res.Deals = append(res.Deals, deal)
	}

	// Отмечаем просмотренными всё, что удалось обработать; при сетевой
	// ошибке проверки объявление не помечаем и попробуем в следующий раз.
	for _, l := range list {
		if failed[l.ID] {
			continue
		}
		st.Seen[l.ID] = now
	}

	if !blocked {
		res.Drops = checkWatch(st, src, cfg, now)
	}
	buildWatch(st, f.work, f.model, cfg)

	sort.Slice(res.Deals, func(i, j int) bool {
		return res.Deals[i].Saving > res.Deals[j].Saving
	})
	log.Printf("Быстрый скан готов: %d стр., проверено %s объявлений, новых %s, сделок %d, снижений %d",
		res.Pages, num(rec.Checked), num(res.NewIDs), len(res.Deals), len(res.Drops))
	return res
}

// enrichUnknown доопределяет модель по странице объявления и кэширует
// результат в состоянии. Возвращает объявления, которые так и остались
// без модели (или были отброшены как мульти-модель).
func enrichUnknown(cfg config.Config, st *store.State, src source.Source, list []model.Listing, f *filter) []model.Listing {
	var unknown []model.Listing
	budget := cfg.EnrichMax
	if budget < 0 {
		budget = 0
	}
	timeout := time.Duration(cfg.EnrichTimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Minute
	}
	deadline := time.Now().Add(timeout)

	now := time.Now().Unix()
	blocked := false
	netErrs := 0
	tried, resolved, noPrice := 0, 0, 0
	stopReason := ""

	progress := func() {
		if tried > 0 && tried%20 == 0 {
			log.Printf("Проверка неизвестных: открыто %d страниц, моделей +%d, без цены %d", tried, resolved, noPrice)
		}
	}

	for _, l := range list {
		if l.ID == "" {
			continue
		}
		if _, ok := f.model[l.ID]; ok {
			continue
		}
		text := l.Text()
		if !model.IsGoPro(text) {
			continue
		}
		if classify.LooksAccessory(l.Title) {
			continue
		}
		if model.Multi(l.Title) {
			unknown = append(unknown, l)
			continue
		}
		if !classify.OK(text) {
			continue
		}

		m := ""
		if r, ok := st.Resolved[l.ID]; ok {
			m = r.Model
			if !r.OK {
				continue
			}
		} else if cfg.EnrichUnknown && budget > 0 && l.URL != "" {
			if blocked {
				unknown = append(unknown, l)
				continue
			}
			if time.Now().After(deadline) {
				blocked = true
				stopReason = "истёк лимит времени"
				unknown = append(unknown, l)
				continue
			}

			tried++
			item, err := src.Item(l.URL)
			if err != nil {
				unknown = append(unknown, l)
				if strings.Contains(err.Error(), "не найдена цена") {
					// Страница открылась, но цены на ней нет: обычно это
					// проданное или снятое объявление. Запоминаем, чтобы
					// не открывать её снова на каждом сборе.
					noPrice++
					st.Resolved[l.ID] = store.Resolved{OK: false, TS: now}
				} else {
					netErrs++
					if netErrs <= 3 {
						log.Printf("Проверка объявления %s: %v", l.ID, err)
					}
					if netErrs >= 5 {
						blocked = true
						stopReason = "5 сетевых ошибок подряд"
					}
				}
				if cfg.EnrichDelayMS > 0 {
					time.Sleep(time.Duration(cfg.EnrichDelayMS) * time.Millisecond)
				}
				progress()
				continue
			}
			netErrs = 0
			full := item.Title + "\n" + item.Desc
			m = model.Detect(full)
			good := classify.OK(full)
			st.Resolved[l.ID] = store.Resolved{Model: m, OK: good, TS: now}
			budget--
			if good && m != "" {
				resolved++
			}
			if p := item.Price; p > 0 {
				l.Price = p
			}
			if l.URL == "" {
				l.URL = item.URL
			}
			if cfg.EnrichDelayMS > 0 {
				time.Sleep(time.Duration(cfg.EnrichDelayMS) * time.Millisecond)
			}
			progress()
			if !good {
				continue
			}
		} else {
			unknown = append(unknown, l)
			continue
		}

		if m == "" {
			unknown = append(unknown, l)
			continue
		}
		f.work = append(f.work, l)
		f.model[l.ID] = m
	}

	if tried > 0 {
		if stopReason != "" {
			log.Printf("Проверка неизвестных: %s — открыто %d страниц, моделей +%d, без цены %d",
				stopReason, tried, resolved, noPrice)
		} else {
			log.Printf("Проверка неизвестных завершена: открыто %d страниц, моделей +%d, без цены %d, ошибок сети %d",
				tried, resolved, noPrice, netErrs)
		}
	}
	return unknown
}

func countGoPro(list []model.Listing) int {
	n := 0
	for _, l := range list {
		if model.IsGoPro(l.Text()) {
			n++
		}
	}
	return n
}

// buildBaselines собирает диапазоны цен по моделям из одного прохода.
// Символические цены ниже min_price в статистику не попадают.
func buildBaselines(f filter, cfg config.Config) map[string]stats.Range {
	prices := map[string][]int{}
	for _, l := range f.work {
		if l.Price >= cfg.MinPrice {
			prices[f.model[l.ID]] = append(prices[f.model[l.ID]], l.Price)
		}
	}
	now := time.Now().Unix()
	out := map[string]stats.Range{}
	for name, ps := range prices {
		out[name] = stats.Build(name, ps, now)
	}
	return out
}

// FormatDeals готовит текст уведомления.
func FormatDeals(deals []Deal) string {
	var b strings.Builder
	b.WriteString("GoPro: найдены варианты ниже обычной цены\n\n")
	for i, d := range deals {
		if i >= 10 {
			fmt.Fprintf(&b, "…и ещё %d\n", len(deals)-10)
			break
		}
		fmt.Fprintf(&b, "%s — %s\n", d.Model, money(d.Listing.Price))
		fmt.Fprintf(&b, "обычно %s–%s, экономия ~%s\n", money(d.Range.Low), money(d.Range.High), money(d.Saving))
		if d.Listing.Seller != "" {
			fmt.Fprintf(&b, "продавец: %s\n", d.Listing.Seller)
		}
		b.WriteString(d.Listing.Title)
		b.WriteString("\n")
		if d.Listing.URL != "" {
			b.WriteString(d.Listing.URL)
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

// FormatDrops готовит текст уведомлений о снижении цены.
func FormatDrops(drops []Deal) string {
	if len(drops) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("GoPro: цена снижена до выгодной\n\n")
	for i, d := range drops {
		if i >= 10 {
			fmt.Fprintf(&b, "…и ещё %d\n", len(drops)-10)
			break
		}
		fmt.Fprintf(&b, "%s — было %s, стало %s\n", d.Model, money(d.OldPrice), money(d.Listing.Price))
		b.WriteString(d.Listing.Title)
		b.WriteString("\n")
		if d.Listing.URL != "" {
			b.WriteString(d.Listing.URL)
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String())
}

// FormatBaselines показывает собранную таблицу цен.
func FormatBaselines(bs map[string]stats.Range) string {
	if len(bs) == 0 {
		return "GoPro: моделей не найдено"
	}
	names := make([]string, 0, len(bs))
	for n := range bs {
		names = append(names, n)
	}
	sort.Slice(names, func(i, j int) bool {
		return bs[names[i]].Median > bs[names[j]].Median
	})

	var b strings.Builder
	b.WriteString("GoPro: базовые цены (медиана по объявлениям)\n\n")
	for _, n := range names {
		r := bs[n]
		fmt.Fprintf(&b, "%-14s %8s  (обычно %s–%s, объявлений: %d)\n",
			n, money(r.Median), money(r.Low), money(r.High), r.Count)
	}
	return strings.TrimSpace(b.String())
}

func money(v int) string {
	return num(v) + " ₽"
}

// num форматирует целое с разделителями разрядов: 2911 -> «2 911».
func num(v int) string {
	s := fmt.Sprint(v)
	var out []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ' ')
		}
		out = append(out, c)
	}
	return string(out)
}
