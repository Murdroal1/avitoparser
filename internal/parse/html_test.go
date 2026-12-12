package parse

import "testing"

// Разметка повторяет живую страницу 2026-12-07: в ссылке есть
// query-строка, цена лежит в itemprop="price", а item-location пустой.
const card = `<div class="root" data-marker="item" data-item-id="8440174210" itemtype="http://schema.org/Product">
  <a itemprop="url" title="GoPro Hero 4 Black в Москве" data-marker="item-title" href="/moskva/audio_i_video/gopro_hero_4_black_8440174210?slocation=621540&amp;context=H4sIAAAA">
    <span>GoPro Hero 4 Black</span></a>
  <p data-marker="item-price"><meta itemprop="price" content="4500">
    <span data-marker="item-price-value">4&nbsp;500<!-- -->&nbsp;₽</span></p>
  <div data-marker="item-location"></div>
</div>`

const card2 = `<div data-marker="item" data-item-id="8466032711">
  <a href="/spb/audio_i_video/gopro_hero_7_8466032711" data-marker="item-title" title="GoPro HERO7 black"></a>
  <meta data-marker="item-price-value" content="12500">
</div>`

func TestHTML(t *testing.T) {
	doc := `<html><body>` + card + card2 + `</body></html>`
	got := HTML(doc, "https://www.avito.ru")

	if len(got) != 2 {
		t.Fatalf("получено %d объявлений, ожидалось 2", len(got))
	}

	a := got[0]
	if a.ID != "8440174210" {
		t.Errorf("ID = %q", a.ID)
	}
	if a.Title != "GoPro Hero 4 Black" {
		t.Errorf("Title = %q", a.Title)
	}
	if a.Price != 4500 {
		t.Errorf("Price = %d, ожидалось 4500", a.Price)
	}
	if a.URL != "https://www.avito.ru/moskva/audio_i_video/gopro_hero_4_black_8440174210" {
		t.Errorf("URL = %q (query-строка должна отбрасываться)", a.URL)
	}

	b := got[1]
	if b.Title != "GoPro HERO7 black" {
		t.Errorf("заголовок из title= = %q", b.Title)
	}
	if b.Price != 12500 {
		t.Errorf("Price = %d", b.Price)
	}
}

func TestHTMLEmpty(t *testing.T) {
	if got := HTML(`<html><body>нет объявлений</body></html>`, "https://www.avito.ru"); len(got) != 0 {
		t.Errorf("ожидалось 0 объявлений, получено %d", len(got))
	}
}

func TestHTMLDeduplicates(t *testing.T) {
	doc := card + card
	if got := HTML(doc, "https://www.avito.ru"); len(got) != 1 {
		t.Errorf("дубликат не отфильтрован: %d", len(got))
	}
}
