// Package service связывает ядро парсера (config, store, scan, source)
// с настольным приложением Wails. Здесь нет UI-логики: только чтение
// состояния, запуск проходов и сохранение настроек.
package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"goprowatch/internal/browser"
	"goprowatch/internal/classify"
	"goprowatch/internal/config"
	"goprowatch/internal/model"
	"goprowatch/internal/notify"
	"goprowatch/internal/scan"
	"goprowatch/internal/source"
	"goprowatch/internal/store"
)

// maxLogs — сколько строк лога держим в памяти для вкладки «Лог».
const maxLogs = 500

// rentalRE отсекает аренду/прокат: низкая цена, но товар не продаётся.
var rentalRE = regexp.MustCompile(`аренд|прокат|сдам|на прокат|в аренду|rental`)

// Service — единая точка доступа из фронтенда ко всему ядру.
type Service struct {
	cfgPath string

	mu       sync.Mutex
	scanning bool
	lastErr  string
	logs     []string
	emitFn   func(event string, data ...interface{})

	// lastAttempt — когда в последний раз запускали скан (даже если он
	// не смог получить объявления). Нужен, чтобы «последний скан» не
	// выглядел застывшим без объяснения.
	lastAttempt time.Time

	// netMu сериализует работу с браузером Avito: скан и загрузка
	// описания объявления не должны одновременно поднимать Chrome.
	netMu    sync.Mutex
	detailMu sync.Mutex

	// loginOpen — открыто окно входа в Avito. Пока оно открыто, скан
	// и загрузка описаний не запускаются: один профиль Chrome.
	loginOpen bool

	// sessionMu защищает кэш состояния входа в Avito. Отдельный мьютекс,
	// чтобы опрос статуса с фронтенда не ждал скан.
	sessionMu       sync.Mutex
	session         AvitoSession
	sessionLoaded   bool
	sessionChecking bool
}

// logFilePath — файл лога рядом с данными. Его удобно смотреть, даже
// когда окно приложения закрыто.
func (s *Service) logFilePath() string {
	return filepath.Join(filepath.Dir(s.cfgPath), "data", "app.log")
}

// appendLogFile дописывает строку в data/app.log.
func (s *Service) appendLogFile(line string) {
	path := s.logFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line + "\n")
}

// New создаёт сервис. cfgPath — путь к config.json (обычно "config.json").
func New(cfgPath string) *Service {
	if cfgPath == "" {
		cfgPath = "config.json"
	}
	return &Service{cfgPath: cfgPath}
}

// Bind подключает функцию отправки событий во фронтенд (Wails runtime).
func (s *Service) Bind(emit func(event string, data ...interface{})) {
	s.mu.Lock()
	s.emitFn = emit
	s.mu.Unlock()
}

func (s *Service) emit(event string, data ...interface{}) {
	s.mu.Lock()
	fn := s.emitFn
	s.mu.Unlock()
	if fn != nil {
		fn(event, data...)
	}
}

// LogWriter перенаправляет log.Printf в буфер сервиса и во фронтенд.
type LogWriter struct{ svc *Service }

// Write реализует io.Writer.
func (w *LogWriter) Write(p []byte) (int, error) {
	line := string(p)
	if n := len(line); n > 0 && line[n-1] == '\n' {
		line = line[:n-1]
	}
	w.svc.addLog(line)
	w.svc.appendLogFile(line)
	return len(p), nil
}

func (s *Service) addLog(line string) {
	s.mu.Lock()
	s.logs = append(s.logs, line)
	if len(s.logs) > maxLogs {
		s.logs = s.logs[len(s.logs)-maxLogs:]
	}
	s.mu.Unlock()
	s.emit("log", line)
}

// LogWriter возвращает io.Writer для перенаправления стандартного лога.
func (s *Service) LogWriter() *LogWriter { return &LogWriter{svc: s} }

// LoadConfig читает config.json поверх значений по умолчанию.
func (s *Service) LoadConfig() config.Config {
	cfg, err := config.Load(s.cfgPath)
	if err != nil {
		log.Printf("конфиг: %v", err)
	}
	cfg.SearchURL = normalizeSearchURL(cfg.SearchURL, regionSlug(cfg.Regions))
	return cfg
}

// SaveConfig пишет конфиг обратно в файл.
func (s *Service) SaveConfig(cfg config.Config) error {
	return config.Save(s.cfgPath, cfg)
}

func (s *Service) statePath(cfg config.Config) string {
	p := cfg.StatePath
	if p == "" {
		p = "data/state.json"
	}
	if filepath.IsAbs(p) {
		return p
	}
	// Путь в конфиге относительный — считаем его от папки config.json,
	// чтобы приложение работало независимо от текущего каталога запуска.
	base := filepath.Dir(s.cfgPath)
	if base == "" || base == "." {
		return p
	}
	return filepath.Join(base, p)
}

func (s *Service) reportPath(cfg config.Config) string {
	return filepath.Join(filepath.Dir(s.statePath(cfg)), "latest.json")
}

func (s *Service) loadState(cfg config.Config) *store.State {
	st, err := store.Load(s.statePath(cfg))
	if err != nil {
		log.Printf("состояние: %v", err)
		return store.New()
	}
	return st
}

func (s *Service) loadReport(cfg config.Config) scan.Report {
	var rep scan.Report
	b, err := os.ReadFile(s.reportPath(cfg))
	if err != nil {
		return rep
	}
	_ = json.Unmarshal(b, &rep)
	return rep
}

// Status — сводка для верхней панели и главного экрана.
type Status struct {
	Scanning           bool   `json:"scanning"`
	SiteTotal          int    `json:"siteTotal"`
	Fetched            int    `json:"fetched"`
	GoPro              int    `json:"gopro"`
	Working            int    `json:"working"`
	Skipped            int    `json:"skipped"`
	Unknown            int    `json:"unknown"`
	Models             int    `json:"models"`
	Deals              int    `json:"deals"`
	Seen               int    `json:"seen"`
	Watch              int    `json:"watch"`
	LastScanUnix       int64  `json:"lastScan"`
	LastScanAgo        string `json:"lastScanAgo"`
	LastAttemptUnix    int64  `json:"lastAttempt"`
	LastAttemptAgo     string `json:"lastAttemptAgo"`
	LastErr            string `json:"lastErr"`
	TelegramConfigured bool   `json:"telegramConfigured"`
	StatePath          string `json:"statePath"`
	AutoScan           bool   `json:"autoScan"`
	NextScanIn         string `json:"nextScanIn"`
}

// Status собирает текущую сводку из state.json и latest.json.
func (s *Service) Status() Status {
	cfg := s.LoadConfig()
	st := s.loadState(cfg)
	rep := s.loadReport(cfg)

	s.mu.Lock()
	scanning := s.scanning
	lastErr := s.lastErr
	attempt := s.lastAttempt
	s.mu.Unlock()

	site := rep.SiteTotal
	if site == 0 {
		site = st.SiteTotal
	}
	last := st.FetchedAt
	if rep.Updated > last {
		last = rep.Updated
	}

	attemptUnix := int64(0)
	if !attempt.IsZero() {
		attemptUnix = attempt.Unix()
	}

	autoScan := cfg.AutoScan
	nextScan := "выключен"
	if autoScan {
		interval := time.Duration(cfg.IntervalMinutes) * time.Minute
		if interval <= 0 {
			interval = 2 * time.Hour
		}
		last := s.lastScanTime()
		var next time.Time
		if last.IsZero() {
			next = time.Now().Add(time.Minute)
		} else {
			next = last.Add(interval)
			if next.Before(time.Now()) {
				next = time.Now()
			}
		}
		nextScan = humanAt(next)
	}

	return Status{
		Scanning:           scanning,
		SiteTotal:          site,
		Fetched:            rep.Fetched,
		GoPro:              rep.GoPro,
		Working:            rep.Working,
		Skipped:            rep.Skipped,
		Unknown:            rep.Unknown,
		Models:             len(st.Baselines),
		Deals:              len(s.Offers()),
		Seen:               len(st.Seen),
		Watch:              len(st.Watch),
		LastScanUnix:       last,
		LastScanAgo:        humanAgo(last),
		LastAttemptUnix:    attemptUnix,
		LastAttemptAgo:     humanAgo(attemptUnix),
		LastErr:            lastErr,
		TelegramConfigured: cfg.TelegramToken != "" && cfg.TelegramChat != 0,
		StatePath:          s.statePath(cfg),
		AutoScan:           autoScan,
		NextScanIn:         nextScan,
	}
}

// RangeRow — строка таблицы «Диапазоны» для одной модели.
type RangeRow struct {
	Model  string `json:"model"`
	Low    int    `json:"low"`
	Median int    `json:"median"`
	High   int    `json:"high"`
	Floor  int    `json:"floor"`
	Count  int    `json:"count"`
}

// Ranges возвращает диапазоны цен по моделям, отсортированные по медиане.
func (s *Service) Ranges(product string) []RangeRow {
	cfg := s.LoadConfig()
	st := s.loadState(cfg)
	rows := make([]RangeRow, 0, len(st.Baselines))
	for name, r := range st.Baselines {
		rows = append(rows, RangeRow{
			Model: name, Low: r.Low, Median: r.Median, High: r.High,
			Floor: r.Floor(cfg.DealRatio), Count: r.Count,
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Median > rows[j].Median })
	return rows
}

// Offer — активное предложение: цена не выше порога сделки модели.
type Offer struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Price     int      `json:"price"`
	Model     string   `json:"model"`
	Median    int      `json:"median"`
	Floor     int      `json:"floor"`
	Saving    int      `json:"saving"`
	Discount  int      `json:"discount"`
	URL       string   `json:"url"`
	Location  string   `json:"location"`
	Verified  bool     `json:"verified"` // описание уже прочитано и проверено
	RiskScore int      `json:"riskScore"`
	RiskNotes []string `json:"riskNotes"`
}

// Offers вычисляет «активные предложения» из последнего отчёта и базовых цен.
// Сделка — цена не ниже min_price и не выше median × deal_ratio.
// Отсекаем аренду, запчасти, аксессуары и нерабочие камеры. Если описание
// уже загружено (кэш details.json), по нему же отсеиваем «требует ремонта»,
// «не работает» и проданные объявления — иначе такие камеры висели в витрине
// как выгодные сделки со скидкой 50%+.
func (s *Service) Offers() []Offer {
	cfg := s.LoadConfig()
	st := s.loadState(cfg)
	rep := s.loadReport(cfg)
	cache := s.loadDetails(cfg)
	return s.filterOffers(s.offerCandidates(cfg, st, rep), cache)
}

// offerCandidates — все объявления из отчёта, которые по цене и заголовку
// похожи на сделку, без учёта описания.
func (s *Service) offerCandidates(cfg config.Config, st *store.State, rep scan.Report) []Offer {
	var out []Offer
	for _, l := range rep.Listings {
		if l.Model == "" || l.Price <= 0 || l.Price < cfg.MinPrice {
			continue
		}
		text := l.Title
		if !model.IsGoPro(text) {
			continue
		}
		// Аренда/прокат — не сделка: цена низкая, но товар не продаётся.
		if rentalRE.MatchString(model.Normalize(text)) {
			continue
		}
		if classify.LooksAccessory(text) || model.Multi(text) || !classify.OK(text) {
			continue
		}
		r, ok := st.Baselines[l.Model]
		if !ok || r.Count < cfg.MinSamples {
			continue
		}
		// Цены-приманки (аренда, запчасти, обман) обычно ниже ~30% медианы.
		// Реальную сделку движок подтверждает verify-проходом; здесь для
		// витрины отсекаем заведомо нереалистичные −75%+.
		if r.Median > 0 && l.Price < r.Median*3/10 {
			continue
		}
		floor := r.Floor(cfg.DealRatio)
		if l.Price > floor {
			continue
		}
		discount := 0
		if r.Median > 0 {
			discount = int(float64(r.Median-l.Price) / float64(r.Median) * 100)
		}
		out = append(out, Offer{
			ID: l.ID, Title: l.Title, Price: l.Price, Model: l.Model,
			Median: r.Median, Floor: floor, Saving: r.Median - l.Price,
			Discount: discount, URL: l.URL, Location: l.Location,
		})
	}
	return out
}

// filterOffers убирает предложения, которые по описанию не являются
// рабочей камерой, и размечает проверенные.
func (s *Service) filterOffers(cands []Offer, cache map[string]cachedDetail) []Offer {
	out := make([]Offer, 0, len(cands))
	for _, o := range cands {
		if c, ok := cache[o.ID]; ok {
			if c.Rejected {
				continue
			}
			if desc := c.Description; desc != "" {
				if !classify.OK(desc) || rentalRE.MatchString(model.Normalize(desc)) {
					continue
				}
				o.Verified = true
				o.RiskNotes = c.RiskNotes
				o.RiskScore = c.RiskScore
			}
		}
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Saving > out[j].Saving })
	return out
}

// Listings возвращает все рабочие объявления из отчёта — для режима
// «Все объявления», когда нужен поиск по модели и диапазону цены,
// а не только готовые сделки.
func (s *Service) Listings() []Offer {
	cfg := s.LoadConfig()
	st := s.loadState(cfg)
	rep := s.loadReport(cfg)
	cache := s.loadDetails(cfg)

	out := make([]Offer, 0, len(rep.Listings))
	for _, l := range rep.Listings {
		if l.Model == "" || l.Price <= 0 || l.Price < cfg.MinPrice {
			continue
		}
		text := l.Title
		if !model.IsGoPro(text) {
			continue
		}
		if rentalRE.MatchString(model.Normalize(text)) {
			continue
		}
		if classify.LooksAccessory(text) || model.Multi(text) || !classify.OK(text) {
			continue
		}
		r, ok := st.Baselines[l.Model]
		if !ok {
			continue
		}
		if c, ok := cache[l.ID]; ok {
			if c.Rejected {
				continue
			}
			if desc := c.Description; desc != "" {
				if !classify.OK(desc) || rentalRE.MatchString(model.Normalize(desc)) {
					continue
				}
			}
		}
		discount := 0
		if r.Median > 0 {
			discount = int(float64(r.Median-l.Price) / float64(r.Median) * 100)
		}
		o := Offer{
			ID: l.ID, Title: l.Title, Price: l.Price, Model: l.Model,
			Median: r.Median, Floor: r.Floor(cfg.DealRatio), Saving: r.Median - l.Price,
			Discount: discount, URL: l.URL, Location: l.Location,
		}
		if c, ok := cache[l.ID]; ok && c.Description != "" {
			o.Verified = true
			o.RiskNotes = c.RiskNotes
			o.RiskScore = c.RiskScore
		}
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Price < out[j].Price })
	return out
}

// OfferDetails — карточка объявления для экрана деталей: данные с Avito,
// сравнение с медианой и локальная оценка выгоды/риска.
type OfferDetails struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Price       int      `json:"price"`
	Model       string   `json:"model"`
	Low         int      `json:"low"`
	Median      int      `json:"median"`
	High        int      `json:"high"`
	Floor       int      `json:"floor"`
	Saving      int      `json:"saving"`
	Discount    int      `json:"discount"`
	URL         string   `json:"url"`
	Location    string   `json:"location"`
	Seller      string   `json:"seller"`
	Description string   `json:"description"`
	DescError   string   `json:"descError,omitempty"`
	Verdict     string   `json:"verdict"`
	RiskScore   int      `json:"riskScore"`
	ValueScore  int      `json:"valueScore"`
	RiskNotes   []string `json:"riskNotes"`
}

// cachedDetail — описание объявления, сохранённое между запусками.
type cachedDetail struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Seller      string   `json:"seller"`
	Location    string   `json:"location"`
	Price       int      `json:"price"`
	Rejected    bool     `json:"rejected,omitempty"` // снято/продано — с витрины убираем
	Checked     int64    `json:"checked,omitempty"`
	RiskNotes   []string `json:"riskNotes,omitempty"`
	RiskScore   int      `json:"riskScore,omitempty"`
}

func (s *Service) detailsPath(cfg config.Config) string {
	return filepath.Join(filepath.Dir(s.statePath(cfg)), "details.json")
}

func (s *Service) loadDetails(cfg config.Config) map[string]cachedDetail {
	out := map[string]cachedDetail{}
	b, err := os.ReadFile(s.detailsPath(cfg))
	if err != nil {
		return out
	}
	_ = json.Unmarshal(b, &out)
	return out
}

func (s *Service) saveDetails(cfg config.Config, m map[string]cachedDetail) {
	b, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return
	}
	if err := os.WriteFile(s.detailsPath(cfg), b, 0o644); err != nil {
		log.Printf("Кэш описаний: %v", err)
	}
}

// OfferDetails возвращает всё для экрана объявления: цену, диапазон модели,
// описание с Avito и оценку выгоды/риска. Описание кэшируется.
func (s *Service) OfferDetails(id string) (OfferDetails, error) {
	cfg := s.LoadConfig()
	st := s.loadState(cfg)
	rep := s.loadReport(cfg)

	var item scan.ListingReport
	found := false
	for _, l := range rep.Listings {
		if l.ID == id {
			item = l
			found = true
			break
		}
	}
	if !found {
		return OfferDetails{}, errors.New("объявление не найдено в последнем отчёте")
	}

	d := OfferDetails{
		ID: item.ID, Title: item.Title, Price: item.Price, Model: item.Model,
		URL: item.URL, Location: item.Location, Seller: item.Seller,
	}
	if r, ok := st.Baselines[item.Model]; ok {
		d.Low, d.Median, d.High = r.Low, r.Median, r.High
		d.Floor = r.Floor(cfg.DealRatio)
		d.Saving = r.Median - item.Price
		if r.Median > 0 {
			d.Discount = (r.Median - item.Price) * 100 / r.Median
		}
	}

	cache := s.loadDetails(cfg)
	if c, ok := cache[id]; ok && c.Description != "" {
		d.Description = c.Description
		d.Seller = c.Seller
		if d.Location == "" {
			d.Location = c.Location
		}
	} else if item.URL != "" {
		desc, seller, err := s.fetchDescription(cfg, id, item.URL, cache)
		if err != nil {
			d.DescError = err.Error()
		} else {
			d.Description = desc
			d.Seller = seller
		}
	}

	d.Verdict, d.RiskScore, d.ValueScore, d.RiskNotes = analyzeOffer(d)
	return d, nil
}

// fetchDescription открывает страницу объявления под сетевым локом,
// чтобы не поднимать второй Chrome во время скана.
func (s *Service) fetchDescription(cfg config.Config, id, url string, cache map[string]cachedDetail) (string, string, error) {
	if !s.netMu.TryLock() {
		return "", "", errors.New("идёт скан — описание подгрузится после него")
	}
	defer s.netMu.Unlock()

	src, closeSrc, err := source.New(cfg)
	if err != nil {
		return "", "", fmt.Errorf("не удалось открыть браузер: %w", err)
	}
	defer closeSrc()

	item, err := src.Item(url)
	if err != nil {
		if strings.Contains(err.Error(), "не найдена цена") {
			cache[id] = cachedDetail{Rejected: true, Checked: time.Now().Unix()}
			s.saveDetails(cfg, cache)
		}
		return "", "", fmt.Errorf("Avito: %w", err)
	}
	notes, score := riskFromText(item.Title + "\n" + item.Desc)
	cache[id] = cachedDetail{
		Title: item.Title, Description: item.Desc, Seller: item.Seller,
		Location: item.Location, Price: item.Price,
		Checked: time.Now().Unix(), RiskNotes: notes, RiskScore: score,
	}
	s.saveDetails(cfg, cache)
	return item.Desc, item.Seller, nil
}

// riskRule — признак риска в заголовке/описании объявления.
type riskRule struct {
	re   *regexp.Regexp
	note string
	pts  int
}

var riskRules = []riskRule{
	{regexp.MustCompile(`не\s*работа|нерабоч|не\s*включ|неисправ|не\s*груз|не\s*старт`), "в описании сказано, что камера не работает", 45},
	{regexp.MustCompile(`на\s*запчаст|под\s*запчаст|донор|на\s*органы|только\s*корпус`), "продаётся на запчасти/донор", 40},
	{regexp.MustCompile(`утоплен|залит|после\s*воды|попал\s*в\s*воду`), "камера была в воде", 30},
	{regexp.MustCompile(`разбит|треснут|скол|бит\s*экран|мутн`), "есть повреждения корпуса/экрана", 25},
	{regexp.MustCompile(`под\s*ремонт|требует\s*ремонт|нужен\s*ремонт`), "требует ремонта", 35},
	{regexp.MustCompile(`царапин|потёрт|потерт|пот[её]ртост`), "есть царапины/потёртости", 10},
	{regexp.MustCompile(`без\s*(?:коробк|зарядк|аккумулятор|батаре|креплен|аксессуар|комплект)`), "неполный комплект", 15},
	{regexp.MustCompile(`аренд|прокат|сдам|на\s*прокат`), "похоже на аренду, а не продажу", 50},
	{regexp.MustCompile(`обмен|обменяю`), "возможен обмен, а не продажа", 20},
	{regexp.MustCompile(`предоплат|переведи|пересыл|только\s*доставк`), "просит предоплату/пересыл — риск обмана", 40},
}

// riskFromText возвращает замечания и баллы риска по тексту объявления.
func riskFromText(text string) (notes []string, risk int) {
	n := model.Normalize(text)
	seen := map[string]bool{}
	for _, r := range riskRules {
		if r.re.MatchString(n) && !seen[r.note] {
			seen[r.note] = true
			notes = append(notes, r.note)
			risk += r.pts
		}
	}
	return notes, risk
}

// analyzeOffer оценивает выгоду и риск локальными правилами (без ИИ).
func analyzeOffer(d OfferDetails) (verdict string, risk, value int, notes []string) {
	notes, risk = riskFromText(d.Title + "\n" + d.Description)
	if d.Description == "" && d.DescError == "" {
		notes = append(notes, "нет описания — состояние оценить сложно")
		risk += 10
	}
	if d.Seller == "" {
		notes = append(notes, "продавец не указан")
		risk += 8
	}
	if d.Median > 0 && d.Price > 0 && d.Price < d.Median*45/100 {
		notes = append(notes, "цена меньше половины медианы — проверьте на обман и некомплект")
		risk += 25
	}
	if d.Floor > 0 && d.Price > d.Floor {
		notes = append(notes, "цена уже выше порога сделки")
	}
	if risk > 100 {
		risk = 100
	}
	if d.Median > 0 && d.Price > 0 {
		value = (d.Median - d.Price) * 100 / d.Median
	}
	if value < 0 {
		value = 0
	}
	if value > 100 {
		value = 100
	}

	switch {
	case risk >= 55:
		verdict = "Высокий риск"
	case risk >= 30:
		verdict = "Стоит проверить"
	case value >= 20:
		verdict = "Выглядит выгодно"
	default:
		verdict = "Обычная цена"
	}
	return
}

// verifyOffers читает описания у предложений, которые ещё не проверены,
// и убирает с витрины то, что на поверку требует ремонта/не работает.
// Работает порциями: за один проход не больше OfferVerifyMax объявлений
// и не дольше OfferVerifyTimeoutSec, чтобы не превращаться в вечный скан.
func (s *Service) verifyOffers(cfg config.Config, st *store.State, rep scan.Report) {
	cands := s.offerCandidates(cfg, st, rep)
	cache := s.loadDetails(cfg)

	var todo []Offer
	for _, o := range cands {
		c, ok := cache[o.ID]
		if o.URL == "" {
			continue
		}
		if ok {
			// Перепроверяем только «продано/снято», которые попали в кэш
			// до того, как появились свежие cookies: возможно, тогда Avito
			// просто показал заглушку вместо карточки.
			if !c.Rejected || !staleAfterCookies(cfg, c.Checked) {
				continue
			}
		}
		todo = append(todo, o)
	}
	if len(todo) == 0 {
		return
	}

	limit := cfg.OfferVerifyMax
	if limit <= 0 {
		limit = 40
	}
	if len(todo) > limit {
		todo = todo[:limit]
	}
	timeout := time.Duration(cfg.OfferVerifyTimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 8 * time.Minute
	}
	log.Printf("Проверяю описания предложений: %d из %d", len(todo), len(cands))

	s.netMu.Lock()
	defer s.netMu.Unlock()

	src, closeSrc, err := source.New(cfg)
	if err != nil {
		log.Printf("Проверка описаний: браузер не открылся — %v", err)
		return
	}
	defer closeSrc()

	deadline := time.Now().Add(timeout)
	checked, rejected := 0, 0
	for _, o := range todo {
		if time.Now().After(deadline) {
			log.Printf("Проверка описаний остановлена по времени: проверено %d из %d, отсеяно %d",
				checked, len(todo), rejected)
			break
		}
		item, err := src.Item(o.URL)
		if err != nil {
			if errors.Is(err, source.ErrFirewall) {
				// Проверка IP: остальные объявления сейчас тоже не откроются.
				log.Printf("Avito закрыл страницы проверкой IP — окно Chrome открыто, пройдите проверку в нём. Потом запустите скан снова.")
				s.saveDetails(cfg, cache)
				return
			}
			if strings.Contains(err.Error(), "не найдена цена") {
				// Объявление снято или продано — на витрине ему не место.
				cache[o.ID] = cachedDetail{Rejected: true, Checked: time.Now().Unix()}
				rejected++
			}
			checked++
			continue
		}
		notes, score := riskFromText(item.Title + "\n" + item.Desc)
		cache[o.ID] = cachedDetail{
			Title: item.Title, Description: item.Desc, Seller: item.Seller,
			Location: item.Location, Price: item.Price,
			Checked: time.Now().Unix(), RiskNotes: notes, RiskScore: score,
		}
		if !classify.OK(item.Title+"\n"+item.Desc) || rentalRE.MatchString(model.Normalize(item.Desc)) {
			rejected++
			log.Printf("Убрано с витрины: %s — %s", o.ID, firstReason(item.Desc))
		}
		checked++
		if checked%10 == 0 {
			log.Printf("Проверка описаний: %d из %d, отсеяно %d", checked, len(todo), rejected)
			s.saveDetails(cfg, cache)
		}
		if cfg.EnrichDelayMS > 0 {
			time.Sleep(time.Duration(cfg.EnrichDelayMS) * time.Millisecond)
		}
	}
	s.saveDetails(cfg, cache)
	log.Printf("Проверка описаний готова: проверено %d, отсеяно %d", checked, rejected)
}

// staleAfterCookies сообщает, что запись кэша сделана раньше, чем человек
// обновил cookies. Такие «продано» стоит перепроверить под рабочей сессией.
func staleAfterCookies(cfg config.Config, checked int64) bool {
	if cfg.CookieFile == "" || checked == 0 {
		return false
	}
	fi, err := os.Stat(cfg.CookieFile)
	if err != nil {
		return false
	}
	return fi.ModTime().Unix() > checked
}

// firstReason — первая причина отказа по описанию, для лога.
func firstReason(desc string) string {
	if rs := classify.Reasons(desc); len(rs) > 0 {
		return rs[0].Text
	}
	if rentalRE.MatchString(model.Normalize(desc)) {
		return "похоже на аренду"
	}
	return "не подходит"
}

// OpenAvitoLogin открывает обычное окно Chrome с профилем парсера.
// Человек входит в Avito и закрывает окно — cookie остаются в профиле,
// и дальше скан видит те же объявления, что и он.
func (s *Service) OpenAvitoLogin() error {
	s.mu.Lock()
	if s.scanning {
		s.mu.Unlock()
		return errors.New("дождитесь окончания скана")
	}
	if s.loginOpen {
		s.mu.Unlock()
		return errors.New("окно входа уже открыто")
	}
	s.loginOpen = true
	s.mu.Unlock()

	cfg := s.LoadConfig()
	profile := cfg.ChromeProfile
	if profile == "" {
		profile = filepath.Join(filepath.Dir(s.statePath(cfg)), "chrome")
	}
	// Открываем сразу страницу поиска: блокировка по IP показывается
	// именно на ней, и проверку нужно пройти здесь же.
	openURL := cfg.SearchURL
	if openURL == "" {
		openURL = "https://www.avito.ru/"
	}
	cmd, err := browser.OpenInteractive(
		browser.Options{ChromePath: cfg.ChromePath, UserDir: profile},
		openURL,
	)
	if err != nil {
		s.mu.Lock()
		s.loginOpen = false
		s.mu.Unlock()
		return err
	}
	log.Printf("Открыл Avito для входа. Войдите в аккаунт и закройте окно — сессия сохранится в профиле.")
	go func() {
		_ = cmd.Wait()
		s.mu.Lock()
		s.loginOpen = false
		s.mu.Unlock()
		log.Printf("Окно входа закрыто. Проверяю, сохранилась ли сессия Avito.")
		// Даём Chrome отпустить lock-файлы профиля, затем проверяем
		// вход и имя аккаунта — чтобы в интерфейсе было видно результат.
		time.Sleep(1500 * time.Millisecond)
		s.CheckAvitoSession()
	}()
	return nil
}

// LoginOpen сообщает, открыто ли окно входа.
func (s *Service) LoginOpen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loginOpen
}

// StartScan запускает проход в фоне. forceFull=true — полный сбор.
func (s *Service) StartScan(forceFull bool) error {
	return s.startScan(forceFull, "manual")
}

// StartScanAuto запускает проход по расписанию (из фонового планировщика).
func (s *Service) StartScanAuto(forceFull bool) error {
	return s.startScan(forceFull, "auto")
}

func (s *Service) startScan(forceFull bool, origin string) error {
	s.mu.Lock()
	if s.scanning {
		s.mu.Unlock()
		return errors.New("скан уже идёт")
	}
	if s.loginOpen {
		s.mu.Unlock()
		return errors.New("закройте окно входа в Avito — иначе Chrome занят")
	}
	s.scanning = true
	s.lastErr = ""
	s.mu.Unlock()

	s.emit("scan:start", forceFull)
	go s.runScan(forceFull, origin)
	return nil
}

// Scanning сообщает, идёт ли проход.
func (s *Service) Scanning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.scanning
}

func (s *Service) runScan(forceFull bool, origin string) {
	started := time.Now()
	s.mu.Lock()
	s.lastAttempt = started
	s.mu.Unlock()

	label := "скан"
	if origin == "auto" {
		label = "автоскан"
	}

	cfg := s.LoadConfig()
	// Уведомляем о старте: человек должен видеть в Telegram, что проход
	// действительно запустился (особенно при работе из трея).
	s.notifyScanStart(cfg, label, forceFull)

	// Итоги прохода для сообщения о завершении.
	var (
		fetched int
		newIDs  int
		deals   int
		drops   int
	)
	defer func() {
		if r := recover(); r != nil {
			log.Printf("Скан остановлен: внутренняя ошибка — %v", r)
			s.setErr(errors.New("внутренняя ошибка прохода"))
		}
		s.mu.Lock()
		s.scanning = false
		lastErr := s.lastErr
		s.mu.Unlock()
		log.Printf("Скан завершён за %s", humanDur(time.Since(started)))
		// Сообщение о завершении + ошибка, если была.
		s.notifyScanDone(cfg, label, started, fetched, newIDs, deals, drops, lastErr)
		s.emit("scan:done", s.Status())
	}()

	if forceFull {
		log.Printf("Запускаю полный сбор объявлений")
	} else {
		log.Printf("Запускаю быстрый скан свежих страниц")
	}

	st := s.loadState(cfg)

	blocked := false
	if res, ok := s.collect(cfg, st, forceFull); ok {
		blocked = errors.Is(res.Err, source.ErrFirewall)
		fetched = res.Fetched
		newIDs = res.NewIDs
		deals = len(res.Deals)
		drops = len(res.Drops)
		// Быстрый скан не пересобирает отчёт целиком — вливаем свежие
		// объявления в прошлый, иначе витрина и «последний скан» стоят
		// на месте до следующего полного сбора.
		if !forceFull && len(res.List) > 0 {
			if _, err := scan.MergeReport(cfg, res.List, res.ModelOf); err != nil {
				log.Printf("Отчёт: %v", err)
			}
		}
		s.notify(cfg, res)
	}

	if cfg.SeenTTLDays > 0 {
		if n := st.PruneSeen(time.Duration(cfg.SeenTTLDays) * 24 * time.Hour); n > 0 {
			log.Printf("Забыто старых объявлений: %d", n)
		}
	}

	if err := st.Save(s.statePath(cfg)); err != nil {
		log.Printf("Сохранение состояния: %v", err)
		s.setErr(err)
	}

	// Читаем описания у новых предложений: «требует ремонта» и проданные
	// объявления должны уйти с витрины, а не висеть там со скидкой 50%.
	// После блокировки IP новые страницы не открываем — пауза.
	if cfg.VerifyDeals && !blocked {
		s.verifyOffers(cfg, st, s.loadReport(cfg))
	}

	// Свежие активные предложения — фронтенд покажет тосты о горячих сделках.
	for _, o := range s.Offers() {
		s.emit("deal:found", o)
	}
}

// collect выполняет проход под сетевым локом, чтобы скан и загрузка
// описания объявления не поднимали два Chrome одновременно.
func (s *Service) collect(cfg config.Config, st *store.State, forceFull bool) (scan.Result, bool) {
	s.netMu.Lock()
	defer s.netMu.Unlock()

	src, closeSrc, err := source.New(cfg)
	if err != nil {
		log.Printf("Не удалось подключиться к Avito: %v", err)
		s.setErr(err)
		return scan.Result{}, false
	}
	defer closeSrc()

	res := scan.Run(cfg, st, src, forceFull)
	if res.Err != nil {
		log.Printf("Проход завершился с ошибкой: %v", res.Err)
		s.setErr(res.Err)
	}
	return res, true
}

func (s *Service) setErr(err error) {
	s.mu.Lock()
	s.lastErr = err.Error()
	s.mu.Unlock()
}

// telegram отправляет сообщение в Telegram, если бот настроен.
func (s *Service) telegram(cfg config.Config, text string) {
	if cfg.TelegramToken == "" || cfg.TelegramChat == 0 || strings.TrimSpace(text) == "" {
		return
	}
	if err := notify.Telegram(cfg.TelegramToken, cfg.TelegramChat, text); err != nil {
		log.Printf("telegram: %v", err)
	}
}

// notifyScanStart сообщает в Telegram о запуске прохода.
func (s *Service) notifyScanStart(cfg config.Config, label string, full bool) {
	kind := "быстрый скан свежих страниц"
	if full {
		kind = "полный сбор по диапазонам"
	}
	interval := cfg.IntervalMinutes
	if interval <= 0 {
		interval = 120
	}
	text := fmt.Sprintf("🔄 Avitoparser: запущен %s\n%s\nСледующий автоскан — через %d мин.",
		label, kind, interval)
	s.telegram(cfg, text)
}

// notifyScanDone сообщает в Telegram об окончании прохода: успех, цифры
// или ошибку. Это главное уведомление, по которому видно, что автоскан
// отработал сам по расписанию.
func (s *Service) notifyScanDone(cfg config.Config, label string, started time.Time, fetched, newIDs, deals, drops int, lastErr string) {
	took := humanDur(time.Since(started))
	var b strings.Builder
	if lastErr != "" {
		fmt.Fprintf(&b, "⚠️ Avitoparser: %s завершился с ошибкой за %s\n", label, took)
		b.WriteString("Причина: ")
		b.WriteString(lastErr)
		b.WriteString("\n")
	} else {
		fmt.Fprintf(&b, "✅ Avitoparser: %s завершён за %s\n", label, took)
	}
	fmt.Fprintf(&b, "Собрано объявлений: %d\n", fetched)
	fmt.Fprintf(&b, "Новых: %d\n", newIDs)
	fmt.Fprintf(&b, "Сделок: %d, снижений цены: %d\n", deals, drops)
	s.telegram(cfg, b.String())
}

// NotifyStarted сообщает в Telegram, что приложение поднялось в трее
// (обычно при автозапуске вместе с Windows).
func (s *Service) NotifyStarted(minimized bool) {
	cfg := s.LoadConfig()
	if cfg.TelegramToken == "" || cfg.TelegramChat == 0 {
		return
	}
	interval := cfg.IntervalMinutes
	if interval <= 0 {
		interval = 120
	}
	where := "в обычном окне"
	if minimized {
		where = "свёрнутым в трей"
	}
	text := fmt.Sprintf("🖥️ Avitoparser запущен %s.\nАвтоскан: %s, интервал %d мин.",
		where, onOff(cfg.AutoScan), interval)
	s.telegram(cfg, text)
}

func onOff(v bool) string {
	if v {
		return "включён"
	}
	return "выключен"
}

// notify отправляет сделки и снижения в Telegram, если он настроен.
func (s *Service) notify(cfg config.Config, res scan.Result) {
	if cfg.TelegramToken == "" || cfg.TelegramChat == 0 {
		return
	}
	if len(res.Deals) > 0 {
		s.telegram(cfg, scan.FormatDeals(res.Deals))
	}
	if len(res.Drops) > 0 {
		s.telegram(cfg, scan.FormatDrops(res.Drops))
	}
}

// Logs возвращает накопленные строки лога.
func (s *Service) Logs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.logs))
	copy(out, s.logs)
	return out
}

// ===== Фоновый автоскан =====

// StartScheduler запускает фоновый цикл автоскана. Цикл сам решает, когда
// запускать проход, и перечитывает настройки на каждом шаге — поэтому
// включение/выключение и смена интервала в настройках применяются без
// перезапуска приложения.
func (s *Service) StartScheduler() {
	go s.scheduleLoop()
}

func (s *Service) scheduleLoop() {
	// Даём окну и сервису полностью подняться, чтобы не мешать старту.
	time.Sleep(5 * time.Second)

	var next time.Time
	for {
		cfg := s.LoadConfig()
		if !cfg.AutoScan {
			next = time.Time{}
			time.Sleep(30 * time.Second)
			continue
		}
		interval := time.Duration(cfg.IntervalMinutes) * time.Minute
		if interval <= 0 {
			interval = 2 * time.Hour
		}
		if next.IsZero() {
			next = s.nextScanTime(interval)
			log.Printf("Автоскан включён: интервал %d мин, следующий проход %s", cfg.IntervalMinutes, humanAt(next))
		}

		// Ждём до назначенного времени небольшими шагами, чтобы замечать
		// изменения настроек и не спать часами в одном вызове.
		if wait := time.Until(next); wait > 0 {
			if wait > 20*time.Second {
				wait = 20 * time.Second
			}
			time.Sleep(wait)
			continue
		}

		if s.Scanning() {
			next = time.Now().Add(30 * time.Second)
			continue
		}
		if s.LoginOpen() {
			log.Printf("Автоскан отложен: открыто окно входа в Avito")
			next = time.Now().Add(2 * time.Minute)
			continue
		}

		log.Printf("Автоскан: запускаю проход по расписанию")
		if err := s.StartScanAuto(false); err != nil {
			log.Printf("Автоскан не запустился: %v", err)
			next = time.Now().Add(2 * time.Minute)
			continue
		}
		s.waitScanDone()

		// Ошибка — повторяем раньше обычного, но не чаще раза в 15 минут.
		s.mu.Lock()
		lastErr := s.lastErr
		s.mu.Unlock()
		if lastErr != "" {
			retry := 15 * time.Minute
			if retry > interval {
				retry = interval
			}
			next = time.Now().Add(retry)
			log.Printf("Автоскан: проход с ошибкой, повтор через %s", humanDur(retry))
		} else {
			next = time.Now().Add(interval)
			log.Printf("Автоскан: следующий проход %s", humanAt(next))
		}
	}
}

// waitScanDone блокируется, пока идёт текущий проход.
func (s *Service) waitScanDone() {
	for s.Scanning() {
		time.Sleep(2 * time.Second)
	}
}

// nextScanTime решает, когда делать первый проход после запуска:
// если последний скан был давно — скоро, иначе по интервалу.
func (s *Service) nextScanTime(interval time.Duration) time.Time {
	last := s.lastScanTime()
	if last.IsZero() {
		return time.Now().Add(time.Minute)
	}
	next := last.Add(interval)
	if next.Before(time.Now()) {
		return time.Now().Add(time.Minute)
	}
	return next
}

// lastScanTime — самый поздний момент, когда был скан: успешный (state/report)
// или хотя бы попытка (lastAttempt). Пустое время = сканов ещё не было.
func (s *Service) lastScanTime() time.Time {
	cfg := s.LoadConfig()
	st := s.loadState(cfg)
	rep := s.loadReport(cfg)
	unix := st.FetchedAt
	if rep.Updated > unix {
		unix = rep.Updated
	}
	s.mu.Lock()
	attempt := s.lastAttempt
	s.mu.Unlock()

	t := time.Time{}
	if unix > 0 {
		t = time.Unix(unix, 0)
	}
	if attempt.After(t) {
		t = attempt
	}
	return t
}

// humanAt показывает время прохода как «через 12 мин» или дату.
func humanAt(t time.Time) string {
	if t.IsZero() {
		return "не запланирован"
	}
	d := time.Until(t)
	if d <= 0 {
		return "сейчас"
	}
	if d < time.Hour {
		return "через " + humanDur(d.Round(time.Minute))
	}
	return t.Format("02.01 15:04")
}

// humanAgo переводит unix-время в «12 мин назад».
func humanAgo(unix int64) string {
	if unix <= 0 {
		return "ещё не было"
	}
	d := time.Since(time.Unix(unix, 0))
	switch {
	case d < time.Minute:
		return "только что"
	case d < time.Hour:
		return formatAgo(int(d.Minutes()), "мин")
	case d < 24*time.Hour:
		return formatAgo(int(d.Hours()), "ч")
	default:
		return formatAgo(int(d.Hours()/24), "дн")
	}
}

func formatAgo(n int, unit string) string {
	if n < 0 {
		n = 0
	}
	return itoa(n) + " " + unit + " назад"
}

// humanDur переводит длительность в «1 мин 12 с».
func humanDur(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%d с", int(d.Seconds()))
	}
	m := int(d.Minutes())
	s := int(d.Seconds()) % 60
	if m < 60 {
		return fmt.Sprintf("%d мин %d с", m, s)
	}
	return fmt.Sprintf("%d ч %d мин", m/60, m%60)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
