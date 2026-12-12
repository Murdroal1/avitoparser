//go:build windows

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"unsafe"
)

// Окно Wails живёт в отдельном потоке и иногда не показывается после
// долгого сна в трее. Поэтому у нас есть прямой доступ к HWND: находим
// окно по классу wailsWindow и показываем его через WinAPI.
var (
	procAppFindWindow    = user32.NewProc("FindWindowW")
	procAppIsVisible     = user32.NewProc("IsWindowVisible")
	procAppIsIconic      = user32.NewProc("IsIconic")
	procAppShowWindow    = user32.NewProc("ShowWindow")
	procAppSetForeground = user32.NewProc("SetForegroundWindow")
	procAppSetWindowPos  = user32.NewProc("SetWindowPos")
	procCreateMutexW     = kernel32.NewProc("CreateMutexW")
)

var kernel32 = syscall.NewLazyDLL("kernel32.dll")

const (
	swRestoreApp       = 9
	swpNoSize          = 0x0001
	swpNoMove          = 0x0002
	swpShowWindow      = 0x0040
	errorAlreadyExists = 183
)

// showRequestPath — файл-сигнал «покажи окно». Второй запуск приложения
// оставляет его, а работающий экземпляр показывает окно и удаляет файл.
func showRequestPath() string {
	return filepath.Join(os.TempDir(), "avitoparser-show.request")
}

// appMainWindow ищет главное окно по классу и заголовку. FindWindow проще
// и надёжнее перебора всех окон: меньше вызовов WinAPI и не нужен callback.
func appMainWindow() uintptr {
	className, _ := syscall.UTF16PtrFromString("wailsWindow")
	title, _ := syscall.UTF16PtrFromString("Avitoparser")
	h, _, _ := procAppFindWindow.Call(
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
	)
	return h
}

// appWindowVisible — окно на экране и не свёрнуто.
func appWindowVisible() bool {
	h := appMainWindow()
	if h == 0 {
		return false
	}
	vis, _, _ := procAppIsVisible.Call(h)
	iconic, _, _ := procAppIsIconic.Call(h)
	return vis != 0 && iconic == 0
}

// appShowWindowNative показывает окно напрямую через WinAPI.
func appShowWindowNative() bool {
	h := appMainWindow()
	if h == 0 {
		return false
	}
	procAppShowWindow.Call(h, swRestoreApp)
	procAppSetWindowPos.Call(h, 0, 0, 0, 0, 0, swpNoSize|swpNoMove|swpShowWindow)
	procAppSetForeground.Call(h)
	return appWindowVisible()
}

// acquireSingleInstance не даёт запустить вторую копию: иначе два процесса
// делят профиль Chrome и второй экземпляр только мешает.
func acquireSingleInstance() bool {
	name, _ := syscall.UTF16PtrFromString("Local\\AvitoparserSingleInstance")
	h, _, err := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	if h == 0 {
		return true
	}
	if errno, ok := err.(syscall.Errno); ok && errno == errorAlreadyExists {
		return false
	}
	return true
}

// requestShowExisting просит уже запущенный экземпляр показать окно.
func requestShowExisting() {
	_ = os.WriteFile(showRequestPath(), []byte("show"), 0o644)
}
