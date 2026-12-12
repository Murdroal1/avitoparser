package stats

import "testing"

func TestBuildQuartiles(t *testing.T) {
	// Типичный набор цен GoPro Hero 4: от 3 до 9 тысяч.
	prices := []int{3000, 3500, 4000, 4200, 4500, 4800, 5000, 5500, 6000, 9000}
	r := Build("HERO4", prices, 1000)

	if r.Count != 10 {
		t.Fatalf("Count = %d, ожидалось 10", r.Count)
	}
	// Квартили считаются линейной интерполяцией, поэтому 4000/4200 -> 4050.
	if r.Low != 4050 {
		t.Errorf("Low = %d, ожидалось 4050", r.Low)
	}
	if r.Median != 4650 {
		t.Errorf("Median = %d, ожидалось 4650", r.Median)
	}
	if r.High != 5375 {
		t.Errorf("High = %d, ожидалось 5375", r.High)
	}
}

func TestBuildSingle(t *testing.T) {
	r := Build("HERO4", []int{5000}, 1)
	if r.Low != 5000 || r.Median != 5000 || r.High != 5000 || r.Count != 1 {
		t.Errorf("одна цена должна заполнить весь диапазон, получено %+v", r)
	}
}

func TestBuildSkipsZero(t *testing.T) {
	r := Build("HERO4", []int{0, 4000, 0, 6000}, 1)
	if r.Count != 2 {
		t.Errorf("Count = %d, нулевые цены должны отбрасываться", r.Count)
	}
}

func TestFloor(t *testing.T) {
	r := Range{Median: 5000}
	if got := r.Floor(0.65); got != 3250 {
		t.Errorf("Floor(0.65) = %d, ожидалось 3250", got)
	}
}

func TestOutlierDoesNotShiftMedian(t *testing.T) {
	prices := []int{4000, 4200, 4400, 4500, 4600, 4700, 4800, 5000, 5200, 50000}
	r := Build("HERO4", prices, 1)
	if r.Median > 5000 {
		t.Errorf("медиана %d не должна расти от одного завышенного объявления", r.Median)
	}
}
