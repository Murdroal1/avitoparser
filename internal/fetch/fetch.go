// Package fetch делает HTTP-запросы к Avito с явным контролем TLS.
package fetch

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	defaultUA = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 " +
		"(KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	maxBody = 8 << 20
)

// BlockedError означает, что Avito отказал: обычно это ограничение по IP.
type BlockedError struct {
	Code int
	Body string
}

func (e *BlockedError) Error() string {
	switch e.Code {
	case http.StatusTooManyRequests:
		return "avito вернул 429: IP-адрес временно ограничен (QRATOR). " +
			"Нужен другой исходящий IP или сохранённая сессия"
	case 439:
		return "avito вернул 439: требуется proof-of-work челлендж"
	default:
		return fmt.Sprintf("avito вернул HTTP %d", e.Code)
	}
}

// Client — минимальный HTTP-клиент с cookie jar.
type Client struct {
	http   *http.Client
	ua     string
	cookie string
}

// CookieFilename — имя файла с cookies для конфига по умолчанию.
const CookieFilename = "cookies.txt"

// Options — параметры клиента.
type Options struct {
	CACert     string // PEM-файл корневых сертификатов (нужен на колонке)
	CookieFile string // файл с заголовком Cookie от реального браузера
	Proxy      string // http://host:port или socks5://host:port
	UserAgent  string // пусто — значение по умолчанию
}

// New собирает клиент. Пустые поля Options означают значения по умолчанию.
func New(opts Options) (*Client, error) {
	caPath, cookieFile := opts.CACert, opts.CookieFile
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if caPath != "" {
		pem, err := os.ReadFile(caPath)
		if err != nil {
			return nil, fmt.Errorf("ca bundle: %w", err)
		}
		if !pool.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("ca bundle %s: не удалось прочитать сертификаты", caPath)
		}
	}

	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}

	tr := &http.Transport{
		TLSClientConfig:     &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12},
		MaxIdleConns:        4,
		MaxIdleConnsPerHost: 2,
		IdleConnTimeout:     30 * time.Second,
		DisableCompression:  false,
	}

	if opts.Proxy != "" {
		pu, err := url.Parse(opts.Proxy)
		if err != nil {
			return nil, fmt.Errorf("proxy: %w", err)
		}
		if pu.Scheme == "" {
			pu.Scheme = "http"
		}
		tr.Proxy = http.ProxyURL(pu)
	}

	ua := opts.UserAgent
	if ua == "" {
		ua = defaultUA
	}

	c := &Client{
		http: &http.Client{Transport: tr, Jar: jar, Timeout: 30 * time.Second},
		ua:   ua,
	}

	if cookieFile != "" {
		b, err := os.ReadFile(cookieFile)
		if err != nil {
			if !os.IsNotExist(err) {
				return nil, fmt.Errorf("cookie file: %w", err)
			}
		} else {
			c.cookie = strings.TrimSpace(string(b))
		}
	}
	return c, nil
}

// Get возвращает тело ответа или BlockedError.
func (c *Client) Get(url string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", c.ua)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	req.Header.Set("Upgrade-Insecure-Requests", "1")
	if c.cookie != "" {
		req.Header.Set("Cookie", c.cookie)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != http.StatusOK {
		limit := len(body)
		if limit > 400 {
			limit = 400
		}
		return nil, &BlockedError{Code: resp.StatusCode, Body: string(body[:limit])}
	}
	return body, nil
}

// IsBlocked сообщает, была ли ошибка отказом Avito.
func IsBlocked(err error) bool {
	var be *BlockedError
	return errors.As(err, &be)
}
