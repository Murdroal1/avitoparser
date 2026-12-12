// Package stats строит типичный диапазон цен по модели.
package stats

import (
	"math"
	"sort"
	"time"
)

// Range — то, что остаётся от таблицы объявлений после базового сбора.
type Range struct {
	Model   string `json:"model"`
	Low     int    `json:"low"`
	Median  int    `json:"median"`
	High    int    `json:"high"`
	Count   int    `json:"count"`
	Updated int64  `json:"updated"`
}

// Build считает квартили по ценам одной модели.
func Build(name string, prices []int, now int64) Range {
	ps := make([]int, 0, len(prices))
	for _, p := range prices {
		if p > 0 {
			ps = append(ps, p)
		}
	}
	sort.Ints(ps)
	return Range{
		Model:   name,
		Low:     percentile(ps, 0.25),
		Median:  percentile(ps, 0.50),
		High:    percentile(ps, 0.75),
		Count:   len(ps),
		Updated: now,
	}
}

func percentile(sorted []int, p float64) int {
	switch len(sorted) {
	case 0:
		return 0
	case 1:
		return sorted[0]
	}
	idx := p * float64(len(sorted)-1)
	lo := int(math.Floor(idx))
	hi := lo + 1
	if hi >= len(sorted) {
		return sorted[len(sorted)-1]
	}
	frac := idx - float64(lo)
	v := float64(sorted[lo])*(1-frac) + float64(sorted[hi])*frac
	return int(math.Round(v))
}

// Floor — граница, ниже которой цена считается аномально низкой.
func (r Range) Floor(ratio float64) int {
	return int(math.Round(float64(r.Median) * ratio))
}

// Age показывает, сколько прошло с момента последнего пересчёта.
func (r Range) Age(now time.Time) time.Duration {
	if r.Updated == 0 {
		return 0
	}
	return now.Sub(time.Unix(r.Updated, 0))
}
