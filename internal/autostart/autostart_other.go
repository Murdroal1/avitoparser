//go:build !windows

// Package autostart: на не-Windows автозапуска нет, приложение ведь
// рассчитано на Windows. Заглушка нужна только для сборки и тестов.
package autostart

import "os"

func ExePath() (string, error) { return os.Executable() }

func Enabled() bool { return false }

func Command() string { return "" }

func Set(enabled bool) error { return nil }
