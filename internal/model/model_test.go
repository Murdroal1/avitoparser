package model

import "testing"

func TestDetect(t *testing.T) {
	cases := map[string]string{
		"GoPro Hero 4 Black":             "HERO4",
		"Экшн-камера GoPro HERO4 silver": "HERO4",
		"GoPro hero 4 session":           "HERO4 Session",
		"GoPro HERO5 Session":            "HERO5 Session",
		"GoPro Hero 5":                   "HERO5",
		"Gopro Hero 7 black, комплект":   "HERO7",
		"GoPro HERO8 Black":              "HERO8",
		"GoPro Hero 9":                   "HERO9",
		"GoPro HERO 10 Black":            "HERO10",
		"GoPro Hero11 mini":              "HERO11 Mini",
		"GoPro hero 11 black":            "HERO11",
		"GoPro HERO12 Black":             "HERO12",
		"GoPro Hero 13":                  "HERO13",
		"GoPro hero black 13":            "HERO13",
		"Go pro black 12":                "HERO12",
		"GoPro MAX 360":                  "GoPro MAX",
		"GoPro Hero Max 2":               "GoPro MAX 2",
		"Gopro hero MAX2":                "GoPro MAX 2",
		"GoPro 360 MAX 2 8K":             "GoPro MAX 2",
		"GoPro Serie Mission 1 Pro":      "GoPro Mission 1",
		"Go pro mission 1 PRO":           "GoPro Mission 1",
		"GoPro Hero 4K":                  "",
		"GoPro Fusion":                   "GoPro Fusion",
		"ГоуПро 4":                       "HERO4",
		"гопро герой 3+":                 "HERO3+",
		"GoPro Hero 3 silver":            "HERO3",
		"GoPro session 5":                "HERO5 Session",
		"Экшн камера Xiaomi":             "",
		"GoPro Hero 12 + GoPro Hero 4":   "HERO12",
	}

	for in, want := range cases {
		if got := Detect(in); got != want {
			t.Errorf("Detect(%q) = %q, ожидалось %q", in, got, want)
		}
	}
}

func TestIsGoPro(t *testing.T) {
	yes := []string{"GoPro Hero 4", "гопро 5", "Go Pro 9", "Hero 8 black", "Экшн камера GOPRO"}
	no := []string{"Экшн камера Xiaomi", "Sony FDR-X3000", "штатив для камеры"}

	for _, s := range yes {
		if !IsGoPro(s) {
			t.Errorf("IsGoPro(%q) = false, ожидалось true", s)
		}
	}
	for _, s := range no {
		if IsGoPro(s) {
			t.Errorf("IsGoPro(%q) = true, ожидалось false", s)
		}
	}
}

func TestTextIncludesDesc(t *testing.T) {
	l := Listing{Title: "Экшн камера", Desc: "GoPro hero 6 black"}
	if got := Detect(l.Text()); got != "HERO6" {
		t.Errorf("модель по описанию = %q, ожидалось HERO6", got)
	}
}
