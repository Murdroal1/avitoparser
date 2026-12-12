package browser

import "testing"

func TestIsFirewallByTitle(t *testing.T) {
	normal := `<html><head><title>Авито — Объявления на сайте Авито</title></head>` +
		`<body><script>var msg="Пройти проверку";</script></body></html>`
	if isFirewall(normal) {
		t.Fatal("обычная страница со словом «Пройти проверку» в скрипте принята за заглушку")
	}

	firewall := `<html><head><title>Доступ ограничен: проблема с IP</title></head>` +
		`<body>Доступ ограничен</body></html>`
	if !isFirewall(firewall) {
		t.Fatal("заглушка с проверкой IP не распознана по заголовку")
	}
}
