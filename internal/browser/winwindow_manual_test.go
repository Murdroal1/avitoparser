//go:build windows

package browser

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"
)

// Проверка вручную: показывает окно Chrome и убирает его за экран.
// Запуск: set BROWSER_WINDOW_TEST=1 && go test ./internal/browser -run TestShowParkWindow -v
func TestShowParkWindow(t *testing.T) {
	if os.Getenv("BROWSER_WINDOW_TEST") == "" {
		t.Skip("ручная проверка окна")
	}
	dir := filepath.Join(os.TempDir(), "chrome_show_park_test")
	c, err := Start(Options{ChromePath: DefaultChromePath(), UserDir: dir, Headed: true})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	defer c.Close()
	time.Sleep(3 * time.Second)

	rect := func() winRect {
		var r winRect
		for _, h := range browserWindows(uint32(c.cmd.Process.Pid)) {
			procGetWindowRect.Call(h, uintptr(unsafe.Pointer(&r)))
			return r
		}
		return r
	}

	if !c.showBrowserWindow() {
		t.Fatal("окно не найдено")
	}
	time.Sleep(1500 * time.Millisecond)
	r := rect()
	t.Logf("после показа: %+v", r)
	if r.Left < -1000 {
		t.Fatalf("окно не показалось: %+v", r)
	}

	c.parkBrowserWindow()
	time.Sleep(1500 * time.Millisecond)
	r = rect()
	t.Logf("после уборки: %+v", r)
	if r.Left > -1000 {
		t.Fatalf("окно не убрано: %+v", r)
	}
}
