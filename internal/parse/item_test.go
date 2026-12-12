package parse

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readTestdata(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestCounts(t *testing.T) {
	doc := readTestdata(t, "counts.html")
	if got := ResultCount(doc); got != 1500 {
		t.Fatalf("ResultCount=%d", got)
	}
	// Живая страница 2026-12-07: число в data-marker="page-title/count",
	// а не в тексте «Найдено N объявлений».
	if got := SiteCount(doc); got != 2907 {
		t.Fatalf("SiteCount=%d", got)
	}
}

func TestSiteCountFallbackText(t *testing.T) {
	doc := `<div>Найдено 3&nbsp;207 объявлений</div>`
	if got := SiteCount(doc); got != 3207 {
		t.Fatalf("SiteCount=%d", got)
	}
}

func TestItemJSONLD(t *testing.T) {
	doc := readTestdata(t, "item_jsonld.html")
	l, err := Item(doc)
	if err != nil {
		t.Fatal(err)
	}
	if l.Title != "GoPro HERO10 Black" || l.Price != 16800 {
		t.Fatalf("%+v", l)
	}
	if !strings.Contains(l.Desc, "всё работает") {
		t.Fatalf("desc=%q", l.Desc)
	}
	if l.Location != "Москва, м. Тверская" || l.Seller != "Иван" {
		t.Fatalf("%+v", l)
	}
}

func TestItemWithoutPriceFails(t *testing.T) {
	if _, err := Item(`<html><h1>GoPro</h1></html>`); err == nil {
		t.Fatal("ожидалась ошибка")
	}
}
