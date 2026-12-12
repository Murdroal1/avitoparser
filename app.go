package main

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"

	"goprowatch/internal/config"
	"goprowatch/internal/service"
)

// App — то, что привязывается к фронтенду (см. Bind в main.go).
// Все методы App доступны из JS через window.go.main.App.
type App struct {
	ctx context.Context
	svc *service.Service

	// scanOnStart включает быстрый скан сразу после открытия окна (--scan).
	scanOnStart bool
	// scanFull при --full делает полный сбор, а не быстрый скан.
	scanFull bool
	// startMinimized — запуск при входе в Windows: окно появляется
	// скрытым в трее, а не разворачивается на весь экран.
	startMinimized bool

	// quitMu/quitting защищают флаг полного выхода: когда человек выбрал
	// «Закрыть полностью», обработчик крестика не должен снова спрашивать.
	quitMu   sync.Mutex
	quitting bool
}

// NewApp создаёт приложение и подключает сервис к config.json.
// Конфиг ищется сначала в текущей папке, затем рядом с exe — чтобы
// приложение работало и из исходников, и при двойном клике по сборке.
func NewApp() *App {
	return &App{svc: service.New(resolveConfigPath())}
}

// resolveConfigPath возвращает существующий config.json или путь по умолчанию.
func resolveConfigPath() string {
	const name = "config.json"

	if _, err := os.Stat(name); err == nil {
		return name
	}

	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		// Рядом с exe и на уровень выше (build\bin -> корень проекта).
		for _, cand := range []string{
			filepath.Join(dir, name),
			filepath.Join(dir, "..", "..", name),
		} {
			if _, err := os.Stat(cand); err == nil {
				return cand
			}
		}
	}
	return name
}

// startup вызывается Wails при старте окна.
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	// Все log.Printf идут и в консоль, и во вкладку «Лог» фронтенда.
	log.SetFlags(log.LstdFlags)
	log.SetOutput(a.svc.LogWriter())

	// События сервиса -> окно Wails.
	a.svc.Bind(func(event string, data ...interface{}) {
		runtime.EventsEmit(a.ctx, event, data...)
	})

	// Предупреждение: показать статус при старте.
	log.Printf("приложение запущено, состояние: %s", a.svc.Status().StatePath)

	// Автозапуск: окно стартует скрытым в трее (StartHidden), а здесь
	// лишь подстраховываемся и сообщаем в Telegram, что приложение живо.
	if a.startMinimized {
		go func() {
			time.Sleep(1200 * time.Millisecond)
			runtime.WindowHide(a.ctx)
			a.svc.NotifyStarted(true)
		}()
	} else {
		a.svc.NotifyStarted(false)
	}

	// Фоновый автоскан по расписанию: работает и в трее, и при открытом окне.
	a.svc.StartScheduler()

	// Второй запуск exe = «покажи окно». Работает, даже если трей завис.
	go a.watchShowRequests()

	// Раз в 45 секунд будим WebView2 коротким событием. Скрытое окно
	// Chromium иначе «засыпает»: через пару часов в трее страница
	// перестаёт отвечать, и окно открывается пустым или застывшим.
	go func() {
		for {
			time.Sleep(45 * time.Second)
			if a.ctx != nil {
				runtime.EventsEmit(a.ctx, "keepalive", time.Now().Unix())
			}
		}
	}()

	if a.scanOnStart {
		go func() {
			if err := a.svc.StartScan(a.scanFull); err != nil {
				log.Printf("Скан при старте: %v", err)
			}
		}()
	}
}

// ===== Сводка и данные =====

// GetStatus возвращает сводку: сколько на сайте, собрано, моделей, сделок.
func (a *App) GetStatus() service.Status { return a.svc.Status() }

// GetRanges возвращает диапазоны цен по моделям (для вкладки «Диапазоны»).
func (a *App) GetRanges(product string) []service.RangeRow { return a.svc.Ranges(product) }

// GetOffers возвращает активные предложения (бывшие «сделки»).
func (a *App) GetOffers() []service.Offer { return a.svc.Offers() }

// GetListings возвращает все рабочие объявления — для режима «Все объявления».
func (a *App) GetListings() []service.Offer { return a.svc.Listings() }

// OpenAvitoLogin открывает окно Chrome для входа в Avito.
func (a *App) OpenAvitoLogin() error { return a.svc.OpenAvitoLogin() }

// IsLoginOpen — открыто ли окно входа в Avito.
func (a *App) IsLoginOpen() bool { return a.svc.LoginOpen() }

// GetAvitoSession возвращает последний известный статус входа в Avito.
func (a *App) GetAvitoSession() service.AvitoSession { return a.svc.AvitoSessionInfo() }

// CheckAvitoSession запускает проверку входа и имени аккаунта в фоне.
func (a *App) CheckAvitoSession() service.AvitoSession { return a.svc.CheckAvitoSession() }

// GetAutostartCommand показывает, какую команду Windows запускает при входе.
func (a *App) GetAutostartCommand() string { return a.svc.AutostartCommand() }

// GetSetup возвращает данные приветственного экрана и настроек.
func (a *App) GetSetup() service.Setup { return a.svc.Setup() }

// SaveSetup сохраняет ссылку на товар и регион.
func (a *App) SaveSetup(link, region string, reset bool) error {
	return a.svc.SaveSetup(link, region, reset)
}

// ParseLink разбирает вставленную ссылку Avito для предпросмотра.
func (a *App) ParseLink(link string) service.LinkInfo { return service.ParseLink(link) }

// SkipWelcome отмечает мастер настройки пройденным, не меняя товар.
func (a *App) SkipWelcome() error { return a.svc.SetOnboarded() }

// ThemeData — оформление интерфейса для фронтенда.
type ThemeData struct {
	Font       string `json:"font"`
	Accent     string `json:"accent"`
	Accent2    string `json:"accent2"`
	Background string `json:"background"`
	Effects    bool   `json:"effects"`
	Density    string `json:"density"`
	Radius     int    `json:"radius"`
	Scale      int    `json:"scale"`
}

// GetTheme возвращает сохранённое оформление.
func (a *App) GetTheme() ThemeData {
	t := a.svc.LoadConfig().Theme
	return ThemeData{
		Font:       t.Font,
		Accent:     t.Accent,
		Accent2:    t.Accent2,
		Background: t.Background,
		Effects:    t.Effects,
		Density:    t.Density,
		Radius:     t.Radius,
		Scale:      t.Scale,
	}
}

// SaveTheme сохраняет оформление в config.json.
func (a *App) SaveTheme(t ThemeData) error {
	cfg := a.svc.LoadConfig()
	cfg.Theme = config.Theme{
		Font:       t.Font,
		Accent:     t.Accent,
		Accent2:    t.Accent2,
		Background: t.Background,
		Effects:    t.Effects,
		Density:    t.Density,
		Radius:     t.Radius,
		Scale:      t.Scale,
	}
	return a.svc.SaveConfig(cfg)
}

// GetRegions возвращает список регионов для выбора.
func (a *App) GetRegions() []service.Region { return service.Regions() }

// GetAutostart — включён ли запуск вместе с Windows.
func (a *App) GetAutostart() bool { return a.svc.Autostart() }

// SetAutostart включает или выключает запуск вместе с Windows.
func (a *App) SetAutostart(enabled bool) error { return a.svc.SetAutostart(enabled) }

// GetOfferDetails возвращает данные для экрана объявления (описание, риск).
func (a *App) GetOfferDetails(id string) (service.OfferDetails, error) {
	return a.svc.OfferDetails(id)
}

// GetLogs возвращает накопленные строки лога.
func (a *App) GetLogs() []string { return a.svc.Logs() }

// ===== Скан =====

// StartScan запускает обычный проход (инкрементальный).
func (a *App) StartScan() error { return a.svc.StartScan(false) }

// StartFullScan запускает полный сбор (baseline).
func (a *App) StartFullScan() error { return a.svc.StartScan(true) }

// IsScanning сообщает, идёт ли проход.
func (a *App) IsScanning() bool { return a.svc.Scanning() }

// ===== Настройки =====

// SettingsData — то, что фронтенд читает/пишет в настройках.
type SettingsData struct {
	TelegramToken   string   `json:"telegramToken"`
	TelegramChat    int64    `json:"telegramChat"`
	DealRatio       float64  `json:"dealRatio"`
	MinSamples      int      `json:"minSamples"`
	IntervalMinutes int      `json:"intervalMinutes"`
	AutoScan        bool     `json:"autoScan"`
	BaselineHours   int      `json:"baselineHours"`
	ScanPages       int      `json:"scanPages"`
	Regions         []string `json:"regions"`
	PriceMax        int      `json:"priceMax"`
	MinPrice        int      `json:"minPrice"`
	DelaySec        int      `json:"delaySec"`
}

// GetSettings возвращает текущие настройки для формы.
// Токен Telegram наружу не отдаём: он нужен только серверу уведомлений.
// Пустое поле в форме означает «оставить прежний токен».
func (a *App) GetSettings() SettingsData {
	c := a.svc.LoadConfig()
	return SettingsData{
		TelegramToken:   "",
		TelegramChat:    c.TelegramChat,
		DealRatio:       c.DealRatio,
		MinSamples:      c.MinSamples,
		IntervalMinutes: c.IntervalMinutes,
		AutoScan:        c.AutoScan,
		BaselineHours:   c.BaselineHours,
		ScanPages:       c.ScanPages,
		Regions:         c.Regions,
		PriceMax:        c.PriceMax,
		MinPrice:        c.MinPrice,
		DelaySec:        c.DelaySec,
	}
}

// SaveSettings сохраняет настройки в config.json.
func (a *App) SaveSettings(s SettingsData) error {
	c := a.svc.LoadConfig()
	if t := strings.TrimSpace(s.TelegramToken); t != "" {
		c.TelegramToken = t
	}
	c.TelegramChat = s.TelegramChat
	c.DealRatio = s.DealRatio
	c.MinSamples = s.MinSamples
	c.IntervalMinutes = s.IntervalMinutes
	c.AutoScan = s.AutoScan
	c.BaselineHours = s.BaselineHours
	c.ScanPages = s.ScanPages
	c.Regions = s.Regions
	c.PriceMax = s.PriceMax
	c.MinPrice = s.MinPrice
	c.DelaySec = s.DelaySec
	return a.svc.SaveConfig(c)
}

// ConfigPath возвращает путь к config.json (для отображения).
func (a *App) ConfigPath() string { return "config.json" }
