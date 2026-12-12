// Package config хранит настройки в одном JSON-файле.
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
)

// Config — все настройки агента.
type Config struct {
	Mode          string `json:"mode"` // "browser" или "http"
	ChromePath    string `json:"chrome_path"`
	ChromeProfile string `json:"chrome_profile"`

	// Headless — запускать Chrome без окна. Avito на страницах объявлений
	// показывает headless-браузеру проверку «Доступ ограничен», поэтому
	// по умолчанию Chrome работает обычным окном (уведённым за экран).
	Headless bool `json:"chrome_headless"`

	// Regions — список регионов Avito: "all" (вся Россия), "rossiya"
	// (только с доставкой) или конкретные города вроде "moskva".
	Regions []string `json:"regions"`
	// Category и BrandSlug — части пути поиска Avito. Менять только если
	// Avito сменит слаг бренда; иначе поиск будет отдавать пустую страницу.
	Category  string `json:"category"`
	BrandSlug string `json:"brand_slug"`

	Query      string  `json:"query"`
	MaxPages   int     `json:"max_pages"`
	DelaySec   int     `json:"delay_seconds"`
	DealRatio  float64 `json:"deal_ratio"`
	MinSamples int     `json:"min_samples"`
	StatePath  string  `json:"state_path"`

	// SearchURL — ссылка на готовую выдачу Avito, которую вставил человек.
	// Если задана, поиск идёт по ней как есть (со своим регионом и фильтрами),
	// а поля Regions/Category/BrandSlug используются только для показа.
	SearchURL string `json:"search_url"`
	// Onboarded — человек уже прошёл приветственный экран.
	Onboarded bool `json:"onboarded"`

	// Полный сбор: Avito отдаёт не больше 1500 результатов на запрос,
	// поэтому выдача режется по цене на диапазоны (см. internal/collect).
	ScanPages  int    `json:"scan_pages"`  // сколько свежих страниц смотреть в scan
	Sort       string `json:"sort"`        // сортировка Avito; 104 — по дате
	ShardLimit int    `json:"shard_limit"` // потолок выдачи на один диапазон
	PriceMax   int    `json:"price_max"`   // верхняя граница нарезки, ₽
	MinPrice   int    `json:"min_price"`   // дешевле — мусорные цены, не в сделки

	// Проверка кандидатов и распознавание моделей по странице объявления.
	VerifyDeals   bool `json:"verify_deals"`
	EnrichUnknown bool `json:"enrich_unknown"`
	EnrichMax     int  `json:"enrich_max"`
	EnrichDelayMS int  `json:"enrich_delay_ms"`
	// EnrichTimeoutSec ограничивает проверку неизвестных по времени:
	// иначе сотни проданных объявлений растягивают полный сбор на часы.
	EnrichTimeoutSec int `json:"enrich_timeout_seconds"`

	// OfferVerifyMax/OfferVerifyTimeoutSec ограничивают фоновую проверку
	// описаний у активных предложений: так «требует ремонта» и проданные
	// объявления уходят из витрины, но проход не длится вечно.
	OfferVerifyMax        int `json:"offer_verify_max"`
	OfferVerifyTimeoutSec int `json:"offer_verify_timeout_seconds"`

	// Вотчлист: перепроверка цен у объявлений вблизи порога сделки.
	PriceWatchPerRun       int    `json:"price_watch_per_run"`
	PriceCheckDelayMS      int    `json:"price_check_delay_ms"`
	PriceDropNoticePercent int    `json:"price_drop_notice_percent"`
	PriceDropCooldownHours int    `json:"price_drop_cooldown_hours"`
	CACert                 string `json:"ca_cert"`
	CookieFile             string `json:"cookie_file"`
	Proxy                  string `json:"proxy"`
	UserAgent              string `json:"user_agent"`

	TelegramToken string `json:"telegram_token"`
	TelegramChat  int64  `json:"telegram_chat"`

	IntervalMinutes int `json:"interval_minutes"`
	// FirewallCooldownMin — сколько минут не трогать Avito после того,
	// как он ограничил IP. Вместо повторения той же страницы приложение
	// делает паузу и при следующей попытке меняет ссылку.
	FirewallCooldownMin int `json:"firewall_cooldown_minutes"`
	// AutoScan — фоновый автоскан по расписанию: приложение само
	// запускает проход каждые IntervalMinutes минут, в том числе когда
	// окно свёрнуто в трей или скрыто при автозапуске.
	AutoScan      bool `json:"auto_scan"`
	BaselineHours int  `json:"baseline_hours"`
	SeenTTLDays   int  `json:"seen_ttl_days"`

	// Theme — оформление интерфейса. Живёт в конфиге, а не только в
	// localStorage, чтобы вид не слетал при переустановке приложения.
	Theme Theme `json:"theme"`
}

// Theme — выбранное человеком оформление.
type Theme struct {
	Font       string `json:"font"`       // onest | unbounded | golos | inter | system
	Accent     string `json:"accent"`     // основной акцент, hex
	Accent2    string `json:"accent2"`    // второй цвет градиента, hex
	Background string `json:"background"` // cosmos | aurora | minimal | off
	Effects    bool   `json:"effects"`    // переливы, свечение, частицы
	Density    string `json:"density"`    // compact | normal | roomy
	Radius     int    `json:"radius"`     // скругление карточек, px
	Scale      int    `json:"scale"`      // базовый размер шрифта, px
}

// DefaultTheme — «космос» по умолчанию: звёздный фон и бирюзово-синий акцент.
func DefaultTheme() Theme {
	return Theme{
		Font:       "onest",
		Accent:     "#4a8cff",
		Accent2:    "#45e3c8",
		Background: "cosmos",
		Effects:    true,
		Density:    "normal",
		Radius:     18,
		Scale:      14,
	}
}

// Default возвращает рабочие значения по умолчанию.
func Default() Config {
	return Config{
		Mode:      "browser",
		Regions:   []string{"all"},
		Category:  "audio_i_video/videokamery/ekshn_kamery",
		BrandSlug: "gopro-ASgBAgICA0SIAroJ0sYXtLKaA_qAGJTmxhU",

		Query:           "gopro",
		MaxPages:        6,
		DelaySec:        8,
		DealRatio:       0.65,
		MinSamples:      15,
		StatePath:       "data/state.json",
		IntervalMinutes: 120,
		AutoScan:        true,
		BaselineHours:   720,
		SeenTTLDays:     45,

		FirewallCooldownMin: 15,

		ScanPages:  3,
		Sort:       "104",
		ShardLimit: 1500,
		PriceMax:   200000,
		MinPrice:   1000,

		VerifyDeals:   true,
		EnrichUnknown: true,
		EnrichMax:     600,
		EnrichDelayMS: 1200,

		EnrichTimeoutSec: 300,

		// Сколько предложений проверять по описанию за один проход
		// и сколько времени на это тратить.
		OfferVerifyMax:        40,
		OfferVerifyTimeoutSec: 480,

		PriceWatchPerRun:       30,
		PriceCheckDelayMS:      1200,
		PriceDropNoticePercent: 10,
		PriceDropCooldownHours: 24,

		Theme: DefaultTheme(),
	}
}

// Load читает конфиг поверх значений по умолчанию.
func Load(path string) (Config, error) {
	c := Default()
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return c, nil
		}
		return c, err
	}
	if err := json.Unmarshal(b, &c); err != nil {
		// Блокнот и PowerShell иногда сохраняют JSON с BOM — это не повод
		// терять все настройки, просто срезаем маркер.
		b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
		if err2 := json.Unmarshal(b, &c); err2 != nil {
			return c, fmt.Errorf("%s: %w", path, err)
		}
	}
	// Токен Telegram лежит в файле зашифрованным; наружу отдаём открытый.
	if c.TelegramToken != "" {
		if plain, derr := DecryptToken(c.TelegramToken); derr == nil {
			c.TelegramToken = plain
		} else {
			log.Printf("токен Telegram не расшифрован: %v", derr)
			c.TelegramToken = ""
		}
	}
	// Старые конфиги не знают про theme — подставляем значения по умолчанию
	// по каждому пустому полю, не затирая то, что человек уже выбрал.
	def := DefaultTheme()
	if c.Theme == (Theme{}) {
		c.Theme = def
	} else {
		if c.Theme.Font == "" {
			c.Theme.Font = def.Font
		}
		if c.Theme.Accent == "" {
			c.Theme.Accent = def.Accent
		}
		if c.Theme.Accent2 == "" {
			c.Theme.Accent2 = def.Accent2
		}
		if c.Theme.Background == "" {
			c.Theme.Background = def.Background
		}
		if c.Theme.Density == "" {
			c.Theme.Density = def.Density
		}
		if c.Theme.Radius == 0 {
			c.Theme.Radius = def.Radius
		}
		if c.Theme.Scale == 0 {
			c.Theme.Scale = def.Scale
		}
	}
	// Постоянный профиль Chrome: Avito решает проверку один раз, а не
	// заново на каждый запуск. Из-за этого страницы объявлений грузятся
	// за секунды, а не за 20–25.
	if c.ChromeProfile == "" {
		c.ChromeProfile = filepath.Join(filepath.Dir(path), "data", "chrome")
	}
	// Chrome не работает с относительным --user-data-dir: молча
	// запускается, но отладочный порт не открывает. Путь всегда абсолютный.
	if abs, err := filepath.Abs(c.ChromeProfile); err == nil {
		c.ChromeProfile = abs
	}
	// Файл cookies тоже делаем абсолютным: GUI-приложение может стартовать
	// из другой папки, и относительный путь до него не дотянется.
	if c.CookieFile != "" && !filepath.IsAbs(c.CookieFile) {
		c.CookieFile = filepath.Join(filepath.Dir(path), c.CookieFile)
	}
	return c, nil
}

// Save записывает конфиг.
func Save(path string, c Config) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	// Токен Telegram не должен лежать открытым текстом.
	if c.TelegramToken != "" {
		enc, err := EncryptToken(c.TelegramToken)
		if err != nil {
			return err
		}
		c.TelegramToken = enc
	}
	b, err := json.MarshalIndent(c, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}
