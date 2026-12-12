package scan

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"time"

	"goprowatch/internal/collect"
	"goprowatch/internal/config"
	"goprowatch/internal/model"
	"goprowatch/internal/stats"
)

// ModelReport — строка сводки по модели.
type ModelReport struct {
	Model  string `json:"model"`
	Count  int    `json:"count"`
	Low    int    `json:"low"`
	Median int    `json:"median"`
	High   int    `json:"high"`
}

// ListingReport — объявление в отчёте (для ручной проверки).
type ListingReport struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Price    int    `json:"price"`
	Model    string `json:"model,omitempty"`
	Desc     string `json:"desc,omitempty"`
	Seller   string `json:"seller,omitempty"`
	URL      string `json:"url,omitempty"`
	Location string `json:"location,omitempty"`
}

// Report — то, что видно после полного сбора: покрытие и разбивка по ценам.
type Report struct {
	Fetched   int             `json:"fetched"`
	SiteTotal int             `json:"site_total"`
	GoPro     int             `json:"gopro"`
	Working   int             `json:"working"`
	Skipped   int             `json:"skipped"`
	Unknown   int             `json:"unknown"`
	Shards    []collect.Shard `json:"shards,omitempty"`
	Models    []ModelReport   `json:"models"`
	Listings  []ListingReport `json:"listings"`
	Updated   int64           `json:"updated"`
}

// WriteReport пишет data/latest.json и data/unknown.txt рядом с state_path.
func WriteReport(cfg config.Config, r Result, work []model.Listing, models map[string]string) error {
	dir := filepath.Dir(cfg.StatePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}

	// Пустой сбор (Avito показал проверку, сеть отвалилась) не должен
	// стирать прошлую витрину: иначе человек остаётся без предложений,
	// а в статусе висит «Собрано 0 из 2 943» до следующего удачного прохода.
	if r.Fetched == 0 && len(work) == 0 {
		path := filepath.Join(dir, "latest.json")
		if b, err := os.ReadFile(path); err == nil {
			var old Report
			if json.Unmarshal(b, &old) == nil && len(old.Listings) > 0 {
				if old.SiteTotal == 0 {
					old.SiteTotal = r.SiteTotal
				}
				log.Printf("Полный сбор пуст — оставляю прежний отчёт (%d объявлений)", len(old.Listings))
				return SaveReport(cfg, old)
			}
		}
	}

	rep := Report{
		Fetched:   r.Fetched,
		SiteTotal: r.SiteTotal,
		GoPro:     r.GoPro,
		Working:   r.Working,
		Skipped:   r.Skipped,
		Unknown:   r.Unknown,
		Shards:    r.Shards,
		Updated:   time.Now().Unix(),
	}

	for name, sr := range r.Baselines {
		rep.Models = append(rep.Models, ModelReport{
			Model: name, Count: sr.Count, Low: sr.Low, Median: sr.Median, High: sr.High,
		})
	}
	sort.Slice(rep.Models, func(i, j int) bool { return rep.Models[i].Median > rep.Models[j].Median })

	for _, l := range work {
		rep.Listings = append(rep.Listings, ListingReport{
			ID: l.ID, Title: l.Title, Price: l.Price, Model: models[l.ID],
			Desc: l.Desc, Seller: l.Seller, URL: l.URL, Location: l.Location,
		})
	}
	if err := SaveReport(cfg, rep); err != nil {
		return err
	}
	return writeUnknown(filepath.Join(dir, "unknown.txt"), r.UnknownList)
}

// SaveReport пишет готовый отчёт в data/latest.json.
func SaveReport(cfg config.Config, rep Report) error {
	dir := filepath.Dir(cfg.StatePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	rep.Updated = time.Now().Unix()
	sort.Slice(rep.Listings, func(i, j int) bool { return rep.Listings[i].Price < rep.Listings[j].Price })

	b, err := json.MarshalIndent(rep, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "latest.json"), append(b, '\n'), 0o644)
}

// MergeReport добавляет свежие объявления быстрого скана в уже собранный
// отчёт: витрина должна видеть новые предложения, не дожидаясь полного сбора.
// Старые записи сохраняются, у повторов обновляются цена и заголовок.
func MergeReport(cfg config.Config, fresh []model.Listing, models map[string]string) (Report, error) {
	dir := filepath.Dir(cfg.StatePath)
	var rep Report
	if b, err := os.ReadFile(filepath.Join(dir, "latest.json")); err == nil {
		_ = json.Unmarshal(b, &rep)
	}

	idx := make(map[string]int, len(rep.Listings))
	for i, l := range rep.Listings {
		idx[l.ID] = i
	}
	for _, l := range fresh {
		if l.ID == "" || l.Price <= 0 {
			continue
		}
		item := ListingReport{
			ID: l.ID, Title: l.Title, Price: l.Price, Model: models[l.ID],
			Desc: l.Desc, Seller: l.Seller, URL: l.URL, Location: l.Location,
		}
		if i, ok := idx[l.ID]; ok {
			// Старое описание не теряем, если новое пустое.
			if item.Desc == "" {
				item.Desc = rep.Listings[i].Desc
			}
			if item.Seller == "" {
				item.Seller = rep.Listings[i].Seller
			}
			if item.Model == "" {
				item.Model = rep.Listings[i].Model
			}
			rep.Listings[i] = item
			continue
		}
		idx[l.ID] = len(rep.Listings)
		rep.Listings = append(rep.Listings, item)
	}
	// Если полного отчёта ещё нет (например, после смены товара), «Собрано»
	// не должно показывать 0 при непустой витрине.
	if rep.Fetched < len(rep.Listings) {
		rep.Fetched = len(rep.Listings)
	}
	if err := SaveReport(cfg, rep); err != nil {
		return rep, err
	}
	return rep, nil
}

func writeUnknown(path string, list []model.Listing) error {
	var b []byte
	for _, l := range list {
		b = append(b, fmt.Sprintf("%s\t%d ₽\t%s\t%s\n", l.ID, l.Price, l.Title, l.URL)...)
	}
	return os.WriteFile(path, b, 0o644)
}

// BaselinesList возвращает диапазоны в стабильном порядке (медиана убыв.).
func BaselinesList(bs map[string]stats.Range) []stats.Range {
	out := make([]stats.Range, 0, len(bs))
	for _, r := range bs {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Median > out[j].Median })
	return out
}
