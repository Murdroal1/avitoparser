package scan

import (
	"goprowatch/internal/classify"
	"goprowatch/internal/model"
	"goprowatch/internal/source"
)

// verify открывает страницу объявления и перепроверяет его по полному
// описанию: модель и фильтр рабочих. Возвращает объявление со страницы,
// модель и прошло ли объявление фильтр. Ошибка сети/разбора отделена,
// чтобы не помечать объявление просмотренным.
func verify(src source.Source, l model.Listing) (model.Listing, string, bool, error) {
	if l.URL == "" {
		return l, model.Detect(l.Text()), classify.OK(l.Text()), nil
	}
	item, err := src.Item(l.URL)
	if err != nil {
		return l, "", false, err
	}
	if item.ID == "" {
		item.ID = l.ID
	}
	if item.URL == "" {
		item.URL = l.URL
	}
	if item.Price <= 0 {
		item.Price = l.Price
	}
	full := item.Title + "\n" + item.Desc
	m := model.Detect(full)
	if m == "" {
		m = model.Detect(l.Text())
	}
	return item, m, classify.OK(full), nil
}
