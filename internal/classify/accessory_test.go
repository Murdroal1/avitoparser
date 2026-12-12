package classify

import "testing"

func TestLooksAccessory(t *testing.T) {
	yes := []string{"Чехол GoPro Hero 10", "Кронштейн для GoPro", "Аккумулятор GoPro Hero 9", "Карта памяти для GoPro"}
	no := []string{"GoPro Hero 10 Black", "Камера GoPro в кейсе", "GoPro Hero 9 + чехол в комплекте"}
	for _, s := range yes {
		if !LooksAccessory(s) {
			t.Errorf("не распознан аксессуар: %q", s)
		}
	}
	for _, s := range no {
		if LooksAccessory(s) {
			t.Errorf("ложное срабатывание: %q", s)
		}
	}
}
