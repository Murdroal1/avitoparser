package scan

import (
	"testing"
	"time"

	"goprowatch/internal/config"
	"goprowatch/internal/model"
	"goprowatch/internal/stats"
	"goprowatch/internal/store"
)

func TestPrepareFilters(t *testing.T) {
	list := []model.Listing{
		{ID: "1", Title: "GoPro Hero 4 Black", Price: 4500},
		{ID: "2", Title: "GoPro Hero 4 на запчасти", Price: 500},
		{ID: "3", Title: "Xiaomi Yi", Price: 2000},
		{ID: "4", Title: "GoPro", Price: 3000}, // модель не определена
		{ID: "5", Title: "GoPro Hero 7", Desc: "не включается", Price: 1000},
	}
	f := prepare(list)

	if len(f.work) != 1 {
		t.Fatalf("рабочих объявлений %d, ожидалось 1: %+v", len(f.work), f.work)
	}
	if f.model["1"] != "HERO4" {
		t.Errorf("модель первого объявления = %q", f.model["1"])
	}
}

func TestDealDetection(t *testing.T) {
	cfg := config.Default()
	cfg.MinSamples = 3
	cfg.DealRatio = 0.65

	st := store.New()
	st.Baselines["HERO4"] = stats.Range{Model: "HERO4", Low: 4000, Median: 5000, High: 6000, Count: 10}

	f := prepare([]model.Listing{
		{ID: "cheap", Title: "GoPro Hero 4", Price: 3000},
		{ID: "normal", Title: "GoPro Hero 4", Price: 4800},
	})

	now := time.Now().Unix()
	var deals []Deal
	for _, l := range f.work {
		if _, ok := st.Seen[l.ID]; ok {
			continue
		}
		r := st.Baselines[f.model[l.ID]]
		if l.Price <= r.Floor(cfg.DealRatio) {
			deals = append(deals, Deal{Listing: l, Model: f.model[l.ID], Range: r, Saving: r.Median - l.Price})
		}
		st.Seen[l.ID] = now
	}

	if len(deals) != 1 {
		t.Fatalf("найдено %d выгодных, ожидалось 1", len(deals))
	}
	if deals[0].Listing.ID != "cheap" {
		t.Errorf("выгодным признано %q", deals[0].Listing.ID)
	}
	if deals[0].Saving != 2000 {
		t.Errorf("экономия = %d, ожидалось 2000", deals[0].Saving)
	}
}

func TestFormatMoney(t *testing.T) {
	cases := map[int]string{
		500:     "500 ₽",
		4500:    "4 500 ₽",
		12000:   "12 000 ₽",
		1234567: "1 234 567 ₽",
	}
	for in, want := range cases {
		if got := money(in); got != want {
			t.Errorf("money(%d) = %q, ожидалось %q", in, got, want)
		}
	}
}
