//go:build windows

package browser

import (
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

// Chrome запоминает положение окна в профиле. Парсер запускает его за
// пределами экрана (--window-position=-32000,-32000), и после этого окно
// входа открывается там же — человек его просто не видит. Поэтому окно
// входа принудительно переносим на видимую часть экрана.
var (
	user32                     = syscall.NewLazyDLL("user32.dll")
	procEnumWindows            = user32.NewProc("EnumWindows")
	procGetWindowThreadProcess = user32.NewProc("GetWindowThreadProcessId")
	procGetWindowRect          = user32.NewProc("GetWindowRect")
	procMoveWindow             = user32.NewProc("MoveWindow")
	procShowWindow             = user32.NewProc("ShowWindow")
	procIsWindowVisible        = user32.NewProc("IsWindowVisible")
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

// bringOnScreen переносит главное окно процесса Chrome в видимую область.
// Ждёт появления окна до 10 секунд: Chrome создаёт его не мгновенно.
func bringOnScreen(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := uint32(cmd.Process.Pid)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		moved := moveWindowsOf(pid)
		if moved {
			return
		}
		time.Sleep(400 * time.Millisecond)
	}
}

func moveWindowsOf(pid uint32) bool {
	moved := false
	cb := syscall.NewCallback(func(hwnd uintptr, _ uintptr) uintptr {
		var winPID uint32
		procGetWindowThreadProcess.Call(hwnd, uintptr(unsafe.Pointer(&winPID)))
		if winPID != pid {
			return 1
		}
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		var r winRect
		ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		if ok == 0 {
			return 1
		}
		w := r.Right - r.Left
		h := r.Bottom - r.Top
		// Главное окно браузера; служебные окна Chrome меньше.
		if w < 600 || h < 400 {
			return 1
		}
		procShowWindow.Call(hwnd, 9) // SW_RESTORE
		procMoveWindow.Call(hwnd, 80, 60, 1300, 900, 1)
		moved = true
		return 0 // дальше не перечисляем
	})
	procEnumWindows.Call(cb, 0)
	return moved
}
