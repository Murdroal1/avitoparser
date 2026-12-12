package service

import (
	"bytes"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"

	"goprowatch/internal/browser"
)

// AvitoSession — состояние входа в Avito для верхней панели приложения.
type AvitoSession struct {
	LoggedIn  bool   `json:"loggedIn"`
	Name      string `json:"name"`
	CheckedAt string `json:"checkedAt"`
	Checking  bool   `json:"checking"`
	Error     string `json:"error"`
}

func (s *Service) sessionPath() string {
	return filepath.Join(filepath.Dir(s.cfgPath), "data", "session.json")
}

// loadSessionLocked поднимает последний известный результат с диска.
// Вызывается под sessionMu.
func (s *Service) loadSessionLocked() {
	if s.sessionLoaded {
		return
	}
	s.sessionLoaded = true
	b, err := os.ReadFile(s.sessionPath())
	if err != nil {
		return
	}
	// Файл могли отредактировать в блокноте — снимаем BOM.
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	var cached AvitoSession
	if err := json.Unmarshal(b, &cached); err != nil {
		return
	}
	cached.Checking = false
	s.session = cached
}

// AvitoSessionInfo отдаёт последний известный статус входа без запуска Chrome.
func (s *Service) AvitoSessionInfo() AvitoSession {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	s.loadSessionLocked()
	st := s.session
	st.Checking = s.sessionChecking
	return st
}

// CheckAvitoSession запускает проверку в фоне и сразу возвращает текущий
// статус. Фронтенд опрашивает AvitoSessionInfo и обновляет плашку аккаунта.
func (s *Service) CheckAvitoSession() AvitoSession {
	s.sessionMu.Lock()
	s.loadSessionLocked()
	if s.sessionChecking {
		st := s.session
		st.Checking = true
		s.sessionMu.Unlock()
		return st
	}
	s.sessionChecking = true
	s.session.Checking = true
	s.session.Error = ""
	st := s.session
	s.sessionMu.Unlock()

	go s.runSessionCheck()
	return st
}

func (s *Service) setSessionError(text string) {
	s.sessionMu.Lock()
	s.session.Error = text
	s.session.Checking = false
	s.sessionMu.Unlock()
	log.Printf("Проверка входа в Avito: %s", text)
}

func (s *Service) runSessionCheck() {
	defer func() {
		s.sessionMu.Lock()
		s.sessionChecking = false
		s.session.Checking = false
		s.sessionMu.Unlock()
	}()

	s.mu.Lock()
	busy := s.scanning || s.loginOpen
	s.mu.Unlock()
	if busy {
		s.setSessionError("Chrome занят сканом или окном входа")
		return
	}
	// Не запускаем второй Chrome поверх скана: netMu сериализует всю
	// сетевую работу с Avito.
	if !s.netMu.TryLock() {
		s.setSessionError("Chrome занят сканом или окном входа")
		return
	}
	defer s.netMu.Unlock()

	cfg := s.LoadConfig()
	profile := cfg.ChromeProfile
	if profile == "" {
		profile = filepath.Join(filepath.Dir(s.statePath(cfg)), "chrome")
	}

	ch, err := browser.Start(browser.Options{
		ChromePath: cfg.ChromePath,
		UserDir:    profile,
		Headed:     true,
	})
	if err != nil {
		s.setSessionError("не удалось проверить вход: " + err.Error())
		return
	}
	defer ch.Close()

	info, err := ch.FetchSession("https://www.avito.ru/profile")
	if err != nil {
		s.setSessionError("не удалось проверить вход: " + err.Error())
		return
	}

	s.sessionMu.Lock()
	s.sessionLoaded = true
	s.session.LoggedIn = info.LoggedIn
	s.session.Name = info.Name
	s.session.CheckedAt = time.Now().Format(time.RFC3339)
	s.session.Error = ""
	st := s.session
	s.sessionMu.Unlock()

	if b, err := json.MarshalIndent(st, "", "  "); err == nil {
		if err := os.MkdirAll(filepath.Dir(s.sessionPath()), 0o755); err == nil {
			_ = os.WriteFile(s.sessionPath(), append(b, '\n'), 0o644)
		}
	}

	if info.LoggedIn {
		log.Printf("Avito: вход выполнен")
	} else {
		log.Printf("Avito: вход не выполнен — откройте окно входа и авторизуйтесь")
	}
}
