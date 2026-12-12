// Package store хранит базовые цены и отметки о просмотренных объявлениях.
package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"goprowatch/internal/stats"
)

const currentVersion = 2

// Watch — объявление из вотчлиста: за его ценой следим отдельно,
// потому что снижение не поднимает объявление в сортировке по дате.
type Watch struct {
	URL             string `json:"url"`
	Model           string `json:"model"`
	Price           int    `json:"price"`
	LastCheck       int64  `json:"last_check"`
	LastNotice      int64  `json:"last_notice"`
	LastNoticePrice int    `json:"last_notice_price"`
	Fails           int    `json:"fails"`
}

// Resolved — результат проверки страницы объявления: уточнённая модель
// и прошло ли объявление фильтр рабочих.
type Resolved struct {
	Model string `json:"model"`
	OK    bool   `json:"ok"`
	TS    int64  `json:"ts"`
}

// State — единственный файл, который остаётся после базового сбора:
// диапазоны цен по моделям и ID уже обработанных объявлений.
type State struct {
	Version   int                    `json:"version"`
	Updated   int64                  `json:"updated"`
	Baselines map[string]stats.Range `json:"baselines"`
	Seen      map[string]int64       `json:"seen"`
	Watch     map[string]Watch       `json:"watch"`
	Resolved  map[string]Resolved    `json:"resolved"`
	SiteTotal int                    `json:"site_total"`
	FetchedAt int64                  `json:"fetched_at"`
}

// New создаёт пустое состояние.
func New() *State {
	return &State{
		Version:   currentVersion,
		Baselines: map[string]stats.Range{},
		Seen:      map[string]int64{},
		Watch:     map[string]Watch{},
		Resolved:  map[string]Resolved{},
	}
}

// Load читает состояние; отсутствующий файл — это пустое состояние, а не ошибка.
func Load(path string) (*State, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return New(), nil
		}
		return nil, err
	}
	s := New()
	if err := json.Unmarshal(b, s); err != nil {
		return nil, err
	}
	// Состояние v1 совместимо по данным, достаточно поднять версию.
	if s.Version < currentVersion {
		s.Version = currentVersion
	}
	if s.Baselines == nil {
		s.Baselines = map[string]stats.Range{}
	}
	if s.Seen == nil {
		s.Seen = map[string]int64{}
	}
	if s.Watch == nil {
		s.Watch = map[string]Watch{}
	}
	if s.Resolved == nil {
		s.Resolved = map[string]Resolved{}
	}
	return s, nil
}

// Save пишет состояние атомарно, чтобы обрыв питания не оставил битый файл.
func (s *State) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	s.Updated = time.Now().Unix()
	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// PruneSeen забывает объявления, которые не встречались дольше ttl,
// и убирает связанные с ними записи вотчлиста и кэша проверок.
// Возвращает число удалённых из Seen.
func (s *State) PruneSeen(ttl time.Duration) int {
	cut := time.Now().Add(-ttl).Unix()
	n := 0
	for id, ts := range s.Seen {
		if ts < cut {
			delete(s.Seen, id)
			n++
		}
	}
	for id := range s.Watch {
		if _, ok := s.Seen[id]; !ok {
			delete(s.Watch, id)
		}
	}
	for id := range s.Resolved {
		if _, ok := s.Seen[id]; !ok {
			delete(s.Resolved, id)
		}
	}
	return n
}
