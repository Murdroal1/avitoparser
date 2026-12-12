package scan

import (
	"errors"
	"fmt"
	"testing"

	"goprowatch/internal/config"
	"goprowatch/internal/model"
	"goprowatch/internal/stats"
	"goprowatch/internal/store"
)

func TestBuildWatchRange(t *testing.T) {
	st := store.New()
	st.Baselines["HERO9"] = stats.Range{Model: "HERO9", Low: 13000, Median: 15000, High: 18000, Count: 20}
	cfg := config.Default()
	work := []model.Listing{
		{ID: "a", Price: 9000},  // уже сделка (ниже порога) — не в вотчлист
		{ID: "b", Price: 14000}, // в диапазоне floor < price ≤ Q3
		{ID: "c", Price: 25000}, // выше Q3 — нет
	}
	models := map[string]string{"a": "HERO9", "b": "HERO9", "c": "HERO9"}
	buildWatch(st, work, models, cfg)
	if len(st.Watch) != 1 {
		t.Fatalf("watch=%d, ожидалось 1: %+v", len(st.Watch), st.Watch)
	}
	if _, ok := st.Watch["a"]; ok {
		t.Fatal("уже-сделка не должна попадать в вотчлист")
	}
	if _, ok := st.Watch["c"]; ok {
		t.Fatal("дорогое объявление не должно попасть в вотчлист")
	}
}

func TestCheckWatchNotifiesDropOnce(t *testing.T) {
	st := store.New()
	st.Baselines["HERO9"] = stats.Range{Model: "HERO9", Median: 15000, High: 18000, Count: 20}
	st.Seen["a"] = 1
	st.Watch["a"] = store.Watch{URL: "u", Model: "HERO9", Price: 15000}
	cfg := config.Default()
	cfg.PriceCheckDelayMS = 0
	src := &fakeSrc{items: map[string]model.Listing{
		"u": {ID: "a", Title: "GoPro HERO9", Price: 9000, Desc: "всё работает"},
	}}

	drops := checkWatch(st, src, cfg, 1000)
	if len(drops) != 1 || !drops[0].Drop || drops[0].OldPrice != 15000 {
		t.Fatalf("drops=%+v", drops)
	}
	if st.Seen["a"] != 1000 {
		t.Fatalf("seen не продлён: %d", st.Seen["a"])
	}

	st.Watch["a"] = store.Watch{URL: "u", Model: "HERO9", Price: 15000, LastNotice: 1000, LastNoticePrice: 9000}
	if got := checkWatch(st, src, cfg, 1000+3600); len(got) != 0 {
		t.Fatalf("кулдаун не сработал: %+v", got)
	}
}

func TestCheckWatchRejectsBrokenDescription(t *testing.T) {
	st := store.New()
	st.Baselines["HERO9"] = stats.Range{Model: "HERO9", Median: 15000, High: 18000, Count: 20}
	st.Watch["a"] = store.Watch{URL: "u", Model: "HERO9", Price: 15000}
	cfg := config.Default()
	cfg.PriceCheckDelayMS = 0
	src := &fakeSrc{items: map[string]model.Listing{
		"u": {ID: "a", Title: "GoPro HERO9", Price: 9000, Desc: "не включается"},
	}}

	if got := checkWatch(st, src, cfg, 1000); len(got) != 0 {
		t.Fatalf("сломанная камера не должна уведомляться: %+v", got)
	}
	if st.Watch["a"].Price != 9000 {
		t.Fatalf("цена всё равно обновляется: %+v", st.Watch["a"])
	}
}

func TestCheckWatchStopsAfterFiveErrors(t *testing.T) {
	st := store.New()
	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("w%d", i)
		st.Watch[id] = store.Watch{URL: "u" + id, Model: "HERO9", Price: 15000}
	}
	cfg := config.Default()
	cfg.PriceCheckDelayMS = 0
	src := &fakeSrc{itemErr: errors.New("источник отказал")}

	checkWatch(st, src, cfg, 1000)
	if src.itemCalls != 5 {
		t.Fatalf("проверок %d, ожидалось 5 (предохранитель)", src.itemCalls)
	}
	if len(st.Watch) != 10 {
		t.Fatalf("записи вотчлиста не должны удаляться с первой ошибкой: %d", len(st.Watch))
	}
}

func TestCheckWatchContinuesOnNoPrice(t *testing.T) {
	st := store.New()
	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("w%d", i)
		st.Watch[id] = store.Watch{URL: "u" + id, Model: "HERO9", Price: 15000}
	}
	cfg := config.Default()
	cfg.PriceCheckDelayMS = 0
	// Проданные объявления без цены не должны обрывать проверку остальных.
	src := &fakeSrc{itemErr: errors.New("объявление: не найдена цена")}

	checkWatch(st, src, cfg, 1000)
	if src.itemCalls != 10 {
		t.Fatalf("проверок %d, ожидалось 10", src.itemCalls)
	}
	for id, w := range st.Watch {
		if w.Fails != 1 {
			t.Fatalf("%s: fails=%d, ожидалось 1", id, w.Fails)
		}
	}
}

func TestCheckWatchDropsAfterThreeFails(t *testing.T) {
	st := store.New()
	st.Watch["a"] = store.Watch{URL: "u", Model: "HERO9", Price: 15000, Fails: 2}
	cfg := config.Default()
	cfg.PriceCheckDelayMS = 0
	src := &fakeSrc{}

	checkWatch(st, src, cfg, 1000)
	if _, ok := st.Watch["a"]; ok {
		t.Fatal("после трёх ошибок объявление должно исчезнуть из вотчлиста")
	}
}
