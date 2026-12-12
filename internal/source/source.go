package source

import (
	"log"

	"goprowatch/internal/browser"
	"goprowatch/internal/config"
	"goprowatch/internal/fetch"
	"goprowatch/internal/model"
	"goprowatch/internal/notify"
	"goprowatch/internal/parse"
)

// SearchParams — один запрос страницы поиска.
type SearchParams struct {
	Region   string
	Page     int
	Sort     string
	PriceMin int // 0 — без ограничения
	PriceMax int // 0 — без ограничения
}

// Page — страница поиска и счётчики, по которым видно упор в потолок Avito.
type Page struct {
	Listings  []model.Listing
	Total     int // размер выдачи запроса; в HTML — из шапки, может быть >1500
	SiteTotal int // всего объявлений на сайте по этому запросу
}

// Source — то, что умеет отдавать объявления.
type Source interface {
	// Search отдаёт одну страницу поиска.
	Search(p SearchParams) (Page, error)
	// Item открывает страницу объявления (нужно для описания).
	Item(url string) (model.Listing, error)
	// Fetch — совместимый обход страниц без нарезки; остаётся только
	// для diagnose/cookies, scan им не пользуется.
	Fetch() ([]model.Listing, error)
}

// pageCounts разбирает счётчики страницы. В JSON-API есть totalCount,
// в браузерном HTML его нет — там размер выдачи показывает заголовок
// («2 907»), и он учитывает pmin/pmax, поэтому годится для нарезки.
func pageCounts(doc string) (total, site int) {
	total = parse.ResultCount(doc)
	site = parse.SiteCount(doc)
	if total == 0 {
		total = site
	}
	return total, site
}

// New выбирает способ доступа по конфигу.
// Режим "browser" поднимает Chrome (работает на ПК),
// режим "http" делает обычные запросы (годится для колонки при доступном IP).
func New(cfg config.Config) (Source, func(), error) {
	if cfg.Mode == "browser" {
		br := browser.Options{
			ChromePath: cfg.ChromePath,
			UserDir:    cfg.ChromeProfile,
			CookieFile: cfg.CookieFile,
			Headed:     !cfg.Headless,
			// Проверка Avito требует человека: приложение показывает окно
			// Chrome и пишет об этом в Telegram, чтобы не пропустить.
			Attention: func(text string) {
				log.Printf("Avito просит проверку — окно Chrome открыто")
				if cfg.TelegramToken == "" || cfg.TelegramChat == 0 {
					return
				}
				if err := notify.Telegram(cfg.TelegramToken, cfg.TelegramChat, "🛡️ Avitoparser\n"+text); err != nil {
					log.Printf("telegram: %v", err)
				}
			},
		}
		src, err := NewBrowserSource(br, cfg.Regions, cfg.Category, cfg.BrandSlug, cfg.Query, cfg.SearchURL, cfg.MaxPages, cfg.DelaySec, cfg.FirewallCooldownMin)
		if err != nil {
			return nil, nil, err
		}
		return src, src.Close, nil
	}

	cl, err := fetch.New(fetch.Options{
		CACert:     cfg.CACert,
		CookieFile: cfg.CookieFile,
		Proxy:      cfg.Proxy,
		UserAgent:  cfg.UserAgent,
	})
	if err != nil {
		return nil, nil, err
	}
	av := NewAvito(cl, cfg.Regions, cfg.Category, cfg.BrandSlug, cfg.Query, cfg.MaxPages, cfg.DelaySec)
	av.SetSearchURL(cfg.SearchURL)
	return av, func() {}, nil
}
