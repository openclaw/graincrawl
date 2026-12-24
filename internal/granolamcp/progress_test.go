package granolamcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUnlistedExpiryOnlyRemovesVerifiedFilesForCurrentScope(t *testing.T) {
	home := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} {
		t.Setenv(key, home)
	}
	scope := scopeID("synthetic@example.test")
	old := time.Now().Add(-8 * 24 * time.Hour)
	makeFile := func(scope, name string) string {
		t.Helper()
		id := meetingID("synthetic@example.test", name)
		rows := map[string]Meeting{id: {ID: id, Summary: "synthetic"}}
		if err := saveUnlisted(scope, rows); err != nil {
			t.Fatal(err)
		}
		active, _ := progressPath(scope, false)
		digest, _ := progressDigest(scope, rows)
		return filepath.Join(filepath.Dir(active), "unlisted-"+digest+".json")
	}
	expired := makeFile(scope, "expired")
	recent := makeFile(scope, "recent")
	other := makeFile(scopeID("other@example.test"), "other")
	damaged := makeFile(scope, "damaged")
	extended := makeFile(scope, "extended")
	raw, err := os.ReadFile(extended)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extended, append([]byte(`{"extra":"new",`), raw[1:]...), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(damaged, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{expired, other, damaged, extended} {
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := loadProgress(scope); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(expired); !os.IsNotExist(err) {
		t.Fatal("expired recovery still exists")
	}
	for _, path := range []string{recent, other, damaged, extended} {
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
	}
}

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
