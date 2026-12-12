package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultFullScanValues(t *testing.T) {
	c := Default()
	if c.ScanPages != 3 || c.Sort != "104" || c.ShardLimit != 1500 || c.PriceMax != 200000 {
		t.Fatalf("поиск: %+v", c)
	}
	if c.MinSamples != 15 || c.MinPrice != 1000 || c.BaselineHours != 720 {
		t.Fatalf("пороги: %+v", c)
	}
	if c.IntervalMinutes != 120 || c.SeenTTLDays != 45 || c.PriceWatchPerRun != 30 {
		t.Fatalf("расписание: %+v", c)
	}
	if !c.VerifyDeals || !c.EnrichUnknown || c.EnrichMax != 600 {
		t.Fatalf("проверки: %+v", c)
	}
}

func TestLoadFillsNewDefaults(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	if err := os.WriteFile(path, []byte(`{"mode":"browser"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if c.Sort != "104" || c.ScanPages != 3 || c.PriceWatchPerRun != 30 {
		t.Fatalf("новые поля не заполнены: %+v", c)
	}
}
