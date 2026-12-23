package granolamcp

import (
	"os"
	"strings"
	"testing"
)

func TestResumeCacheIsPrivateAccountScopedAndChecked(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(key, home)
	}
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	id := "mcp:" + a + ":" + b
	if err := saveProgress(a, map[string]Meeting{id: {ID: id, Summary: "synthetic"}}); err != nil {
		t.Fatal(err)
	}
	if rows, err := loadProgress(a); err != nil || rows[id].Summary != "synthetic" {
		t.Fatal(err)
	}
	if rows, err := loadProgress(b); err != nil || len(rows) > 0 {
		t.Fatal("cross-account progress")
	}
	path, err := progressPath(a, false)
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, []byte(strings.Replace(string(data), "synthetic", "corrupted", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = loadProgress(a); err == nil {
		t.Fatal("corrupt progress accepted")
	}
	if err = clearProgress(a); err != nil {
		t.Fatal(err)
	}
	if rows, err := loadProgress(a); err != nil || len(rows) > 0 {
		t.Fatal("unexpected progress")
	}
}
