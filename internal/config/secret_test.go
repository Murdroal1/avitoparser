package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTokenEncryptedAtRest(t *testing.T) {
	const token = "123456:ABC-DEF_test-token"
	enc, err := EncryptToken(token)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, secretPrefix) {
		t.Fatalf("токен не помечен как зашифрованный: %q", enc)
	}
	if strings.Contains(enc, token) {
		t.Fatal("в зашифрованной строке остался открытый токен")
	}
	dec, err := DecryptToken(enc)
	if err != nil {
		t.Fatal(err)
	}
	if dec != token {
		t.Fatalf("расшифровка: %q, ожидалось %q", dec, token)
	}
}

func TestSaveLoadEncryptsToken(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	c := Default()
	c.TelegramToken = "999:secret"
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "999:secret") {
		t.Fatal("в config.json остался открытый токен")
	}

	back, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if back.TelegramToken != "999:secret" {
		t.Fatalf("после Load токен %q", back.TelegramToken)
	}
}
