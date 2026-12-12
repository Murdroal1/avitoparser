package service

import (
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"goprowatch/internal/autostart"
	"goprowatch/internal/config"
	"goprowatch/internal/store"
)

// Region — регион Avito для выпадающего списка.
type Region struct {
	Slug string `json:"slug"`
	Name string `json:"name"`
}

// cities — слаг региона в адресе Avito и его название.
var cities = []Region{
	{"all", "Вся Россия"},
	{"moskva", "Москва"},
	{"sankt-peterburg", "Санкт-Петербург"},
	{"novosibirsk", "Новосибирск"},
	{"ekaterinburg", "Екатеринбург"},
	{"kazan", "Казань"},
	{"nizhniy_novgorod", "Нижний Новгород"},
	{"chelyabinsk", "Челябинск"},
	{"samara", "Самара"},
	{"omsk", "Омск"},
	{"rostov-na-donu", "Ростов-на-Дону"},
	{"ufa", "Уфа"},
	{"krasnoyarsk", "Красноярск"},
	{"voronezh", "Воронеж"},
	{"perm", "Пермь"},
	{"volgograd", "Волгоград"},
	{"krasnodar", "Краснодар"},
	{"saratov", "Саратов"},
	{"tyumen", "Тюмень"},
	{"tolyatti", "Тольятти"},
	{"izhevsk", "Ижевск"},
	{"barnaul", "Барнаул"},
	{"ulyanovsk", "Ульяновск"},
	{"irkutsk", "Иркутск"},
	{"habarovsk", "Хабаровск"},
	{"yaroslavl", "Ярославль"},
	{"vladivostok", "Владивосток"},
	{"mahachkala", "Махачкала"},
	{"tomsk", "Томск"},
	{"orenburg", "Оренбург"},
	{"kemerovo", "Кемерово"},
	{"novokuznetsk", "Новокузнецк"},
	{"ryazan", "Рязань"},
	{"astrahan", "Астрахань"},
	{"naberezhnye_chelny", "Набережные Челны"},
	{"penza", "Пенза"},
	{"lipetsk", "Липецк"},
	{"kirov", "Киров"},
	{"cheboksary", "Чебоксары"},
	{"tula", "Тула"},
	{"kaliningrad", "Калининград"},
	{"balashiha", "Балашиха"},
	{"kursk", "Курск"},
	{"stavropol", "Ставрополь"},
	{"sochi", "Сочи"},
	{"tver", "Тверь"},
	{"magnitogorsk", "Магнитогорск"},
	{"ivanovo", "Иваново"},
	{"bryansk", "Брянск"},
	{"belgorod", "Белгород"},
	{"surgut", "Сургут"},
	{"vladimir", "Владимир"},
	{"nizhniy_tagil", "Нижний Тагил"},
	{"arhangelsk", "Архангельск"},
	{"chita", "Чита"},
	{"kaluga", "Калуга"},
	{"smolensk", "Смоленск"},
	{"volzhskiy", "Волжский"},
	{"kurgan", "Курган"},
	{"orel", "Орёл"},
	{"podolsk", "Подольск"},
	{"krasnogorsk", "Красногорск"},
}

var cityBySlug = func() map[string]string {
	m := make(map[string]string, len(cities))
	for _, c := range cities {
		m[c.Slug] = c.Name
	}
	return m
}()

// Regions возвращает список регионов для выбора в интерфейсе.
func Regions() []Region { return cities }

// RegionName переводит слаг в название; пустой слаг — «Вся Россия».
func RegionName(slug string) string {
	if slug == "" || slug == "all" {
		return "Вся Россия"
	}
	if n, ok := cityBySlug[slug]; ok {
		return n
	}
	return slug
}

// LinkInfo — разбор вставленной ссылки Avito.
type LinkInfo struct {
	OK         bool   `json:"ok"`
	URL        string `json:"url"`
	Region     string `json:"region"`
	RegionName string `json:"regionName"`
	Query      string `json:"query"`
	IsItem     bool   `json:"isItem"`
	Message    string `json:"message"`
}

var itemIDRE = regexp.MustCompile(`_\d{6,}$`)

// ParseLink разбирает ссылку Avito: определяет регион и поисковый запрос,
// чтобы показать человеку, что именно он собирается парсить.
func ParseLink(raw string) LinkInfo {
	raw = strings.TrimSpace(strings.Trim(raw, `"'`))
	if raw == "" {
		return LinkInfo{Message: "Вставьте ссылку на выдачу Avito"}
	}
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		raw = "https://" + strings.TrimPrefix(raw, "//")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return LinkInfo{Message: "Не похоже на ссылку"}
	}
	if !strings.Contains(strings.ToLower(u.Host), "avito.") {
		return LinkInfo{Message: "Это не ссылка Avito"}
	}

	segs := []string{}
	for _, s := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	info := LinkInfo{URL: u.String(), Query: u.Query().Get("q")}
	if len(segs) == 0 {
		return LinkInfo{Message: "Ссылка ведёт на главную — откройте нужный поиск и скопируйте адрес оттуда"}
	}
	last := segs[len(segs)-1]
	if itemIDRE.MatchString(last) {
		info.IsItem = true
		info.Message = "Это страница одного объявления. Нужна ссылка на всю выдачу: откройте поиск и скопируйте адрес из строки браузера."
		return info
	}

	if name, ok := cityBySlug[segs[0]]; ok && segs[0] != "all" {
		info.Region, info.RegionName = segs[0], name
	}
	if info.Region == "" {
		info.RegionName = "Вся Россия"
	}
	info.OK = true
	if info.Region == "" {
		info.Message = "В ссылке регион не указан — поиск пойдёт по всей России"
	} else {
		info.Message = "Регион из ссылки: " + info.RegionName
	}
	return info
}

// Setup — состояние приветственного экрана и настроек.
type Setup struct {
	Link           string `json:"link"`
	Region         string `json:"region"`
	RegionName     string `json:"regionName"`
	Onboarded      bool   `json:"onboarded"`
	Installed      bool   `json:"installed"`
	HasData        bool   `json:"hasData"`
	Autostart      bool   `json:"autostart"`
	ConfigPath     string `json:"configPath"`
	DefaultLink    string `json:"defaultLink"`
	TelegramChat   int64  `json:"telegramChat"`
	TelegramSet    bool   `json:"telegramSet"`
	ScanRunning    bool   `json:"scanRunning"`
	Products       int    `json:"products"`
	DefaultProduct string `json:"defaultProduct"`
}

// installMarker — файл рядом с состоянием: мастер настройки пройден.
// Отдельный от config.json маркер переживает сброс настроек, но исчезает
// вместе с папкой data — то есть при «удалил сохранение» мастер снова нужен.
const installMarker = "install.json"

func (s *Service) markerPath(cfg config.Config) string {
	return filepath.Join(filepath.Dir(s.statePath(cfg)), installMarker)
}

// Installed сообщает, что приветственный мастер уже проходили.
func (s *Service) Installed() bool {
	_, err := os.Stat(s.markerPath(s.LoadConfig()))
	return err == nil
}

// markInstalled ставит отметку «мастер пройден».
func (s *Service) markInstalled(cfg config.Config) {
	p := s.markerPath(cfg)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	_ = os.WriteFile(p, []byte(`{"installed":true}`), 0o644)
}

// Setup собирает данные для приветственного экрана и настроек.
func (s *Service) Setup() Setup {
	cfg := s.LoadConfig()
	st := s.loadState(cfg)
	region := ""
	if len(cfg.Regions) > 0 && cfg.Regions[0] != "all" && cfg.Regions[0] != "rossiya" {
		region = cfg.Regions[0]
	}
	link := cfg.SearchURL
	if link == "" {
		link = defaultSearchURL(cfg)
	}
	return Setup{
		Link:         link,
		Region:       region,
		RegionName:   RegionName(region),
		Onboarded:    cfg.Onboarded,
		Installed:    s.Installed(),
		HasData:      len(st.Baselines) > 0,
		Autostart:    autostart.Enabled(),
		ConfigPath:   s.cfgPath,
		DefaultLink:  link,
		TelegramChat: cfg.TelegramChat,
		TelegramSet:  cfg.TelegramToken != "",
		ScanRunning:  s.Scanning(),
		Products:     1,
	}
}

// defaultSearchURL собирает адрес поиска из текущего конфига.
func defaultSearchURL(cfg config.Config) string {
	region := "all"
	if len(cfg.Regions) > 0 && cfg.Regions[0] != "" {
		region = cfg.Regions[0]
	}
	base := "https://www.avito.ru"
	// Avito требует регион в пути. «/all» — вся Россия; без него
	// страница поиска может вернуться пустой заглушкой.
	base += "/" + region
	cat := cfg.Category
	if cat == "" {
		cat = "audio_i_video/videokamery/ekshn_kamery"
	}
	brand := cfg.BrandSlug
	if brand == "" {
		brand = "gopro-ASgBAgICA0SIAroJ0sYXtLKaA_qAGJTmxhU"
	}
	u := fmt.Sprintf("%s/%s/%s", base, cat, brand)
	if cfg.Query != "" {
		u += "?q=" + url.QueryEscape(cfg.Query)
	}
	return u
}

// normalizeSearchURL добавляет регион в путь, если человек вставил ссылку
// без него. Avito без региона в пути отдаёт пустую выдачу.
func normalizeSearchURL(raw, region string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return raw
	}
	segs := []string{}
	for _, s := range strings.Split(strings.Trim(u.Path, "/"), "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	if len(segs) == 0 {
		return raw
	}
	if _, ok := cityBySlug[segs[0]]; ok {
		return raw
	}
	if segs[0] == "rossiya" {
		return raw
	}
	if region == "" {
		region = "all"
	}
	u.Path = "/" + region + "/" + strings.Join(segs, "/")
	return u.String()
}

// SaveSetup сохраняет товар (ссылку) и регион. reset=true стирает цены
// прошлого товара — иначе диапазоны и сделки будут от другого устройства.
func (s *Service) SaveSetup(link, region string, reset bool) error {
	info := ParseLink(link)
	if !info.OK {
		if info.Message == "" {
			info.Message = "Не удалось разобрать ссылку"
		}
		return fmt.Errorf("%s", info.Message)
	}

	u, _ := url.Parse(info.URL)
	segs := strings.Split(strings.Trim(u.Path, "/"), "/")
	// Ссылка без региона (человек скопировал категорию) должна получить
	// регион в пути — иначе Avito отдаёт пустую страницу.
	if info.Region == "" && len(segs) > 0 {
		r := region
		if r == "" {
			r = "all"
		}
		u.Path = "/" + r + "/" + strings.Join(segs, "/")
	}

	cfg := s.LoadConfig()
	// Смена ссылки означает другой товар: старые цены и витрина к нему
	// не относятся. Повторное сохранение той же ссылки ничего не стирает.
	changed := cfg.SearchURL != "" && cfg.SearchURL != u.String()
	cfg.SearchURL = u.String()
	switch region {
	case "", "all":
		cfg.Regions = []string{"all"}
	default:
		cfg.Regions = []string{region}
	}
	cfg.Onboarded = true
	if region == "" || region == "all" {
		cfg.Regions = []string{"all"}
	}

	if err := config.Save(s.cfgPath, cfg); err != nil {
		return err
	}
	s.markInstalled(cfg)
	if reset || changed {
		if err := s.resetData(cfg); err != nil {
			return err
		}
		log.Printf("Товар сохранён: %s (%s). Цены прошлого товара сброшены.", u.String(), RegionName(region))
	} else {
		log.Printf("Настройки товара сохранены: %s (%s)", u.String(), RegionName(region))
	}
	return nil
}

// SetOnboarded отмечает, что приветственный экран пройден.
func (s *Service) SetOnboarded() error {
	cfg := s.LoadConfig()
	cfg.Onboarded = true
	if err := config.Save(s.cfgPath, cfg); err != nil {
		return err
	}
	s.markInstalled(cfg)
	return nil
}

// regionSlug возвращает первый регион из конфига.
func regionSlug(regions []string) string {
	if len(regions) == 0 || regions[0] == "all" {
		return ""
	}
	return regions[0]
}

// resetData стирает накопленные цены и витрину: новый товар считается с нуля.
// Прежнее состояние сохраняем в state.json.bak — случайное нажатие не должно
// безвозвратно терять базовые цены.
func (s *Service) resetData(cfg config.Config) error {
	path := s.statePath(cfg)
	if old, err := os.ReadFile(path); err == nil && len(old) > 0 {
		_ = os.WriteFile(path+".bak", old, 0o644)
	}
	st := &store.State{}
	if err := st.Save(path); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	for _, name := range []string{"latest.json", "details.json"} {
		_ = os.Remove(filepath.Join(dir, name))
	}
	return nil
}

// Autostart / SetAutostart управляют запуском вместе с Windows.
func (s *Service) Autostart() bool { return autostart.Enabled() }

// AutostartCommand возвращает команду, которую Windows выполнит при входе.
// Пустая строка — автозапуск выключен. Нужна для наглядности в настройках.
func (s *Service) AutostartCommand() string { return autostart.Command() }

// SetAutostart включает или выключает автозапуск.
func (s *Service) SetAutostart(enabled bool) error {
	if err := autostart.Set(enabled); err != nil {
		return err
	}
	log.Printf("Автозапуск: %v", enabled)
	return nil
}

// --- вспомогательное для ui ---
