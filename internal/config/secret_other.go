//go:build !windows

package config

// На не-Windows платформах DPAPI нет: токен хранится как есть.
// Приложение рассчитано на Windows, этот файл нужен только для сборки
// и тестов на других ОС.

func protectSecret(plain []byte) ([]byte, error) { return plain, nil }

func unprotectSecret(enc []byte) ([]byte, error) { return enc, nil }
