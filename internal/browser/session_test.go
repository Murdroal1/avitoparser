package browser

import "testing"

func TestParseSession(t *testing.T) {
	cases := []struct {
		name string
		page string
		want SessionInfo
	}{
		{
			name: "профиль с именем",
			page: `<div data-marker="profile-sidebar"><div data-marker="profile-sidebar-head/avatar" title="Елисей"></div>` +
				`<div><strong>Елисей</strong></div></div>`,
			want: SessionInfo{LoggedIn: true, Name: "Елисей"},
		},
		{
			name: "имя только в strong",
			page: `<div data-marker="profile-sidebar"><div><strong>Мария</strong></div></div>`,
			want: SessionInfo{LoggedIn: true, Name: "Мария"},
		},
		{
			name: "страница входа",
			page: `<div data-marker="login"><form>Войти</form></div>`,
			want: SessionInfo{LoggedIn: false, Name: ""},
		},
		{
			name: "html-сущности в имени",
			page: `<div data-marker="profile-sidebar"><div data-marker="profile-sidebar-head/avatar" title="Дарья &amp; Ко"></div></div>`,
			want: SessionInfo{LoggedIn: true, Name: "Дарья & Ко"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := parseSession(tc.page)
			if got != tc.want {
				t.Fatalf("parseSession() = %+v, want %+v", got, tc.want)
			}
		})
	}
}
