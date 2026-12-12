package source

import (
	"strings"
	"testing"
)

func TestSearchURLVariant(t *testing.T) {
	a := NewAvito(nil, []string{"all"}, "", "", "gopro", 3, 0)

	sorted := a.SearchURLVariant(VariantSorted, "all", 1, "104", 0, 0)
	if !strings.Contains(sorted, "s=104") || !strings.Contains(sorted, "q=gopro") {
		t.Fatalf("обычная ссылка потеряла сортировку или запрос: %s", sorted)
	}

	noSort := a.SearchURLVariant(VariantDefault, "all", 1, "104", 0, 0)
	if strings.Contains(noSort, "s=104") {
		t.Fatalf("в ссылке без сортировки остался s=104: %s", noSort)
	}
	if !strings.Contains(noSort, "q=gopro") {
		t.Fatalf("ссылка без сортировки потеряла запрос: %s", noSort)
	}

	noQuery := a.SearchURLVariant(VariantNoQuery, "all", 1, "104", 0, 0)
	if strings.Contains(noQuery, "q=gopro") {
		t.Fatalf("в ссылке без q остался запрос: %s", noQuery)
	}
	if !strings.Contains(noQuery, "s=104") {
		t.Fatalf("ссылка без q потеряла сортировку: %s", noQuery)
	}
}

func TestWithoutQueryOnlyForBrandSlug(t *testing.T) {
	a := NewAvito(nil, nil, "", "", "iphone 13", 1, 0)
	// Человек дал ссылку без слага бренда: убирать q нельзя, иначе
	// получится совсем другая выдача.
	a.SetSearchURL("https://www.avito.ru/moskva/telefony?q=iphone+13")
	got := a.SearchURLVariant(VariantNoQuery, "", 1, "104", 0, 0)
	if !strings.Contains(got, "q=iphone") {
		t.Fatalf("q удалён из чужой ссылки: %s", got)
	}
}

func TestBlockReasonIgnoresCaptchaInScripts(t *testing.T) {
	normal := `<html><head><title>Авито — Объявления на сайте Авито</title></head>` +
		`<body><script>var captcha="hcaptcha";</script><div data-marker="item">GoPro</div></body></html>`
	if got := blockReason(normal); got != "" {
		t.Fatalf("обычная страница принята за блокировку: %q", got)
	}

	firewall := `<html><head><title>Доступ ограничен: проблема с IP</title></head>` +
		`<body>Доступ ограничен: проблема с IP</body></html>`
	if got := blockReason(firewall); got == "" {
		t.Fatal("заглушка с проверкой IP не распознана")
	}

	robot := `<html><head><title>Авито</title></head><body>Подтвердите, что вы не робот</body></html>`
	if got := blockReason(robot); got == "" {
		t.Fatal("проверка на робота не распознана")
	}
}
