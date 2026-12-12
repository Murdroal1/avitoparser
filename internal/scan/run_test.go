package scan

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"goprowatch/internal/config"
	"goprowatch/internal/model"
	"goprowatch/internal/source"
	"goprowatch/internal/stats"
	"goprowatch/internal/store"
)

type fakeSrc struct {
	page      source.Page
	items     map[string]model.Listing
	itemErr   error
	itemCalls int
}

func (f *fakeSrc) Search(p source.SearchParams) (source.Page, error) {
	return f.page, nil
}

func (f *fakeSrc) Item(u string) (model.Listing, error) {
	f.itemCalls++
	if f.itemErr != nil {
		return model.Listing{}, f.itemErr
	}
	if l, ok := f.items[u]; ok {
		return l, nil
	}
	return model.Listing{}, fmt.Errorf("нет объявления %s", u)
}

func (f *fakeSrc) Fetch() ([]model.Listing, error) { return nil, nil }

func (f *fakeSrc) Close() {}

func baseConfig(t *testing.T) config.Config {
	t.Helper()
	c := config.Default()
	c.DelaySec = 0
	c.EnrichDelayMS = 0
	c.StatePath = filepath.Join(t.TempDir(), "state.json")
	return c
}

func hero9Page(n int) []model.Listing {
	out := make([]model.Listing, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, model.Listing{
			ID:    fmt.Sprintf("h%d", i),
			Title: "GoPro HERO9 Black",
			Price: 20000,
			URL:   fmt.Sprintf("https://avito.ru/%d", i),
		})
	}
	return out
}

func TestBaselineFillsSeenAndBuilds(t *testing.T) {
	cfg := baseConfig(t)
	src := &fakeSrc{page: source.Page{Listings: hero9Page(100), Total: 100, SiteTotal: 3207}}
	st := store.New()

	res := Run(cfg, st, src, true)

	if !res.Full {
		t.Fatal("ожидался полный сбор")
	}
	if len(st.Seen) != 100 {
		t.Fatalf("seen=%d, ожидалось 100", len(st.Seen))
	}
	if st.Baselines["HERO9"].Count != 100 {
		t.Fatalf("baseline HERO9: %+v", st.Baselines["HERO9"])
	}
	if len(res.Deals) != 0 {
		t.Fatalf("на baseline сделок быть не должно: %+v", res.Deals)
	}
	if res.SiteTotal != 3207 {
		t.Fatalf("site_total=%d", res.SiteTotal)
	}
}

func TestScanDoesNotReportAllAsNew(t *testing.T) {
	cfg := baseConfig(t)
	src := &fakeSrc{page: source.Page{Listings: hero9Page(100), Total: 100, SiteTotal: 3207}}
	st := store.New()

	Run(cfg, st, src, true)
	res := Run(cfg, st, src, false)

	if res.Full {
		t.Fatal("второй проход не должен быть полным")
	}
	if res.NewIDs != 0 {
		t.Fatalf("новых %d, ожидалось 0", res.NewIDs)
	}
}

func TestVerifyRejectsBrokenDescription(t *testing.T) {
	cfg := baseConfig(t)
	cfg.VerifyDeals = true
	st := store.New()
	st.FetchedAt = time.Now().Unix()
	st.Baselines["HERO9"] = stats.Range{Model: "HERO9", Low: 15000, Median: 20000, High: 25000, Count: 20}

	l := model.Listing{ID: "x", Title: "GoPro HERO9", Price: 5000, URL: "https://avito.ru/x"}
	src := &fakeSrc{
		page:  source.Page{Listings: []model.Listing{l}, Total: 10},
		items: map[string]model.Listing{"https://avito.ru/x": {ID: "x", Title: "GoPro HERO9", Price: 5000, Desc: "не включается"}},
	}

	res := Run(cfg, st, src, false)
	if len(res.Deals) != 0 {
		t.Fatalf("сломанная камера не должна быть сделкой: %+v", res.Deals)
	}
	if res.NewIDs != 1 {
		t.Fatalf("NewIDs=%d", res.NewIDs)
	}
}

func TestVerifyAcceptsGoodDeal(t *testing.T) {
	cfg := baseConfig(t)
	cfg.VerifyDeals = true
	st := store.New()
	st.FetchedAt = time.Now().Unix()
	st.Baselines["HERO9"] = stats.Range{Model: "HERO9", Low: 15000, Median: 20000, High: 25000, Count: 20}

	l := model.Listing{ID: "x", Title: "GoPro HERO9", Price: 5000, URL: "https://avito.ru/x"}
	src := &fakeSrc{
		page:  source.Page{Listings: []model.Listing{l}, Total: 10},
		items: map[string]model.Listing{"https://avito.ru/x": {ID: "x", Title: "GoPro HERO9", Price: 5000, Desc: "всё работает"}},
	}

	res := Run(cfg, st, src, false)
	if len(res.Deals) != 1 {
		t.Fatalf("сделок %d, ожидалась 1", len(res.Deals))
	}
	if len(res.Drops) != 0 {
		t.Fatalf("новая сделка не должна дублироваться как снижение: %+v", res.Drops)
	}
	if res.Deals[0].Model != "HERO9" {
		t.Fatalf("модель %q", res.Deals[0].Model)
	}
}

func TestEnrichStopsAfterFiveErrors(t *testing.T) {
	cfg := baseConfig(t)
	cfg.EnrichUnknown = true
	cfg.EnrichMax = 100
	cfg.EnrichDelayMS = 0

	st := store.New()
	var list []model.Listing
	for i := 0; i < 20; i++ {
		list = append(list, model.Listing{
			ID: fmt.Sprintf("u%d", i), Title: "GoPro Hero", Price: 5000,
			URL: fmt.Sprintf("https://avito.ru/u%d", i),
		})
	}
	src := &fakeSrc{itemErr: errors.New("источник отказал")}
	f := filter{model: map[string]string{}}

	unknown := enrichUnknown(cfg, st, src, list, &f)
	if src.itemCalls != 5 {
		t.Fatalf("запросов к объявлениям %d, ожидалось 5 (предохранитель)", src.itemCalls)
	}
	if len(unknown) != len(list) {
		t.Fatalf("unknown=%d, ожидалось %d", len(unknown), len(list))
	}
}

func TestEnrichDoesNotStopOnParseErrors(t *testing.T) {
	cfg := baseConfig(t)
	cfg.EnrichUnknown = true
	cfg.EnrichMax = 100
	cfg.EnrichDelayMS = 0

	st := store.New()
	var list []model.Listing
	for i := 0; i < 25; i++ {
		list = append(list, model.Listing{
			ID: fmt.Sprintf("p%d", i), Title: "GoPro Hero", Price: 5000,
			URL: fmt.Sprintf("https://avito.ru/p%d", i),
		})
	}
	// Страница без цены — это не блокировка: такие объявления просто
	// остаются без модели, обогащение должно продолжиться.
	src := &fakeSrc{itemErr: errors.New("объявление: не найдена цена")}
	f := filter{model: map[string]string{}}

	unknown := enrichUnknown(cfg, st, src, list, &f)
	if src.itemCalls != 25 {
		t.Fatalf("запросов к объявлениям %d, ожидалось 25", src.itemCalls)
	}
	if len(unknown) != len(list) {
		t.Fatalf("unknown=%d, ожидалось %d", len(unknown), len(list))
	}

	// Объявление без цены кэшируется: второй проход не должен снова
	// открывать те же 25 страниц.
	f2 := filter{model: map[string]string{}}
	unknown = enrichUnknown(cfg, st, src, list, &f2)
	if src.itemCalls != 25 {
		t.Fatalf("повторный проход открыл страницы: запросов %d", src.itemCalls)
	}
	if len(unknown) != 0 {
		t.Fatalf("повторный проход: unknown=%d, ожидалось 0 (уже проверены)", len(unknown))
	}
}

func TestIncompleteBaselineKeepsOld(t *testing.T) {
	cfg := baseConfig(t)
	st := store.New()
	st.Baselines["HERO9"] = stats.Range{Model: "HERO9", Median: 15000, Count: 100}
	st.SiteTotal = 3000
	st.FetchedAt = 1000

	// Пустая выдача = проверка Avito: сбор оборвался, старые цены нужны.
	res := Run(cfg, st, &fakeSrc{page: source.Page{}}, true)
	if res.Err == nil {
		t.Fatal("ожидалась ошибка неполного сбора")
	}
	if got := st.Baselines["HERO9"].Median; got != 15000 {
		t.Fatalf("старые цены затёрты: медиана %d", got)
	}
	if st.FetchedAt != 1000 {
		t.Fatalf("дата полного сбора сдвинулась: %d", st.FetchedAt)
	}
}

func TestReportWritesUnknown(t *testing.T) {
	cfg := baseConfig(t)
	res := Result{Fetched: 10, Working: 9, Unknown: 1, UnknownList: []model.Listing{
		{ID: "u1", Title: "GoPro без модели", Price: 3000},
	}}
	models := map[string]string{"h1": "HERO9"}
	work := []model.Listing{{ID: "h1", Title: "GoPro HERO9", Price: 20000}}

	if err := WriteReport(cfg, res, work, models); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(cfg.StatePath)
	if _, err := os.Stat(filepath.Join(dir, "unknown.txt")); err != nil {
		t.Fatalf("unknown.txt: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "latest.json"))
	if err != nil {
		t.Fatalf("latest.json: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if got["fetched"] != float64(10) || got["unknown"] != float64(1) {
		t.Fatalf("latest.json: %s", b)
	}
}
