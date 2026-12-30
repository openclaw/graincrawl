package exporter

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/store"
)

func TestMarkdownUnknownDates(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertNote(t.Context(), model.Note{ID: "unknown", Type: "meeting", Source: model.SourceDesktopCache}); err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	legacy := filepath.Join(out, fmt.Sprintf("0001-01-01-unknown-%x.md", sha256.Sum256([]byte("unknown"))))
	if err := os.WriteFile(legacy, []byte("old export"), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := Markdown(t.Context(), st, out, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Files) != 1 || result.Files[0] != legacy {
		t.Fatalf("expected legacy path %q, got %v", legacy, result.Files)
	}
	raw, err := os.ReadFile(result.Files[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "0001-01-01") || !strings.Contains(string(raw), "- created: `unknown`") || !strings.Contains(string(raw), "- updated: `unknown`") {
		t.Fatalf("file %s: %s", result.Files[0], raw)
	}
	if _, err := Markdown(t.Context(), st, out, 10); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != 1 {
		t.Fatalf("export left duplicate files: %v, %v", entries, err)
	}
}
