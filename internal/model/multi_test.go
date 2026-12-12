package model

import "testing"

func TestMulti(t *testing.T) {
	cases := []struct {
		text string
		want bool
	}{
		{"GoPro Hero 10 Black", false},
		{"GoPro Hero 10 + Hero 9 на запчасти", true},
		{"Go Pro Hero 4k/13/Mission1/Max 2", true},
		{"Экшн камера GoPro hero 4к", false}, // 4к — не поколение 4
		{"GoPro Max", false},
		{"HERO11 Mini", false},
	}
	for _, c := range cases {
		if got := Multi(c.text); got != c.want {
			t.Errorf("Multi(%q)=%v, want %v", c.text, got, c.want)
		}
	}
}

func TestNewModels(t *testing.T) {
	if got := Detect("GoPro MAX 2"); got != "GoPro MAX 2" {
		t.Fatalf("MAX 2: %q", got)
	}
	if got := Detect("GoPro Mission 1 Pro"); got != "GoPro Mission 1" {
		t.Fatalf("Mission 1: %q", got)
	}
}
