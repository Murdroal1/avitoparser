package config

import (
	"encoding/base64"
	"strings"
)

// secretPrefix помечает зашифрованный токен в config.json, чтобы при
// чтении было понятно: это не открытый текст, а blob DPAPI.
const secretPrefix = "dpapi:"

// EncryptToken шифрует токен средствами ОС (DPAPI на Windows).
// Пустой токен остаётся пустым; уже зашифрованный не трогаем.
func EncryptToken(token string) (string, error) {
	token = strings.TrimSpace(token)
	if token == "" || strings.HasPrefix(token, secretPrefix) {
		return token, nil
	}
	b, err := protectSecret([]byte(token))
	if err != nil {
		return "", err
	}
	return secretPrefix + base64.StdEncoding.EncodeToString(b), nil
}

// DecryptToken расшифровывает токен из конфига. Старые конфиги с открытым
// токеном читаются как есть — человеку не придётся ничего перенастраивать.
func DecryptToken(stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	if !strings.HasPrefix(stored, secretPrefix) {
		return stored, nil
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(stored, secretPrefix))
	if err != nil {
		return "", err
	}
	b, err := unprotectSecret(raw)
	if err != nil {
		return "", err
	}
	return string(b), nil
}
