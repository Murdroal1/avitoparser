//go:build windows

// Package autostart управляет запуском приложения вместе с Windows
// через ключ HKCU\Software\Microsoft\Windows\CurrentVersion\Run.
package autostart

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows/registry"
)

const (
	runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
	value  = "Avitoparser"
)

// ExePath — путь к текущему исполняемому файлу.
func ExePath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return exe, nil
}

// Enabled сообщает, включён ли автозапуск. Читаем реестр напрямую:
// запуск reg.exe показывал бы консольное окно поверх приложения.
func Enabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetStringValue(value)
	return err == nil && v != ""
}

// Command возвращает текущую команду автозапуска из реестра.
// Пустая строка означает, что запись отсутствует.
func Command() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetStringValue(value)
	if err != nil {
		return ""
	}
	return v
}

// Set включает или выключает автозапуск с флагом --minimized.
func Set(enabled bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	if !enabled {
		if err := k.DeleteValue(value); err != nil && err != registry.ErrNotExist {
			return err
		}
		return nil
	}
	exe, err := ExePath()
	if err != nil {
		return err
	}
	arg := fmt.Sprintf(`"%s" --minimized`, exe)
	return k.SetStringValue(value, arg)
}
