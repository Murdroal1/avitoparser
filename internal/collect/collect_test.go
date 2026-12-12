package collect

import (
	"fmt"
	"testing"

	"goprowatch/internal/config"
	"goprowatch/internal/model"
	"goprowatch/internal/source"
)

type fakeSource struct {
	pages map[string]source.Page
	reqs  []source.SearchParams
	items map[string]model.Listing
}

func (f *fakeSource) Search(p source.SearchParams) (source.Page, error) {
	f.reqs = append(f.reqs, p)
	key := fmt.Sprintf("%d:%d:%d", p.PriceMin, p.PriceMax, p.Page)
	if pg, ok := f.pages[key]; ok {
		return pg, nil
	}
	return source.Page{}, nil
}

func (f *fakeSource) Item(u string) (model.Listing, error) {
	if l, ok := f.items[u]; ok {
		return l, nil
	}
	return model.Listing{}, fmt.Errorf("нет объявления %s", u)
}

func (f *fakeSource) Fetch() ([]model.Listing, error) { return nil, nil }

func (f *fakeSource) Close() {}

func lst(id string, price int) model.Listing {
	return model.Listing{ID: id, Title: "GoPro HERO9", Price: price, URL: "https://avito.ru/" + id}
}

func testConfig() config.Config {
	c := config.Default()
	c.DelaySec = 0
	return c
}

func TestFullSplitsWhenCapped(t *testing.T) {
	f := &fakeSource{pages: map[string]source.Page{
		"0:200000:1":      {Total: 1500, Listings: []model.Listing{lst("root", 10000)}},
		"0:100000:1":      {Total: 60, Listings: []model.Listing{lst("a", 1000), lst("b", 2000)}},
		"0:100000:2":      {Total: 60, Listings: []model.Listing{lst("c", 3000)}},
		"100001:200000:1": {Total: 60, Listings: []model.Listing{lst("d", 150000)}},
		"100001:200000:2": {Total: 60, Listings: []model.Listing{lst("e", 160000)}},
	}}

	res := Full(f, testConfig())
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(res.Listings) != 5 {
		t.Fatalf("собрано %d, ожидалось 5: %+v", len(res.Listings), res.Listings)
	}
	if len(res.Shards) != 2 {
		t.Fatalf("диапазонов %d, ожидалось 2: %+v", len(res.Shards), res.Shards)
	}
	if res.Shards[0].Lo != 0 || res.Shards[0].Hi != 100000 || res.Shards[1].Lo != 100001 {
		t.Fatalf("границы диапазонов: %+v", res.Shards)
	}
	for _, r := range f.reqs {
		if r.PriceMin == 0 && r.PriceMax == 200000 && r.Page > 1 {
			t.Fatalf("корневой диапазон не должен листать страницы: %+v", r)
		}
	}
}

func TestFullDedupAndFallback(t *testing.T) {
	f := &fakeSource{pages: map[string]source.Page{
		"0:200000:1": {Listings: []model.Listing{lst("x", 1000), lst("y", 2000)}},
		"0:200000:2": {Listings: []model.Listing{lst("y", 2000), lst("z", 3000)}},
		"0:200000:3": {},
	}}
	res := Full(f, testConfig())
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(res.Listings) != 3 {
		t.Fatalf("собрано %d, ожидалось 3", len(res.Listings))
	}
	if len(res.Shards) != 1 {
		t.Fatalf("диапазонов %d, ожидался 1: %+v", len(res.Shards), res.Shards)
	}
}

func TestFullSplitsOnPage30(t *testing.T) {
	f := &fakeSource{pages: map[string]source.Page{}}
	for p := 1; p <= 30; p++ {
		n := 1
		if p == 30 {
			n = 50 // полная 30-я страница = упор в потолок
		}
		var list []model.Listing
		for i := 0; i < n; i++ {
			list = append(list, lst(fmt.Sprintf("p%d_%d", p, i), p*1000))
		}
		f.pages[fmt.Sprintf("0:200000:%d", p)] = source.Page{Listings: list}
	}
	// Дочерние диапазоны отдают по одной пустой странице.
	res := Full(f, testConfig())
	if res.Err != nil {
		t.Fatal(res.Err)
	}
	if len(res.Shards) != 2 {
		t.Fatalf("диапазонов %d, ожидалось 2 (родитель разбит): %+v", len(res.Shards), res.Shards)
	}
	childSeen := 0
	for _, r := range f.reqs {
		if r.PriceMax == 100000 && r.Page == 1 {
			childSeen++
		}
		if r.PriceMin == 100001 && r.Page == 1 {
			childSeen++
		}
	}
	if childSeen < 2 {
		t.Fatalf("дети не запрошены: %+v", f.reqs)
	}
}

func TestFullEmptyRootIsError(t *testing.T) {
	f := &fakeSource{pages: map[string]source.Page{
		"0:200000:1": {},
	}}
	res := Full(f, testConfig())
	if res.Err == nil {
		t.Fatal("пустой корень должен считаться ошибкой (проверка Avito)")
	}
	if len(res.Listings) != 0 || len(res.Shards) != 0 {
		t.Fatalf("собрано %d, диапазонов %d", len(res.Listings), len(res.Shards))
	}
}

func TestRecentScansAllPagesAndCountsNew(t *testing.T) {
	seen := map[string]int64{"s1": 1, "s2": 1, "s3": 1}
	f := &fakeSource{pages: map[string]source.Page{
		// Первые две страницы целиком известны — раньше скан здесь
		// останавливался и рапортовал «новых 0», пропуская страницу 3.
		"0:0:1": {Listings: []model.Listing{lst("s1", 3000), lst("s2", 4000)}},
		"0:0:2": {Listings: []model.Listing{lst("s3", 5000)}},
		"0:0:3": {Listings: []model.Listing{lst("n1", 6000)}},
	}}
	cfg := testConfig()
	cfg.ScanPages = 3
	cfg.Sort = "104"

	res, err := Recent(f, cfg, seen)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Listings) != 4 {
		t.Fatalf("получено %d объявлений, ожидалось 4", len(res.Listings))
	}
	if res.Pages != 3 {
		t.Fatalf("прочитано страниц %d, ожидалось 3", res.Pages)
	}
	if res.Checked != 4 {
		t.Fatalf("проверено %d, ожидалось 4", res.Checked)
	}
	if len(res.NewIDs) != 1 || !res.NewIDs["n1"] {
		t.Fatalf("новые: %+v, ожидался n1", res.NewIDs)
	}
	page3 := false
	for _, r := range f.reqs {
		if r.Page == 3 {
			page3 = true
		}
		if r.Sort != "104" {
			t.Fatalf("сортировка не 104: %+v", r)
		}
	}
	if !page3 {
		t.Fatalf("страница 3 не запрошена: %+v", f.reqs)
	}
}

func TestRecentStopsOnEmptyPage(t *testing.T) {
	f := &fakeSource{pages: map[string]source.Page{
		"0:0:1": {Listings: []model.Listing{lst("a", 1000)}},
		"0:0:2": {},
		"0:0:3": {Listings: []model.Listing{lst("b", 2000)}},
	}}
	cfg := testConfig()
	cfg.ScanPages = 3

	res, err := Recent(f, cfg, map[string]int64{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Pages != 1 || len(res.Listings) != 1 {
		t.Fatalf("после пустой страницы должны остановиться: pages=%d, listings=%d", res.Pages, len(res.Listings))
	}
}
