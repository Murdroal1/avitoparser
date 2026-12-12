package service

import (
	"fmt"
	"testing"
)

// TestReadLiveState проверяет чтение реальных data/state.json и latest.json.
// Если файлов нет — тест пропускается (в CI без данных).
func TestReadLiveState(t *testing.T) {
	s := New("../../config.json")

	st := s.Status()
	if st.Fetched == 0 && st.SiteTotal == 0 {
		t.Skip("нет реальных данных для проверки")
	}
	fmt.Printf("STATUS: site=%d fetched=%d gopro=%d working=%d unknown=%d models=%d deals=%d seen=%d watch=%d last=%s\n",
		st.SiteTotal, st.Fetched, st.GoPro, st.Working, st.Unknown,
		st.Models, st.Deals, st.Seen, st.Watch, st.LastScanAgo)

	rows := s.Ranges("")
	if len(rows) == 0 {
		t.Errorf("ожидались диапазоны по моделям, получено 0")
	}
	fmt.Printf("RANGES: %d моделей\n", len(rows))
	for i, r := range rows {
		if i >= 5 {
			break
		}
		fmt.Printf("  %-14s median=%d floor=%d low=%d high=%d n=%d\n",
			r.Model, r.Median, r.Floor, r.Low, r.High, r.Count)
	}

	offers := s.Offers()
	fmt.Printf("OFFERS: %d активных предложений\n", len(offers))
	for i, o := range offers {
		if i >= 5 {
			break
		}
		fmt.Printf("  %s %d₽ (median %d, -%d%%) %s\n",
			o.Model, o.Price, o.Median, o.Discount, o.Title)
	}

	if st.SiteTotal > 0 && st.Fetched == 0 {
		// Быстрый скан мог обновить витрину, не пересобирая полный отчёт.
		// Это не ошибка чтения — просто следующий полный сбор ещё впереди.
		t.Logf("site_total=%d, fetched=0: полный отчёт ещё не пересобран", st.SiteTotal)
	}
	if st.Models == 0 {
		t.Errorf("0 моделей — baseline не прочитан")
	}
}
