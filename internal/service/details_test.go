package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"goprowatch/internal/config"
	"goprowatch/internal/scan"
	"goprowatch/internal/stats"
	"goprowatch/internal/store"
)

// TestOfferDetailsFromCache проверяет экран объявления без сети: описание
// берётся из кэша, а диапазон и оценка считаются по состоянию.
func TestOfferDetailsFromCache(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.StatePath = filepath.Join(dir, "state.json")
	cfgPath := filepath.Join(dir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	st := store.New()
	st.Baselines["HERO13"] = stats.Range{
		Model: "HERO13", Low: 27000, Median: 31990, High: 35945, Count: 491,
	}
	if err := st.Save(cfg.StatePath); err != nil {
		t.Fatal(err)
	}

	rep := scan.Report{
		SiteTotal: 100, Fetched: 90, Working: 80, Updated: 1,
		Listings: []scan.ListingReport{{
			ID: "x", Title: "GoPro HERO13 Black", Price: 15000, Model: "HERO13",
			URL: "https://www.avito.ru/x", Location: "Москва",
		}},
	}
	repJSON, _ := json.Marshal(rep)
	if err := os.WriteFile(filepath.Join(dir, "latest.json"), repJSON, 0o644); err != nil {
		t.Fatal(err)
	}

	cache := map[string]cachedDetail{
		"x": {
			Title:       "GoPro HERO13 Black",
			Description: "Камера в отличном состоянии, всё работает, полный комплект",
			Seller:      "Иван",
			Location:    "Москва",
			Price:       15000,
		},
	}
	cacheJSON, _ := json.Marshal(cache)
	if err := os.WriteFile(filepath.Join(dir, "details.json"), cacheJSON, 0o644); err != nil {
		t.Fatal(err)
	}

	s := New(cfgPath)
	d, err := s.OfferDetails("x")
	if err != nil {
		t.Fatal(err)
	}
	if d.Description == "" || d.DescError != "" {
		t.Fatalf("описание: %q, ошибка: %q", d.Description, d.DescError)
	}
	if d.Median != 31990 || d.Discount != 53 {
		t.Fatalf("медиана=%d, скидка=%d%% — ожидалось 31990 и 53%%", d.Median, d.Discount)
	}
	if d.Verdict != "Выглядит выгодно" {
		t.Fatalf("вердикт %q при риске %d", d.Verdict, d.RiskScore)
	}
}

func TestOffersHideRepairFromDescription(t *testing.T) {
	dir := t.TempDir()
	cfg := config.Default()
	cfg.StatePath = filepath.Join(dir, "state.json")
	cfgPath := filepath.Join(dir, "config.json")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	st := store.New()
	st.Baselines["HERO13"] = stats.Range{Model: "HERO13", Low: 27000, Median: 31990, High: 35945, Count: 491}
	if err := st.Save(cfg.StatePath); err != nil {
		t.Fatal(err)
	}

	rep := scan.Report{Listings: []scan.ListingReport{
		{ID: "repair", Title: "GoPro HERO13 Black", Price: 15000, Model: "HERO13", URL: "https://www.avito.ru/repair"},
		{ID: "clean", Title: "GoPro HERO13 Black", Price: 17000, Model: "HERO13", URL: "https://www.avito.ru/clean"},
		{ID: "sold", Title: "GoPro HERO13 Black", Price: 16000, Model: "HERO13", URL: "https://www.avito.ru/sold"},
	}}
	repJSON, _ := json.Marshal(rep)
	if err := os.WriteFile(filepath.Join(dir, "latest.json"), repJSON, 0o644); err != nil {
		t.Fatal(err)
	}

	cache := map[string]cachedDetail{
		"repair": {Description: "Продаю камеру, требует ремонта: включается, но изображения нет", Checked: 1},
		"clean":  {Description: "Всё работает, полный комплект", Seller: "Иван", Checked: 1},
		"sold":   {Rejected: true, Checked: 1},
	}
	cacheJSON, _ := json.Marshal(cache)
	if err := os.WriteFile(filepath.Join(dir, "details.json"), cacheJSON, 0o644); err != nil {
		t.Fatal(err)
	}

	s := New(cfgPath)
	offers := s.Offers()
	if len(offers) != 1 || offers[0].ID != "clean" {
		t.Fatalf("ожидалось одно предложение clean, получено %+v", offers)
	}
	if !offers[0].Verified {
		t.Fatal("проверенное предложение должно быть помечено")
	}
}

func TestAnalyzeRiskyOffer(t *testing.T) {
	d := OfferDetails{
		Title:       "GoPro HERO9",
		Price:       5000,
		Median:      20000,
		Floor:       13000,
		Description: "не включается, продаю на запчасти",
	}
	verdict, risk, value, notes := analyzeOffer(d)
	if verdict != "Высокий риск" {
		t.Fatalf("вердикт %q, ожидался «Высокий риск»", verdict)
	}
	if risk < 55 {
		t.Fatalf("риск %d, ожидался >= 55", risk)
	}
	if value != 75 {
		t.Fatalf("выгода %d%%, ожидалось 75%%", value)
	}
	if len(notes) < 2 {
		t.Fatalf("замечаний %d, ожидалось минимум 2", len(notes))
	}
}

func TestAnalyzeCleanOffer(t *testing.T) {
	d := OfferDetails{
		Title:       "GoPro HERO12 Black",
		Price:       19000,
		Median:      24990,
		Floor:       16244,
		Description: "Всё работает, полный комплект, коробка и зарядка",
		Seller:      "Мария",
	}
	verdict, risk, _, _ := analyzeOffer(d)
	if risk != 0 {
		t.Fatalf("риск %d, ожидался 0", risk)
	}
	if verdict != "Выглядит выгодно" {
		t.Fatalf("вердикт %q", verdict)
	}
}
