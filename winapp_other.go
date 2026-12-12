//go:build !windows

package main

// Заглушки для не-Windows сборок: приложение всё равно собирается
// только под Windows, но пакет должен компилироваться везде.

func appWindowVisible() bool      { return true }
func appShowWindowNative() bool   { return false }
func acquireSingleInstance() bool { return true }
func requestShowExisting()        {}
func showRequestPath() string     { return "" }
