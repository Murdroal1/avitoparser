package scan

import (
	"errors"
	"log"
	"sort"
	"strings"
	"time"

	"goprowatch/internal/classify"
	"goprowatch/internal/config"
	"goprowatch/internal/model"
	"goprowatch/internal/source"
	"goprowatch/internal/store"
)

// buildWatch обновляет вотчлист: туда попадают рабочие объявления,
// цена которых уже близка к порогу сделки, но ещё выше него
// (floor < price ≤ Q3). Слишком дорогие и уже-сделки не нужны:
// первые вряд ли подешевеют, вторые уже показаны в scan.
func buildWatch(st *store.State, work []model.Listing, models map[string]string, cfg config.Config) {
	if st.Watch == nil {
		st.Watch = map[string]store.Watch{}
	}
	for _, l := range work {
		m := models[l.ID]
		r, ok := st.Baselines[m]
		if !ok || r.Count < cfg.MinSamples {
			continue
		}
		floor := r.Floor(cfg.DealRatio)
		if l.Price < cfg.MinPrice || l.Price <= floor || l.Price > r.High {
			continue
		}
		w := st.Watch[l.ID]
		if w.Price == 0 {
			w.Price = l.Price
		}
		w.URL = l.URL
		w.Model = m
		st.Watch[l.ID] = w
	}
}

// checkWatch перепроверяет цены у части вотчлиста: сначала те, что давно
// не проверяли, затем более дешёвые. Уведомляет, только когда цена
// пересекла порог сделки, с кулдауном и защитой от повторного спама.
func checkWatch(st *store.State, src source.Source, cfg config.Config, now int64) []Deal {
	if len(st.Watch) == 0 {
		return nil
	}

	type entry struct {
		id string
		w  store.Watch
	}
	list := make([]entry, 0, len(st.Watch))
	for id, w := range st.Watch {
		list = append(list, entry{id, w})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].w.LastCheck != list[j].w.LastCheck {
			return list[i].w.LastCheck < list[j].w.LastCheck
		}
		return list[i].w.Price < list[j].w.Price
	})
	limit := cfg.PriceWatchPerRun
	if limit <= 0 {
		limit = 30
	}
	if len(list) > limit {
		list = list[:limit]
	}

	var drops []Deal
	errs := 0
	for _, e := range list {
		w := e.w
		if w.URL == "" {
			delete(st.Watch, e.id)
			continue
		}

		item, err := src.Item(w.URL)
		if err != nil {
			if errors.Is(err, source.ErrFirewall) {
				// IP ограничен: остальные объявления тоже не откроются.
				// Не считаем это «продано» и не долбим Avito дальше.
				log.Printf("вотчлист остановлен: %v", err)
				break
			}
			log.Printf("вотчлист %s: %v", e.id, err)
			w.Fails++
			if w.Fails >= 3 {
				delete(st.Watch, e.id)
			} else {
				st.Watch[e.id] = w
			}
			// Страница без цены — это, скорее всего, проданное объявление,
			// а не блокировка: такие записи отсеиваются по Fails, но не
			// останавливают проверку остальных.
			if !strings.Contains(err.Error(), "не найдена цена") {
				errs++
				if errs >= 5 {
					log.Printf("вотчлист остановлен: %d ошибок подряд", errs)
					break
				}
			}
			continue
		}
		errs = 0
		if cfg.PriceCheckDelayMS > 0 {
			time.Sleep(time.Duration(cfg.PriceCheckDelayMS) * time.Millisecond)
		}
		// Объявление ещё живо: продлеваем его жизнь в seen, иначе через
		// seen_ttl_days PruneSeen удалит его из вотчлиста.
		st.Seen[e.id] = now
		w.Fails = 0
		w.LastCheck = now
		if item.ID == "" {
			item.ID = e.id
		}
		if item.URL == "" {
			item.URL = w.URL
		}

		m := model.Detect(item.Title + "\n" + item.Desc)
		if m == "" {
			m = w.Model
		}
		w.Model = m

		old := w.Price
		if item.Price > 0 {
			w.Price = item.Price
		}

		r, ok := st.Baselines[m]
		if ok && r.Count >= cfg.MinSamples {
			floor := r.Floor(cfg.DealRatio)
			if w.Price >= cfg.MinPrice && w.Price <= floor && old > w.Price && classify.OK(item.Title+"\n"+item.Desc) {
				if shouldNotify(w, w.Price, now, cfg) {
					drops = append(drops, Deal{
						Listing:  item,
						Model:    m,
						Range:    r,
						Floor:    floor,
						Saving:   r.Median - w.Price,
						OldPrice: old,
						Drop:     true,
					})
					w.LastNotice = now
					w.LastNoticePrice = w.Price
				}
			}
		}
		st.Watch[e.id] = w
	}

	sort.Slice(drops, func(i, j int) bool {
		return drops[i].Saving > drops[j].Saving
	})
	return drops
}

// shouldNotify проверяет кулдаун и требование нового снижения ещё на N%.
func shouldNotify(w store.Watch, price int, now int64, cfg config.Config) bool {
	cooldown := int64(cfg.PriceDropCooldownHours) * 3600
	if cooldown > 0 && w.LastNotice > 0 && now-w.LastNotice < cooldown {
		return false
	}
	pct := cfg.PriceDropNoticePercent
	if pct < 0 {
		pct = 0
	}
	if w.LastNoticePrice > 0 && price > w.LastNoticePrice*(100-pct)/100 {
		return false
	}
	return true
}

// logWatch пишет короткую сводку по вотчлисту (используется в Run).
func logWatch(n int) {
	if n > 0 {
		log.Printf("вотчлист: %d объявлений", n)
	}
}
