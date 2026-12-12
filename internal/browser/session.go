package browser

import (
	"errors"
	"html"
	"regexp"
	"strings"
	"time"
)

// SessionInfo — что удалось узнать о входе в Avito под текущим профилем.
type SessionInfo struct {
	LoggedIn bool
	Name     string
}

var (
	// Имя в сайдбаре профиля: <div data-marker="profile-sidebar-head/avatar" title="Имя" ...>
	profileNameRE = regexp.MustCompile(`data-marker="profile-sidebar-head/avatar"[^>]*?title="([^"]+)"`)
	// Запасной вариант, если Avito поменяет порядок атрибутов.
	profileStrongRE = regexp.MustCompile(`(?s)data-marker="profile-sidebar".{0,1000}?<strong[^>]*>([^<]{1,80})</strong>`)
)

// FetchSession открывает страницу профиля Avito в текущем профиле Chrome
// и вытаскивает имя аккаунта. Если Avito показывает форму входа,
// LoggedIn=false и Name пустой.
func (c *Chrome) FetchSession(pageURL string) (SessionInfo, error) {
	page, err := c.fetch(pageURL, 35*time.Second,
		`document.querySelector('[data-marker="profile-sidebar-head/avatar"]') || document.querySelector('[data-marker="login"]') || document.querySelector('[data-marker="header/username-button"]') ? 1 : 0`,
		2500*time.Millisecond)
	if err != nil {
		return SessionInfo{}, err
	}
	if isFirewall(page) {
		return SessionInfo{}, errors.New("Avito временно ограничил IP — откройте окно входа и пройдите проверку")
	}
	return parseSession(page), nil
}

// parseSession вытаскивает имя и признак входа из HTML страницы профиля.
// Вынесено отдельно, чтобы проверять разметку Avito обычным тестом.
func parseSession(page string) SessionInfo {
	name := ""
	if m := profileNameRE.FindStringSubmatch(page); len(m) > 1 {
		name = strings.TrimSpace(html.UnescapeString(m[1]))
	}
	if name == "" {
		if m := profileStrongRE.FindStringSubmatch(page); len(m) > 1 {
			name = strings.TrimSpace(html.UnescapeString(m[1]))
		}
	}

	// Сайдбар профиля есть только у авторизованного пользователя.
	logged := name != "" && strings.Contains(page, `data-marker="profile-sidebar"`)
	return SessionInfo{LoggedIn: logged, Name: name}
}
