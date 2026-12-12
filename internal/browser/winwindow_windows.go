//go:build windows

package browser

import (
	"syscall"
	"unsafe"
)

// Парсер держит окно Chrome за пределами экрана, чтобы оно не мешало.
// Но когда Avito показывает проверку IP, страницу нужно показать человеку.
// Показываем окно на время проверки, потом убираем обратно.

const (
	swMinimize = 6
	swRestore  = 9

	// offScreen — координата -32000 в виде, который принимает WinAPI.
	offScreen = uintptr(uint32(0xFFFF8300))
)

var (
	procGetClassNameW        = user32.NewProc("GetClassNameW")
	procSetForegroundWindowW = user32.NewProc("SetForegroundWindow")
)

// browserWindows перечисляет главные окна Chrome заданного процесса.
// Окно свернутого браузера имеет крошечный прямоугольник, поэтому ищем по
// классу, а не по размеру: Chrome_WidgetWin_1 — рамка браузера.
func browserWindows(pid uint32) []uintptr {
	var main, other []uintptr
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var winPID uint32
		procGetWindowThreadProcess.Call(hwnd, uintptr(unsafe.Pointer(&winPID)))
		if winPID != pid {
			return 1
		}
		var buf [64]uint16
		n, _, _ := procGetClassNameW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		switch syscall.UTF16ToString(buf[:n]) {
		case "Chrome_WidgetWin_1":
			main = append(main, hwnd)
		case "Chrome_WidgetWin_0":
			other = append(other, hwnd)
		}
		return 1
	})
	procEnumWindows.Call(cb, 0)
	if len(main) > 0 {
		return main
	}
	return other
}

// showBrowserWindow выводит окно Chrome на экран и поднимает его.
func (c *Chrome) showBrowserWindow() bool {
	if c.cmd == nil || c.cmd.Process == nil {
		return false
	}
	windows := browserWindows(uint32(c.cmd.Process.Pid))
	if len(windows) == 0 {
		return false
	}
	for _, h := range windows {
		procShowWindow.Call(h, swRestore)
		procMoveWindow.Call(h, 80, 60, 1300, 900, 1)
	}
	procSetForegroundWindowW.Call(windows[0])
	return true
}

// parkBrowserWindow убирает окно Chrome за край экрана и сворачивает.
func (c *Chrome) parkBrowserWindow() {
	if c.cmd == nil || c.cmd.Process == nil {
		return
	}
	for _, h := range browserWindows(uint32(c.cmd.Process.Pid)) {
		// Сначала уводим за экран, потом сворачиваем: если свернуть
		// раньше, Chrome запоминает прежнее место и возвращается туда.
		procMoveWindow.Call(h, offScreen, offScreen, 1300, 900, 1)
		procShowWindow.Call(h, swMinimize)
	}
}
