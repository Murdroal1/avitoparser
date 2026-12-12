package source

import (
	"strings"
	"testing"
)

func TestSearchURLParams(t *testing.T) {
	a := NewAvito(nil, []string{"all"}, "", "", "gopro", 1, 0)
	u := a.SearchURLParams("all", 3, "104", 5001, 10000)
	for _, want := range []string{"p=3", "s=104", "pmin=5001", "pmax=10000", "q=gopro"} {
		if !strings.Contains(u, want) {
			t.Fatalf("нет %q в %s", want, u)
		}
	}
}

func TestSearchURLParamsOmitsZeroPrice(t *testing.T) {
	a := NewAvito(nil, []string{"all"}, "", "", "gopro", 1, 0)
	u := a.SearchURLParams("all", 1, "104", 0, 0)
	if strings.Contains(u, "pmin") || strings.Contains(u, "pmax") {
		t.Fatalf("пустые границы не должны попадать в URL: %s", u)
	}
}
