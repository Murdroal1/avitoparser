// Package browser запускает Chrome и забирает страницу через DevTools Protocol.
//
// Нужен потому, что Avito отдаёт обычным HTTP-клиентам проверку
// безопасности с proof-of-work, а настоящий браузер проходит её сам.
package browser

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Управляющие запросы к Chrome не должны висеть вечно, если браузер завис.
var (
	pageClient  = &http.Client{Timeout: 10 * time.Second}
	closeClient = &http.Client{Timeout: 3 * time.Second}
)

// Chrome — запущенный браузер с открытой отладочной сессией.
type Chrome struct {
	cmd     *exec.Cmd
	port    int
	dir     string
	conn    net.Conn
	nextID  int
	pending map[int]chan json.RawMessage

	// attention — уведомление человеку, что Avito ждёт проверку.
	attention func(string)

	// lastSolve — когда человек последний раз проходил проверку. Если
	// заглушка возвращается сразу после этого, обход не помогает и
	// показывать пазл снова бессмысленно.
	lastSolve time.Time

	// done закрывается, когда процесс Chrome завершился. Нужен, чтобы
	// Close не вызывал Wait второй раз (это вешает программу).
	done chan struct{}
}

// Options — параметры запуска.
type Options struct {
	ChromePath string // путь к chrome.exe; пусто — искать в стандартных местах
	UserDir    string // каталог профиля; пусто — временный
	Timeout    time.Duration

	// CookieFile — файл с Cookie-строкой из браузера человека. Если задан,
	// cookies подставляются в профиль Chrome, и Avito видит ту же сессию.
	CookieFile string

	// Headed запускает обычное окно Chrome вместо headless. Avito жёстко
	// блокирует headless на страницах объявлений («Доступ ограничен»),
	// а обычный Chrome проходит проверку с сессией человека.
	Headed bool

	// Attention вызывается, когда Avito показал проверку и человеку нужно
	// посмотреть на окно Chrome (например, провести деталь пазла). Через
	// неё отправляется уведомление в Telegram.
	Attention func(text string)
}

// DefaultChromePath ищет chrome.exe в стандартных местах Windows и Linux.
func DefaultChromePath() string {
	candidates := []string{
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		filepath.Join(os.Getenv("LOCALAPPDATA"), `Google\Chrome\Application\chrome.exe`),
		`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

// Start поднимает Chrome в headless-режиме.
func Start(opts Options) (*Chrome, error) {
	path := opts.ChromePath
	if path == "" {
		path = DefaultChromePath()
	}
	if path == "" {
		return nil, fmt.Errorf("chrome не найден: укажи chrome_path в конфиге")
	}

	port, err := freePort()
	if err != nil {
		return nil, err
	}

	dir := opts.UserDir
	if dir == "" {
		dir, err = os.MkdirTemp("", "goprowatch-chrome-")
		if err != nil {
			return nil, err
		}
	}
	// Chrome не открывает отладочный порт при относительном --user-data-dir.
	if abs, aerr := filepath.Abs(dir); aerr == nil {
		dir = abs
	}

	args := []string{
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-networking",
		"--disable-sync",
		"--disable-extensions",
		"--mute-audio",
		// Не оставлять Chrome висеть в фоне после закрытия окна: иначе он
		// держит профиль и следующий скан не может открыть отладочный порт.
		"--disable-background-mode",
		"--disable-blink-features=AutomationControlled",
		"--window-size=1400,1000",
		fmt.Sprintf("--user-data-dir=%s", dir),
		fmt.Sprintf("--remote-debugging-port=%d", port),
		"about:blank",
	}
	if opts.Headed {
		// Окно уводим далеко за экран и просим не показывать на панели задач.
		args = append(args, "--window-position=-32000,-32000", "--start-minimized")
	} else {
		args = append(args, "--headless=new")
	}

	// Профиль мог остаться после аварийного закрытия Chrome: тогда Chrome
	// видит «занятый» профиль и молча выходит, не открывая порт.
	clearStaleLocks(dir)

	var stderr bytes.Buffer
	cmd := exec.Command(path, args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("запуск chrome: %w", err)
	}

	// Отдельная горутина ловит ранний выход Chrome, чтобы не ждать 30 секунд.
	exited := make(chan struct{})
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(exited)
		close(done)
	}()

	c := &Chrome{cmd: cmd, port: port, dir: dir, done: done, attention: opts.Attention}

	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := http.Get(c.base() + "/json/version"); err == nil {
			if opts.CookieFile != "" {
				if err := c.importCookies(opts.CookieFile); err != nil {
					// Без cookies скан ещё работает, поэтому не валим запуск.
					log.Printf("Cookies Avito не загрузились: %v", err)
				}
			}
			return c, nil
		}
		select {
		case <-exited:
			// Chrome завершился — ждать бессмысленно, покажем его ошибку.
			detail := strings.TrimSpace(stderr.String())
			if detail != "" {
				return nil, fmt.Errorf("chrome не открыл отладочный порт %d: %s", port, snippet([]byte(detail)))
			}
			return nil, fmt.Errorf("chrome не открыл отладочный порт %d (браузер сразу закрылся)", port)
		case <-time.After(300 * time.Millisecond):
		}
	}

	c.Close()
	detail := strings.TrimSpace(stderr.String())
	if detail != "" {
		return nil, fmt.Errorf("chrome не открыл отладочный порт %d: %s", port, snippet([]byte(detail)))
	}
	return nil, fmt.Errorf("chrome не открыл отладочный порт %d", port)
}

// importCookies читает Cookie-строку из файла и ставит cookies в профиль
// Chrome через CDP. Так скан работает под сессией человека: Avito отдаёт
// те же цены, описания и продавцов, что видны в его браузере.
func (c *Chrome) importCookies(path string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	line := strings.TrimSpace(string(b))
	line = strings.TrimPrefix(line, "Cookie:")
	pairs := strings.Split(line, ";")
	type ck struct {
		Name  string `json:"name"`
		Value string `json:"value"`
		URL   string `json:"url"`
	}
	list := make([]ck, 0, len(pairs))
	for _, p := range pairs {
		p = strings.TrimSpace(p)
		i := strings.Index(p, "=")
		if i <= 0 {
			continue
		}
		name := strings.TrimSpace(p[:i])
		val := strings.TrimSpace(p[i+1:])
		if name == "" {
			continue
		}
		list = append(list, ck{Name: name, Value: val, URL: "https://www.avito.ru/"})
	}
	if len(list) == 0 {
		return fmt.Errorf("в %s нет cookies (нужна строка вида name=value; name2=value2)", path)
	}

	t, err := c.newPage()
	if err != nil {
		return err
	}
	defer c.closeTarget(t.ID)
	if err := c.connect(t.WebSocketDebuggerURL); err != nil {
		return err
	}
	defer c.conn.Close()

	if _, err := c.call("Page.navigate", map[string]interface{}{"url": "https://www.avito.ru/robots.txt"}); err != nil {
		return err
	}
	time.Sleep(time.Second)
	if _, err := c.call("Network.enable", nil); err != nil {
		return err
	}
	if _, err := c.call("Network.setCookies", map[string]interface{}{"cookies": list}); err != nil {
		return err
	}
	log.Printf("Cookies Avito загружены из %s (%d шт.)", filepath.Base(path), len(list))
	return nil
}

// clearStaleLocks убирает lock-файлы профиля, оставшиеся после того, как
// Chrome был закрыт принудительно. Без этого новый Chrome считает профиль
// занятым и завершается, так и не открыв отладочный порт.
func clearStaleLocks(dir string) {
	for _, name := range []string{"SingletonLock", "SingletonCookie", "SingletonSocket"} {
		_ = os.Remove(filepath.Join(dir, name))
	}
	_ = os.Remove(filepath.Join(dir, "DevToolsActivePort"))
}

func (c *Chrome) base() string { return fmt.Sprintf("http://127.0.0.1:%d", c.port) }

// Close завершает браузер и убирает временный профиль.
func (c *Chrome) Close() {
	if c.conn != nil {
		c.conn.Close()
	}
	if c.cmd != nil && c.cmd.Process != nil {
		c.cmd.Process.Kill()
		// Wait уже вызван горутиной запуска: ждём её, а не Wait сами.
		if c.done != nil {
			select {
			case <-c.done:
			case <-time.After(5 * time.Second):
			}
		}
	}
	if strings.Contains(c.dir, "goprowatch-chrome-") {
		os.RemoveAll(c.dir)
	}
}

// closeTarget закрывает вкладку по её id. Ошибку игнорируем: закрытие
// вкладки не должно ломать сбор.
func (c *Chrome) closeTarget(id string) {
	resp, err := closeClient.Get(c.base() + "/json/close/" + id)
	if err != nil {
		return
	}
	resp.Body.Close()
}

// target — вкладка, с которой будем работать.
type target struct {
	ID                   string `json:"id"`
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func (c *Chrome) newPage() (target, error) {
	// Свежие версии Chrome принимают /json/new только методом PUT.
	req, err := http.NewRequest(http.MethodPut, c.base()+"/json/new?about:blank", nil)
	if err != nil {
		return target{}, err
	}
	resp, err := pageClient.Do(req)
	if err != nil {
		return target{}, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return target{}, err
	}
	var t target
	if err := json.Unmarshal(body, &t); err != nil {
		return target{}, fmt.Errorf("новая вкладка: %w (ответ: %s)", err, snippet(body))
	}
	if t.WebSocketDebuggerURL == "" {
		return target{}, fmt.Errorf("новая вкладка: пустой ws-адрес (ответ: %s)", snippet(body))
	}
	return t, nil
}

// OpenInteractive запускает обычное (не headless) окно Chrome с тем же
// профилем, что использует парсер. Нужно, чтобы человек один раз вошёл
// в Avito и прошёл проверку — дальше headless-скан работает с этой сессией.
func OpenInteractive(opts Options, pageURL string) (*exec.Cmd, error) {
	path := opts.ChromePath
	if path == "" {
		path = DefaultChromePath()
	}
	if path == "" {
		return nil, fmt.Errorf("chrome не найден: укажи chrome_path в конфиге")
	}
	dir := opts.UserDir
	if dir == "" {
		return nil, fmt.Errorf("не задан профиль Chrome для входа")
	}
	if abs, aerr := filepath.Abs(dir); aerr == nil {
		dir = abs
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("профиль Chrome: %w", err)
	}
	// Парсер закрывает Chrome принудительно — после него остаются lock-файлы,
	// из-за которых новое окно молча завершается, не открыв ни одной вкладки.
	clearStaleLocks(dir)
	cmd := exec.Command(path,
		"--user-data-dir="+dir,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-sync",
		"--window-size=1300,900",
		"--window-position=80,60",
		pageURL,
	)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("запуск chrome: %w", err)
	}
	// Профиль помнит прежнее положение окна (парсер держит его за экраном),
	// поэтому после старта окно переносим на видимую часть экрана.
	go bringOnScreen(cmd)
	return cmd, nil
}

// Fetch открывает адрес поиска и возвращает готовый DOM после загрузки.
func (c *Chrome) Fetch(pageURL string, wait time.Duration) (string, error) {
	return c.fetch(pageURL, wait, `document.querySelectorAll('[data-marker="item"]').length`, 2500*time.Millisecond)
}

// FetchItem открывает страницу объявления и ждёт появления её разметки.
func (c *Chrome) FetchItem(pageURL string, wait time.Duration) (string, error) {
	// Ждём именно цену (или хотя бы заголовок): каркас страницы
	// появляется раньше данных, и без этого в разбор попадал пустой HTML.
	return c.fetch(pageURL, wait,
		`(document.querySelector('[data-marker="item-view/item-price"]') || document.querySelector('[data-marker="item-view/title-info"]')) ? 1 : 0`,
		2500*time.Millisecond)
}

// fetch открывает адрес, опрашивает readyJS, пока он не вернёт >0,
// затем ждёт settle секунд на дорисовку и отдаёт HTML.
func (c *Chrome) fetch(pageURL string, wait time.Duration, readyJS string, settle time.Duration) (string, error) {
	t, err := c.newPage()
	if err != nil {
		return "", err
	}
	// Вкладку обязательно закрываем: за полный сбор и обогащение их
	// набираются сотни, и Chrome съедает память.
	defer c.closeTarget(t.ID)
	if err := c.connect(t.WebSocketDebuggerURL); err != nil {
		return "", err
	}
	defer c.conn.Close()

	if _, err := c.call("Page.enable", nil); err != nil {
		return "", err
	}
	if _, err := c.call("Page.navigate", map[string]any{"url": pageURL}); err != nil {
		return "", err
	}

	// Даём странице пройти проверку и отрисовать нужную разметку.
	c.waitReady(readyJS, wait, settle)

	raw, err := c.eval(`document.documentElement.outerHTML`)
	if err != nil {
		return "", err
	}
	var html string
	if err := json.Unmarshal([]byte(raw), &html); err != nil {
		return "", fmt.Errorf("ответ браузера: %w", err)
	}

	// Avito вместо страницы показал проверку «Доступ ограничен: проблема с IP».
	// Сама по себе она не уходит: после нажатия кнопки Avito показывает
	// пазл, который должен пройти человек. Поэтому показываем окно Chrome,
	// жмём кнопку и ждём, пока проверка пройдёт (скан сам продолжится).
	if isFirewall(html) {
		if c.solveFirewall() {
			c.waitReady(readyJS, wait, settle)
		}
		if raw2, err2 := c.eval(`document.documentElement.outerHTML`); err2 == nil {
			var html2 string
			if json.Unmarshal([]byte(raw2), &html2) == nil && html2 != "" {
				html = html2
			}
		}
	}
	return html, nil
}

// waitReady опрашивает readyJS, пока он не вернёт >0, и даёт settle
// на дорисовку. Если страница не готова за wait, просто выходим.
func (c *Chrome) waitReady(readyJS string, wait, settle time.Duration) {
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		time.Sleep(500 * time.Millisecond)
		res, err := c.eval(readyJS)
		if err != nil {
			continue
		}
		if n, _ := strconv.Atoi(strings.TrimSpace(res)); n > 0 {
			time.Sleep(settle)
			return
		}
	}
}

// isFirewall распознаёт заглушку Avito с проверкой IP.
func isFirewall(html string) bool {
	low := strings.ToLower(html)
	// Главный признак — заголовок вкладки. Слово «проверка» в скриптах
	// обычной страницы не должно считаться блокировкой.
	if strings.Contains(htmlTitle(low), "доступ ограничен") {
		return true
	}
	return strings.Contains(low, "доступ ограничен") &&
		(strings.Contains(low, "проблема с ip") ||
			strings.Contains(low, "проблем с ip") ||
			strings.Contains(low, "пройти проверку"))
}

// htmlTitle возвращает <title> страницы в нижнем регистре.
func htmlTitle(low string) string {
	i := strings.Index(low, "<title")
	if i < 0 {
		return ""
	}
	rest := low[i:]
	if j := strings.Index(rest, ">"); j >= 0 {
		rest = rest[j+1:]
	}
	if j := strings.Index(rest, "</title>"); j >= 0 {
		rest = rest[:j]
	}
	return strings.TrimSpace(rest)
}

// solveFirewall проходит заглушку Avito. Окно парсера висит за пределами
// экрана, а проверка требует человека (пазл GeeTest/hCaptcha), поэтому:
// показываем окно, сами жмём «Продолжить» / «Пройти проверку» и ждём, пока
// страница отпустит. При удаче окно убираем обратно за экран.
func (c *Chrome) solveFirewall() (solved bool) {
	// Если проверку уже проходили недавно, а Avito просит её снова, значит
	// блокировка не снялась. Показывать пазл по кругу бессмысленно: пусть
	// вызывающий код сделает паузу и сменит ссылку.
	if !c.lastSolve.IsZero() && time.Since(c.lastSolve) < 15*time.Minute {
		c.alert("Avito снова требует проверку сразу после прохождения.\n\n" +
			"Скорее всего, ограничение на IP ещё действует. Приложение не будет " +
			"показывать пазл по кругу: сделает паузу и попробует другую ссылку.")
		return false
	}

	// Сначала даём Avito шанс отпустить страницу сам: бывает, что
	// «проверка безопасности» проходит автоматически за несколько секунд.
	for i := 0; i < 10; i++ {
		time.Sleep(time.Second)
		if !c.pageIsFirewall() {
			c.markSolved()
			return true
		}
	}

	shown := c.showBrowserWindow()
	if shown {
		c.alert("Avito просит пройти проверку.\n\n" +
			"Открыл окно Chrome и сам нажал кнопку. Если появился пазл — проведите деталь слайдером до места.\n" +
			"После проверки окно само уйдёт за край экрана, скан продолжится.")
		defer func() {
			if !solved {
				return
			}
			// Chrome иногда возвращает окно на место, когда страница
			// перерисовывается после проверки. Поэтому убираем его
			// несколько раз с паузами.
			c.parkBrowserWindow()
			go func() {
				for _, d := range []time.Duration{600 * time.Millisecond, 2 * time.Second} {
					time.Sleep(d)
					c.parkBrowserWindow()
				}
			}()
		}()
	}

	// Первый клик — сразу, дальше ждём человека.
	c.clickFirewallButtons()

	deadline := time.Now().Add(3 * time.Minute)
	nextClick := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		time.Sleep(2 * time.Second)
		if !c.pageIsFirewall() {
			c.markSolved()
			return true
		}
		// Страница могла перерисоваться и показать кнопку заново — жмём
		// ещё раз, но не чаще раза в 30 секунд, чтобы не мешать человеку.
		if time.Now().After(nextClick) {
			c.clickFirewallButtons()
			nextClick = time.Now().Add(30 * time.Second)
		}
	}
	if !c.pageIsFirewall() {
		c.markSolved()
		return true
	}
	return false
}

// markSolved запоминает успешное прохождение проверки и даёт сессии
// несколько секунд устояться, чтобы следующий запрос не вызвал заглушку
// мгновенно.
func (c *Chrome) markSolved() {
	c.lastSolve = time.Now()
	time.Sleep(5 * time.Second)
}

// clickFirewallButtons жмёт кнопку на самой странице проверки и, если
// кнопка живёт в рамке капчи, кликает и там.
func (c *Chrome) clickFirewallButtons() {
	if ok, x, y := c.firewallTarget(); ok {
		c.clickAt(x, y)
	}
	c.clickCaptchaButton()
}

// alert сообщает человеку, что нужно его участие.
func (c *Chrome) alert(text string) {
	if c.attention != nil {
		c.attention(text)
	}
}

// pageIsFirewall проверяет, висит ли на текущей вкладке заглушка.
func (c *Chrome) pageIsFirewall() bool {
	res, err := c.eval(`(function(){
		const t = (document.title || '') + ' ' + ((document.body && document.body.innerText) || '');
		return /Доступ ограничен|проблема с IP|проблем с IP/i.test(t) ? 1 : 0;
	})()`)
	if err != nil {
		return false
	}
	return strings.TrimSpace(res) == "1"
}

// firewallTarget ищет на странице кнопку, которой Avito закрывает
// заглушку. На разных вариантах страницы она называется «Продолжить» или
// «Пройти проверку», поэтому проверяем обе подписи и берём только
// настоящие кнопки/ссылки с видимым размером — иначе можно попасть
// кликом в огромный контейнер с тем же текстом.
func (c *Chrome) firewallTarget() (bool, int, int) {
	raw, err := c.eval(`(function(){
		const labels = ['продолжить', 'пройти проверку', 'continue'];
		const nodes = Array.from(document.querySelectorAll('button,[role=button],input[type=submit],a'));
		const norm = (s) => (s || '').replace(/\s+/g, ' ').trim().toLowerCase();
		for (const lab of labels) {
			for (const n of nodes) {
				const r = n.getBoundingClientRect();
				if (r.width < 5 || r.height < 5) continue;
				if (r.left + r.width < 0 || r.top + r.height < 0) continue;
				if (r.left > window.innerWidth || r.top > window.innerHeight) continue;
				const t = norm(n.innerText || n.value || n.getAttribute('aria-label'));
				if (!t || t.length > 40) continue;
				if (t === lab || t.indexOf(lab) !== -1) {
					return {x: Math.round(r.left + r.width / 2), y: Math.round(r.top + r.height / 2)};
				}
			}
		}
		return null;
	})()`)
	if err != nil {
		return false, 0, 0
	}
	var p *struct {
		X int `json:"x"`
		Y int `json:"y"`
	}
	if err := json.Unmarshal([]byte(raw), &p); err != nil || p == nil {
		return false, 0, 0
	}
	return true, p.X, p.Y
}

// clickCaptchaButton жмёт «Продолжить»/«Готово» внутри рамок hCaptcha.
// Рамки — отдельные процессы Chrome, поэтому подключаемся к каждой из
// них и кликаем в её собственных координатах.
func (c *Chrome) clickCaptchaButton() bool {
	targets, err := c.listTargets()
	if err != nil {
		return false
	}
	clicked := false
	for _, t := range targets {
		if t.Type != "iframe" || t.WebSocketDebuggerURL == "" {
			continue
		}
		u := strings.ToLower(t.URL)
		if !strings.Contains(u, "hcaptcha") && !strings.Contains(u, "geetest") && !strings.Contains(u, "captcha") {
			continue
		}
		sub := &Chrome{port: c.port}
		if err := sub.connect(t.WebSocketDebuggerURL); err != nil {
			continue
		}
		raw, err := sub.eval(`(function(){
			const labels = ['продолжить', 'continue', 'готово'];
			const nodes = Array.from(document.querySelectorAll('button,[role=button],div,span,a,input[type=submit]'));
			const norm = (s) => (s || '').replace(/\s+/g, ' ').trim().toLowerCase();
			for (const lab of labels) {
				for (const n of nodes) {
					const r = n.getBoundingClientRect();
					if (r.width < 5 || r.height < 5) continue;
					const t = norm(n.innerText || n.value || n.getAttribute('aria-label'));
					if (!t || t.length > 40) continue;
					if (t === lab || t.indexOf(lab) !== -1) {
						return {x: Math.round(r.left + r.width / 2), y: Math.round(r.top + r.height / 2)};
					}
				}
			}
			return null;
		})()`)
		if err == nil {
			var p *struct {
				X int `json:"x"`
				Y int `json:"y"`
			}
			if json.Unmarshal([]byte(raw), &p) == nil && p != nil {
				if sub.clickAt(p.X, p.Y) == nil {
					clicked = true
				}
			}
		}
		sub.conn.Close()
	}
	return clicked
}

// listTargets возвращает все вкладки и рамки Chrome.
func (c *Chrome) listTargets() ([]target, error) {
	resp, err := pageClient.Get(c.base() + "/json/list")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var targets []target
	if err := json.NewDecoder(resp.Body).Decode(&targets); err != nil {
		return nil, err
	}
	return targets, nil
}

// clickAt делает настоящий клик мышью в координатах страницы через CDP.
func (c *Chrome) clickAt(x, y int) error {
	if _, err := c.call("Input.dispatchMouseEvent", map[string]any{
		"type": "mouseMoved", "x": x, "y": y,
	}); err != nil {
		return err
	}
	if _, err := c.call("Input.dispatchMouseEvent", map[string]any{
		"type": "mousePressed", "x": x, "y": y, "button": "left", "clickCount": 1, "buttons": 1,
	}); err != nil {
		return err
	}
	_, err := c.call("Input.dispatchMouseEvent", map[string]any{
		"type": "mouseReleased", "x": x, "y": y, "button": "left", "clickCount": 1, "buttons": 0,
	})
	return err
}

// eval выполняет JS на странице и возвращает JSON-результат.
func (c *Chrome) eval(js string) (string, error) {
	res, err := c.call("Runtime.evaluate", map[string]any{
		"expression":    js,
		"returnByValue": true,
		"awaitPromise":  false,
	})
	if err != nil {
		return "", err
	}
	var out struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text string `json:"text"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(res, &out); err != nil {
		return "", fmt.Errorf("ответ CDP: %w (начало: %s)", err, snippet(res))
	}
	if out.ExceptionDetails != nil {
		return "", fmt.Errorf("js: %s", out.ExceptionDetails.Text)
	}
	return string(out.Result.Value), nil
}

func snippet(b []byte) string {
	if len(b) > 160 {
		b = b[:160]
	}
	return strings.ReplaceAll(string(b), "\n", " ")
}

func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// ---- минимальный WebSocket-клиент (только то, что нужно CDP) ----

func (c *Chrome) connect(wsURL string) error {
	u, err := url.Parse(wsURL)
	if err != nil {
		return err
	}
	conn, err := net.DialTimeout("tcp", u.Host, 10*time.Second)
	if err != nil {
		return err
	}

	key := make([]byte, 16)
	rand.Read(key)
	enc := base64.StdEncoding.EncodeToString(key)

	req := "GET " + u.RequestURI() + " HTTP/1.1\r\n" +
		"Host: " + u.Host + "\r\n" +
		"Upgrade: websocket\r\n" +
		"Connection: Upgrade\r\n" +
		"Sec-WebSocket-Key: " + enc + "\r\n" +
		"Sec-WebSocket-Version: 13\r\n\r\n"
	if _, err := conn.Write([]byte(req)); err != nil {
		conn.Close()
		return err
	}

	br := bufio.NewReader(conn)
	status, err := br.ReadString('\n')
	if err != nil {
		conn.Close()
		return err
	}
	if !strings.Contains(status, "101") {
		conn.Close()
		return fmt.Errorf("websocket: %s", strings.TrimSpace(status))
	}
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			conn.Close()
			return err
		}
		if line == "\r\n" {
			break
		}
	}

	c.conn = conn
	c.pending = map[int]chan json.RawMessage{}
	go c.readLoop(br)
	return nil
}

// call отправляет команду и ждёт ответ с тем же id.
func (c *Chrome) call(method string, params any) (json.RawMessage, error) {
	c.nextID++
	id := c.nextID

	msg := map[string]any{"id": id, "method": method}
	if params != nil {
		msg["params"] = params
	}
	b, err := json.Marshal(msg)
	if err != nil {
		return nil, err
	}

	ch := make(chan json.RawMessage, 1)
	c.pending[id] = ch
	defer delete(c.pending, id)

	if err := c.write(b); err != nil {
		return nil, err
	}

	select {
	case res := <-ch:
		return res, nil
	case <-time.After(30 * time.Second):
		return nil, fmt.Errorf("таймаут ответа на %s", method)
	}
}

func (c *Chrome) readLoop(br *bufio.Reader) {
	for {
		payload, err := readFrame(br)
		if err != nil {
			return
		}
		var msg struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(payload, &msg); err != nil || msg.ID == 0 {
			continue
		}
		if ch, ok := c.pending[msg.ID]; ok {
			ch <- msg.Result
		}
	}
}

// write отправляет текстовый фрейм с маскированием (как требует RFC 6455).
func (c *Chrome) write(payload []byte) error {
	var hdr []byte
	hdr = append(hdr, 0x81) // FIN + text

	n := len(payload)
	switch {
	case n < 126:
		hdr = append(hdr, byte(n)|0x80)
	case n <= 0xFFFF:
		hdr = append(hdr, 126|0x80, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, 127|0x80)
		var ext [8]byte
		binary.BigEndian.PutUint64(ext[:], uint64(n))
		hdr = append(hdr, ext[:]...)
	}

	mask := make([]byte, 4)
	rand.Read(mask)
	hdr = append(hdr, mask...)

	masked := make([]byte, n)
	for i := 0; i < n; i++ {
		masked[i] = payload[i] ^ mask[i%4]
	}

	if _, err := c.conn.Write(append(hdr, masked...)); err != nil {
		return err
	}
	return nil
}

func readFrame(br *bufio.Reader) ([]byte, error) {
	var head [2]byte
	if _, err := io.ReadFull(br, head[:]); err != nil {
		return nil, err
	}

	length := int(head[1] & 0x7F)
	switch length {
	case 126:
		var ext [2]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			return nil, err
		}
		length = int(binary.BigEndian.Uint16(ext[:]))
	case 127:
		var ext [8]byte
		if _, err := io.ReadFull(br, ext[:]); err != nil {
			return nil, err
		}
		length = int(binary.BigEndian.Uint64(ext[:]))
	}

	payload := make([]byte, length)
	if _, err := io.ReadFull(br, payload); err != nil {
		return nil, err
	}
	return payload, nil
}
