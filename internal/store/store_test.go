package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadV1Migrates(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	old := `{"version":1,"seen":{"123":1700000000},"baselines":{}}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if st.Version != 2 {
		t.Fatalf("version=%d", st.Version)
	}
	if st.Seen["123"] != 1700000000 {
		t.Fatal("seen потерян")
	}
	if st.Watch == nil || st.Resolved == nil {
		t.Fatal("карты не инициализированы")
	}
}

func TestPruneRemovesOrphans(t *testing.T) {
	st := New()
	now := time.Now().Unix()
	st.Seen["old"] = now - 100*24*3600
	st.Seen["live"] = now
	st.Watch["old"] = Watch{Price: 1}
	st.Watch["live"] = Watch{Price: 2}
	st.Resolved["old"] = Resolved{Model: "HERO9"}
	st.Resolved["live"] = Resolved{Model: "HERO9"}
	if n := st.PruneSeen(45 * 24 * time.Hour); n != 1 {
		t.Fatalf("удалено из seen %d, ожидалось 1", n)
	}
	if _, ok := st.Watch["old"]; ok {
		t.Fatal("watch не очищен")
	}
	if _, ok := st.Watch["live"]; !ok {
		t.Fatal("живой watch удалён")
	}
	if _, ok := st.Resolved["old"]; ok {
		t.Fatal("resolved не очищен")
	}
	if _, ok := st.Resolved["live"]; !ok {
		t.Fatal("живой resolved удалён")
	}
}
