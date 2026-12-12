package parse

import "testing"

// Реалистичный фрагмент ответа Avito: цена бывает вложенной и строкой.
const payload = `{
  "items": [
    {
      "id": 111,
      "title": "GoPro Hero 4 Black",
      "priceDetailed": {"value": 4500, "string": "4 500 ₽"},
      "urlPath": "/moskva/audio_i_video/gopro_hero_4_111",
      "sellerName": "Иван",
      "location": "Москва"
    },
    {
      "id": "222",
      "title": "GoPro Hero 7 black",
      "price": "7 500 ₽",
      "url": "https://www.avito.ru/item/222",
      "description": "полный комплект"
    },
    {
      "id": 333,
      "title": "GoPro Hero 9",
      "priceDetailed": {"value": 0}
    },
    {
      "title": "без id"
    }
  ]
}`

func TestListings(t *testing.T) {
	got, err := Listings([]byte(payload), "https://www.avito.ru")
	if err != nil {
		t.Fatalf("ошибка разбора: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("получено %d объявлений, ожидалось 2: %+v", len(got), got)
	}

	first := got[0]
	if first.ID != "111" || first.Price != 4500 {
		t.Errorf("первое объявление: %+v", first)
	}
	if first.URL != "https://www.avito.ru/moskva/audio_i_video/gopro_hero_4_111" {
		t.Errorf("относительный URL не достроен: %q", first.URL)
	}
	if first.Seller != "Иван" || first.Location != "Москва" {
		t.Errorf("продавец/город: %+v", first)
	}

	second := got[1]
	if second.Price != 7500 {
		t.Errorf("цена из строки разобрана как %d, ожидалось 7500", second.Price)
	}
	if second.Desc != "полный комплект" {
		t.Errorf("описание: %q", second.Desc)
	}
}

func TestListingsEmbeddedHTML(t *testing.T) {
	html := `<html><body><script>window.__initialData__ = ` + payload + `;</script></body></html>`
	got, err := Listings([]byte(html), "https://www.avito.ru")
	if err != nil {
		t.Fatalf("ошибка разбора вложенного JSON: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("получено %d объявлений, ожидалось 2", len(got))
	}
}

func TestListingsEmpty(t *testing.T) {
	got, err := Listings([]byte(`{"too-many-requests":{}}`), "https://www.avito.ru")
	if err != nil {
		t.Fatalf("не должно быть ошибки: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("получено %d объявлений, ожидалось 0", len(got))
	}
}

func TestMoney(t *testing.T) {
	cases := map[string]int{
		"4 500 ₽":    4500,
		"12 000 руб": 12000,
		"79":         79,
		"нет цены":   0,
	}
	for in, want := range cases {
		if got := money(in); got != want {
			t.Errorf("money(%q) = %d, ожидалось %d", in, got, want)
		}
	}
}
