package exporter

import (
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
	if err := st.UpsertNote(t.Context(), model.Note{ID: "unknown", Type: "meeting"}); err != nil {
		t.Fatal(err)
	}
	result, err := Markdown(t.Context(), st, t.TempDir(), 10)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(result.Files[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "0001-01-01") || strings.Contains(filepath.Base(result.Files[0]), "0001-01-01") || !strings.Contains(string(raw), "unknown") {
		t.Fatalf("file %s: %s", result.Files[0], raw)
	}
}
