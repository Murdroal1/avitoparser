// Package model описывает объявление и распознаёт модель GoPro по тексту.
package model

import (
	"regexp"
	"strings"
)

// Listing — одно объявление в том виде, в котором его нужно сравнивать.
type Listing struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Desc     string `json:"desc,omitempty"`
	Price    int    `json:"price"`
	URL      string `json:"url,omitempty"`
	Seller   string `json:"seller,omitempty"`
	Location string `json:"location,omitempty"`
}

// Text — заголовок и описание вместе: модель и состояние ищутся по обоим.
func (l Listing) Text() string { return l.Title + "\n" + l.Desc }

var spaceRE = regexp.MustCompile(`[\s\x{00a0}\x{2007}\x{2009}\x{202f}]+`)

// В описаниях Avito часто встречается неразрывный пробел. Без замены на
// обычный «не\u00a0работает» не ловится правилами отказа.
var normalizer = strings.NewReplacer(
	"ё", "е",
	"–", "-",
	"—", "-",
	"«", " ",
	"»", " ",
	"\u00a0", " ",
	"\u2007", " ",
	"\u2009", " ",
	"\u202f", " ",
	"\u200b", "",
)

// Normalize приводит текст к нижнему регистру и убирает различия в записи.
func Normalize(s string) string {
	s = normalizer.Replace(strings.ToLower(s))
	return spaceRE.ReplaceAllString(strings.TrimSpace(s), " ")
}

func re(p string) *regexp.Regexp { return regexp.MustCompile(p) }

// brand — как люди пишут "GoPro": латиницей, кириллицей, слитно и раздельно.
const brand = `(?:gopro|go\s?pro|гопро|гоу\s?про|го\s*-?\s*про|герой|hero)`

type def struct {
	Name string
	Re   []*regexp.Regexp
}

// Порядок важен: более конкретная модель проверяется раньше общей.
// modelFiller допускает слова между брендом и моделью:
// «GoPro hero black 13», «GoPro Serie Mission 1», «GoPro 360 MAX 2».
const modelFiller = `(?:\s*(?:hero|black|white|silver|blue|serie|series|серия|360|камера|camera))*`

var defs = []def{
	{"GoPro MAX 2", []*regexp.Regexp{
		re(brand + modelFiller + `\s*max\s*2\b`),
		re(brand + modelFiller + `\s*макс\s*2\b`),
	}},
	{"GoPro Mission 1", []*regexp.Regexp{
		re(brand + modelFiller + `\s*mission\s*1\b`),
		re(brand + modelFiller + `\s*мишн\s*1\b`),
	}},
	{"GoPro MAX", []*regexp.Regexp{
		re(brand + modelFiller + `\s*max\b`),
		re(brand + modelFiller + `\s*макс\b`),
	}},
	{"GoPro Fusion", []*regexp.Regexp{
		re(brand + `\s*fusion|` + brand + `\s*фьюжн|\bfusion\s*360\b`),
	}},
	{"HERO13", []*regexp.Regexp{re(brand + modelFiller + `\s*-?\s*13\b`)}},
	{"HERO12", []*regexp.Regexp{re(brand + modelFiller + `\s*-?\s*12\b`)}},
	{"HERO11 Mini", []*regexp.Regexp{
		re(`hero\s*11\s*mini|gopro\s*11\s*mini|гопро\s*11\s*мини`),
	}},
	{"HERO11", []*regexp.Regexp{re(brand + modelFiller + `\s*-?\s*11\b`)}},
	{"HERO10", []*regexp.Regexp{re(brand + modelFiller + `\s*-?\s*10\b`)}},
	{"HERO9", []*regexp.Regexp{re(brand + modelFiller + `\s*-?\s*9\b`)}},
	{"HERO8", []*regexp.Regexp{re(brand + modelFiller + `\s*-?\s*8\b`)}},
	{"HERO7", []*regexp.Regexp{re(brand + modelFiller + `\s*-?\s*7\b`)}},
	{"HERO6", []*regexp.Regexp{re(brand + modelFiller + `\s*-?\s*6\b`)}},
	{"HERO5 Session", []*regexp.Regexp{
		re(`(?:hero|гопро|гоупро|gopro)\s*5\s*session`),
		re(`(?:hero|гопро|гоупро|gopro)\s*session\s*5\b`),
	}},
	{"HERO5", []*regexp.Regexp{re(brand + modelFiller + `\s*-?\s*5\b`)}},
	{"HERO4 Session", []*regexp.Regexp{
		re(`(?:hero|гопро|гоупро|gopro)\s*4\s*session`),
		re(`(?:hero|гопро|гоупро|gopro)\s*session\s*4\b`),
	}},
	{"HERO4", []*regexp.Regexp{re(brand + modelFiller + `\s*-?\s*4\b`)}},
	{"HERO3+", []*regexp.Regexp{
		re(brand + modelFiller + `\s*3\s*(?:\+|plus|плюс)`),
	}},
	{"HERO3", []*regexp.Regexp{re(brand + modelFiller + `\s*-?\s*3\b`)}},
	{"HERO (2018)", []*regexp.Regexp{
		re(`(?:gopro\s*)?hero\s*\(?2018`),
	}},
	{"Session", []*regexp.Regexp{
		re(`(?:gopro|гопро)\s*session|\bhero\s*session\b`),
	}},
}

// Detect возвращает каноническое имя модели или пустую строку.
func Detect(text string) string {
	n := Normalize(text)
	for _, d := range defs {
		for _, r := range d.Re {
			if r.MatchString(n) {
				return d.Name
			}
		}
	}
	return ""
}

var (
	goProRE = re(`gopro|go\s?pro|гопро|gopro`)
	heroRE  = re(`\bhero\s*[-]?\s*\d`)

	multiGenRE     = re(`(?:hero|gopro|go\s?pro|гопро|гоу\s?про|го\s*-?\s*про|герой)\s*-?\s*((?:3\+)|(?:[3-9]\b)|(?:1[0-3]\b))`)
	multiSlashRE   = re(`/\s*((?:3\+)|(?:[3-9]\b)|(?:1[0-3]\b))`)
	multiMaxRE     = re(`\bmax\b`)
	multiMissionRE = re(`\bmission\s*1\b|\bмишн\s*1\b`)
	multiFusionRE  = re(`\bfusion\b|\bфьюжн\b`)
)

// Multi сообщает, что в заголовке перечислено несколько разных камер
// («Hero 10 + Hero 9», «Hero 4k/13/Mission1/Max 2»). Такие объявления
// нельзя относить к статистике одной модели: это комплект или список.
func Multi(text string) bool {
	n := Normalize(text)
	set := map[string]bool{}
	add := func(name string) { set[name] = true }

	for _, m := range multiGenRE.FindAllStringSubmatch(n, -1) {
		add("HERO" + strings.TrimSuffix(m[1], "+"))
	}
	for _, m := range multiSlashRE.FindAllStringSubmatch(n, -1) {
		add("HERO" + strings.TrimSuffix(m[1], "+"))
	}
	if multiMaxRE.MatchString(n) {
		add("MAX")
	}
	if multiMissionRE.MatchString(n) {
		add("MISSION")
	}
	if multiFusionRE.MatchString(n) {
		add("FUSION")
	}
	return len(set) > 1
}

// IsGoPro отсекает объявления, которые к GoPro не относятся вовсе.
func IsGoPro(text string) bool {
	n := Normalize(text)
	return goProRE.MatchString(n) || heroRE.MatchString(n)
}
