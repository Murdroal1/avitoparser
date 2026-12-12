// Command goprowatch ищет объявления GoPro дешевле типичной цены.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"goprowatch/internal/config"
	"goprowatch/internal/fetch"
	"goprowatch/internal/notify"
	"goprowatch/internal/scan"
	"goprowatch/internal/source"
	"goprowatch/internal/stats"
	"goprowatch/internal/store"
)

func main() {
	log.SetFlags(log.LstdFlags)
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	cfgPath := envOr("GOPROWATCH_CONFIG", "config.json")

	switch os.Args[1] {
	case "init":
		cmdInit(cfgPath)
	case "cookies":
		cmdCookies(cfgPath)
	case "diagnose":
		cmdDiagnose(cfgPath)
	case "baseline":
		cmdScan(cfgPath, true)
	case "scan":
		cmdScan(cfgPath, false)
	case "report":
		cmdReport(cfgPath)
	case "run":
		cmdRun(cfgPath)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "неизвестная команда %q\n\n", os.Args[1])
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `goprowatch — мониторинг объявлений GoPro

  init      создать config.json с настройками по умолчанию
  cookies   сохранить cookies из браузера и проверить доступ
  diagnose  проверить связь с Avito и Telegram
  baseline  собрать базовые цены по моделям (раз в месяц)
  scan      один проход поиска выгодных предложений
  report    показать отчёт последнего полного сбора
  run       работать постоянно с заданным интервалом

Глобальные флаги задаются после команды, например:
  goprowatch scan -config config.json
`)
}

func cmdInit(path string) {
	if _, err := os.Stat(path); err == nil {
		log.Fatalf("%s уже существует, не перезаписываю", path)
	}
	c := config.Default()
	c.TelegramToken = os.Getenv("GOPROWATCH_TG_TOKEN")
	if err := config.Save(path, c); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("создан %s\n", path)
	fmt.Println("заполните telegram_token и telegram_chat, затем выполните: goprowatch diagnose")
}

// cmdCookies принимает текст cookies из буфера обмена и сразу проверяет доступ.
func cmdCookies(path string) {
	cfg := mustConfig(path)
	file := cfg.CookieFile
	if file == "" {
		file = fetch.CookieFilename
	}

	fmt.Println("1. Открой https://www.avito.ru в браузере и пройди проверку безопасности.")
	fmt.Println("2. Открой DevTools (F12) → Network → любой запрос к avito.ru → Request Headers →")
	fmt.Println("   скопируй значение заголовка Cookie целиком (одна длинная строка).")
	fmt.Println("3. Вставь строку сюда и нажми Enter дважды.")
	fmt.Println()

	line, err := readCookieLine()
	if err != nil {
		log.Fatalf("чтение: %v", err)
	}
	if line == "" {
		log.Fatal("пустая строка, ничего не сохранено")
	}

	if err := os.WriteFile(file, []byte(line+"\n"), 0o600); err != nil {
		log.Fatalf("запись %s: %v", file, err)
	}
	fmt.Printf("cookies сохранены в %s (%d байт)\n\n", file, len(line))

	cfg.CookieFile = file
	if err := config.Save(path, cfg); err != nil {
		log.Fatalf("конфиг: %v", err)
	}

	fmt.Print("проверяю доступ … ")
	one := cfg
	one.MaxPages = 1
	one.DelaySec = 0
	src, closeSrc, err := source.New(one)
	if err != nil {
		log.Fatalf("источник: %v", err)
	}
	defer closeSrc()
	list, err := src.Fetch()
	switch {
	case err == nil:
		fmt.Printf("ок, объявлений: %d\n", len(list))
		fmt.Println("теперь можно запускать: goprowatch baseline")
	case fetch.IsBlocked(err):
		fmt.Printf("отказ\n  %v\n", err)
		fmt.Println("сессия не помогла: Avito блокирует по IP, нужен другой исходящий адрес")
	default:
		fmt.Printf("ошибка\n  %v\n", err)
	}
}

func readCookieLine() (string, error) {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		if s := strings.TrimSpace(sc.Text()); s != "" {
			return s, nil
		}
	}
	return "", sc.Err()
}

func cmdDiagnose(path string) {
	cfg := mustConfig(path)

	one := cfg
	one.MaxPages = 1
	one.DelaySec = 0
	src, closeSrc, err := source.New(one)
	if err != nil {
		log.Fatalf("источник: %v", err)
	}
	defer closeSrc()

	fmt.Printf("режим %s, проверяю выдачу … ", cfg.Mode)
	list, err := src.Fetch()
	switch {
	case err == nil:
		fmt.Printf("ок, объявлений: %d\n", len(list))
	case fetch.IsBlocked(err):
		fmt.Printf("отказ\n  %v\n", err)
	default:
		fmt.Printf("ошибка\n  %v\n", err)
	}

	if cfg.TelegramToken != "" && cfg.TelegramChat != 0 {
		if err := notify.Telegram(cfg.TelegramToken, cfg.TelegramChat, "goprowatch: проверка связи"); err != nil {
			fmt.Printf("telegram: %v\n", err)
		} else {
			fmt.Println("telegram: сообщение отправлено")
		}
	} else {
		fmt.Println("telegram: не настроен (telegram_token/telegram_chat)")
	}
}

func cmdScan(path string, forceBaseline bool) {
	cfg := mustConfig(path)

	st, err := store.Load(cfg.StatePath)
	if err != nil {
		log.Fatalf("состояние: %v", err)
	}

	src, closeSrc, err := source.New(cfg)
	if err != nil {
		log.Fatalf("источник: %v", err)
	}
	defer closeSrc()

	res := scan.Run(cfg, st, src, forceBaseline)

	if res.Err != nil {
		if fetch.IsBlocked(res.Err) {
			log.Printf("источник отказал: %v", res.Err)
		} else {
			log.Printf("ошибка источника: %v", res.Err)
		}
	}

	if res.Full {
		log.Printf("сайт %d → собрано %d (GoPro %d, рабочих %d, unknown %d)",
			res.SiteTotal, res.Fetched, res.GoPro, res.Working, res.Unknown)
		if len(res.Baselines) > 0 {
			text := scan.FormatBaselines(res.Baselines)
			fmt.Println(text)
			sendIfConfigured(cfg, text)
		}
	} else {
		log.Printf("новых %d, сделок %d, снижений %d",
			res.NewIDs, len(res.Deals), len(res.Drops))
	}

	if len(res.Deals) > 0 {
		text := scan.FormatDeals(res.Deals)
		fmt.Println(text)
		sendIfConfigured(cfg, text)
	}
	if len(res.Drops) > 0 {
		text := scan.FormatDrops(res.Drops)
		fmt.Println(text)
		sendIfConfigured(cfg, text)
	}
	if !res.Full && len(res.Deals) == 0 && len(res.Drops) == 0 {
		fmt.Printf("выгодных предложений нет (проверено рабочих: %d)\n", res.Working)
	}

	if cfg.SeenTTLDays > 0 {
		if n := st.PruneSeen(time.Duration(cfg.SeenTTLDays) * 24 * time.Hour); n > 0 {
			log.Printf("забыто старых объявлений: %d", n)
		}
	}

	if err := st.Save(cfg.StatePath); err != nil {
		log.Printf("сохранение: %v", err)
	}
}

// cmdReport показывает сводку последнего полного сбора, не ходя в Avito.
func cmdReport(path string) {
	cfg := mustConfig(path)
	file := filepath.Join(filepath.Dir(cfg.StatePath), "latest.json")
	b, err := os.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			log.Fatalf("отчёта нет: сначала выполни goprowatch baseline")
		}
		log.Fatalf("отчёт: %v", err)
	}
	var rep scan.Report
	if err := json.Unmarshal(b, &rep); err != nil {
		log.Fatalf("отчёт: %v", err)
	}

	fmt.Printf("сайт: %d → собрано: %d → GoPro: %d → рабочих: %d → unknown: %d\n",
		rep.SiteTotal, rep.Fetched, rep.GoPro, rep.Working, rep.Unknown)
	for _, m := range rep.Models {
		fmt.Printf("%-14s %8s  (обычно %s–%s, объявлений: %d)\n",
			m.Model, money(m.Median), money(m.Low), money(m.High), m.Count)
	}
	if rep.Unknown > 0 {
		fmt.Printf("нераспознанные: %s\n", filepath.Join(filepath.Dir(cfg.StatePath), "unknown.txt"))
	}
}

// money повторяет форматирование scan для консольной сводки.
func money(v int) string {
	s := fmt.Sprint(v)
	var out []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ' ')
		}
		out = append(out, c)
	}
	return string(out) + " ₽"
}

func cmdRun(path string) {
	cfg := mustConfig(path)
	interval := cfg.IntervalMinutes
	if interval < 15 {
		interval = 15
	}
	log.Printf("запуск, интервал %d мин", interval)

	for {
		runOnce(cfg)
		next := time.Now().Add(time.Duration(interval) * time.Minute)
		log.Printf("следующий проход в %s", next.Format("15:04"))
		time.Sleep(time.Until(next))
	}
}

func runOnce(cfg config.Config) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("паника в проходе: %v", r)
		}
	}()

	st, err := store.Load(cfg.StatePath)
	if err != nil {
		log.Printf("состояние: %v", err)
		return
	}

	src, closeSrc, err := source.New(cfg)
	if err != nil {
		log.Printf("источник: %v", err)
		return
	}
	defer closeSrc()

	oldBase := st.Baselines
	res := scan.Run(cfg, st, src, false)

	if res.Err != nil && res.Fetched == 0 && len(res.Deals) == 0 && len(res.Drops) == 0 {
		log.Printf("проход без данных: %v", res.Err)
		return
	}

	if res.Full {
		log.Printf("полный сбор: сайт %d → собрано %d, GoPro %d, рабочих %d, unknown %d",
			res.SiteTotal, res.Fetched, res.GoPro, res.Working, res.Unknown)
		// Полную таблицу не шлём каждый месяц — только заметные изменения.
		if changed := changedModels(oldBase, st.Baselines, 0.10); len(changed) > 0 {
			log.Printf("заметно изменились цены: %d моделей", len(changed))
			sendIfConfigured(cfg, scan.FormatBaselines(changed))
		}
	} else {
		log.Printf("новых %d, сделок %d, снижений %d",
			res.NewIDs, len(res.Deals), len(res.Drops))
	}

	if len(res.Deals) > 0 {
		sendIfConfigured(cfg, scan.FormatDeals(res.Deals))
	}
	if len(res.Drops) > 0 {
		sendIfConfigured(cfg, scan.FormatDrops(res.Drops))
	}

	if cfg.SeenTTLDays > 0 {
		if n := st.PruneSeen(time.Duration(cfg.SeenTTLDays) * 24 * time.Hour); n > 0 {
			log.Printf("забыто старых объявлений: %d", n)
		}
	}

	if err := st.Save(cfg.StatePath); err != nil {
		log.Printf("сохранение: %v", err)
	}
}

// changedModels возвращает модели, медиана которых изменилась больше чем на pct.
func changedModels(old, cur map[string]stats.Range, pct float64) map[string]stats.Range {
	out := map[string]stats.Range{}
	for name, c := range cur {
		o, ok := old[name]
		if !ok || o.Median == 0 {
			out[name] = c
			continue
		}
		if math.Abs(float64(c.Median-o.Median))/float64(o.Median) > pct {
			out[name] = c
		}
	}
	return out
}

func sendIfConfigured(cfg config.Config, text string) {
	if cfg.TelegramToken == "" || cfg.TelegramChat == 0 {
		return
	}
	if err := notify.Telegram(cfg.TelegramToken, cfg.TelegramChat, text); err != nil {
		log.Printf("telegram: %v", err)
	}
}

func mustConfig(path string) config.Config {
	cfg, err := config.Load(path)
	if err != nil {
		log.Fatalf("конфиг: %v", err)
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		log.Printf("внимание: %s не найден, использую значения по умолчанию", path)
	}
	return cfg
}

func envOr(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}
