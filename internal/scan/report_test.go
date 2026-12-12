package scan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"goprowatch/internal/config"
	"goprowatch/internal/model"
)

func testReportConfig(t *testing.T) config.Config {
	t.Helper()
	dir := t.TempDir()
	cfg := config.Default()
	cfg.StatePath = filepath.Join(dir, "state.json")
	return cfg
}

// Неудачный полный сбор (0 объявлений) не должен стирать витрину:
// иначе одна блокировка Avito оставляет человека без предложений.
func TestWriteReportKeepsOldOnEmptyRun(t *testing.T) {
	cfg := testReportConfig(t)

	good := Report{
		Fetched:   2,
		SiteTotal: 2943,
		Listings: []ListingReport{
			{ID: "1", Title: "GoPro HERO4", Price: 4000},
			{ID: "2", Title: "GoPro HERO7", Price: 12000},
		},
	}
	if err := SaveReport(cfg, good); err != nil {
		t.Fatal(err)
	}

	// Сбор упал: объявлений ноль.
	failed := Result{Fetched: 0, SiteTotal: 2943, Err: os.ErrDeadlineExceeded}
	if err := WriteReport(cfg, failed, nil, nil); err != nil {
		t.Fatal(err)
	}

	b, err := os.ReadFile(filepath.Join(filepath.Dir(cfg.StatePath), "latest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rep Report
	if err := json.Unmarshal(b, &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.Listings) != 2 || rep.Fetched != 2 {
		t.Fatalf("прежний отчёт потерян: fetched=%d listings=%d", rep.Fetched, len(rep.Listings))
	}
	if rep.SiteTotal != 2943 {
		t.Fatalf("site_total = %d", rep.SiteTotal)
	}
}

// Пустой отчёт при отсутствии прежнего сохраняется как есть — это не ошибка.
func TestWriteReportEmptyWithoutPrevious(t *testing.T) {
	cfg := testReportConfig(t)
	if err := WriteReport(cfg, Result{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(cfg.StatePath), "latest.json")); err != nil {
		t.Fatalf("отчёт не создан: %v", err)
	}
}

// Сбор с объявлениями заменяет прежний отчёт целиком.
func TestWriteReportReplacesWithFresh(t *testing.T) {
	cfg := testReportConfig(t)
	old := Report{Fetched: 1, Listings: []ListingReport{{ID: "old"}}}
	if err := SaveReport(cfg, old); err != nil {
		t.Fatal(err)
	}

	work := []model.Listing{{ID: "new", Title: "GoPro HERO9", Price: 30000}}
	models := map[string]string{"new": "HERO9"}
	if err := WriteReport(cfg, Result{Fetched: 1, SiteTotal: 10}, work, models); err != nil {
		t.Fatal(err)
	}

	b, _ := os.ReadFile(filepath.Join(filepath.Dir(cfg.StatePath), "latest.json"))
	var rep Report
	if err := json.Unmarshal(b, &rep); err != nil {
		t.Fatal(err)
	}
	if len(rep.Listings) != 1 || rep.Listings[0].ID != "new" {
		t.Fatalf("отчёт не обновлён: %+v", rep.Listings)
	}
}
