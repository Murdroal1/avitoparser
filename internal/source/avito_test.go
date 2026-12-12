package source

import "testing"

func TestSearchURL(t *testing.T) {
	a := NewAvito(nil, []string{"all"}, "", "", "gopro", 3, 0)

	cases := []struct {
		region string
		page   int
		want   string
	}{
		{
			region: "all",
			page:   1,
			want:   "https://www.avito.ru/all/audio_i_video/videokamery/ekshn_kamery/gopro-ASgBAgICA0SIAroJ0sYXtLKaA_qAGJTmxhU?q=gopro",
		},
		{
			region: "leningradskaya",
			page:   2,
			want:   "https://www.avito.ru/leningradskaya/audio_i_video/videokamery/ekshn_kamery/gopro-ASgBAgICA0SIAroJ0sYXtLKaA_qAGJTmxhU?p=2&q=gopro",
		},
		{
			region: "",
			page:   1,
			want:   "https://www.avito.ru/all/audio_i_video/videokamery/ekshn_kamery/gopro-ASgBAgICA0SIAroJ0sYXtLKaA_qAGJTmxhU?q=gopro",
		},
	}

	for _, c := range cases {
		if got := a.SearchURL(c.region, c.page); got != c.want {
			t.Errorf("SearchURL(%q, %d)\n получили: %s\n ожидали:  %s", c.region, c.page, got, c.want)
		}
	}
}

func TestSearchURLNoQuery(t *testing.T) {
	a := NewAvito(nil, nil, "", "", "", 1, 0)
	got := a.SearchURL("all", 1)
	want := "https://www.avito.ru/all/audio_i_video/videokamery/ekshn_kamery/gopro-ASgBAgICA0SIAroJ0sYXtLKaA_qAGJTmxhU"
	if got != want {
		t.Errorf("без q: получили %s", got)
	}
}
