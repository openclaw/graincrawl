package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openclaw/graincrawl/internal/model"
	gruntime "github.com/openclaw/graincrawl/internal/runtime"
)

func TestCSVTranscriptUnknownTimeAcrossViews(t *testing.T) {
	cfg := writeTestConfig(t)
	csv := filepath.Join(t.TempDir(), "synthetic.csv")
	if err := os.WriteFile(csv, []byte("document_id,user_email,document_title,workspace_name,document_created,summary,notes,transcript\nsynthetic-id,owner@example.test,Synthetic,Example,2026-01-01,Summary,,Imported dialogue\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	app := App{Stdout: &out}
	if err := app.Run(t.Context(), []string{"--config", cfg, "import-csv", "--namespace", "synthetic", "--title-column", "document_title", "--summary-column", "summary", "--transcript-column", "transcript", csv}); err != nil {
		t.Fatal(err)
	}
	rt, err := gruntime.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	notes, err := rt.Store.ListNotes(t.Context(), 10)
	if err != nil || len(notes) != 1 {
		t.Fatalf("notes = %v, %v", notes, err)
	}
	if err := rt.Store.UpsertTranscriptChunk(t.Context(), model.TranscriptChunk{ID: "midnight", DocumentID: notes[0].ID, StartTimestamp: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), Text: "Real midnight"}); err != nil {
		t.Fatal(err)
	}
	row, err := noteRow(t.Context(), rt, notes[0], true)
	if err != nil || row.Text != row.Detail || !strings.Contains(row.Text, "`00:00:00` Imported dialogue") {
		t.Fatalf("TUI JSON conversation timestamps changed: %v", err)
	}
	detail, err := noteDetail(t.Context(), rt, notes[0], false)
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Close(); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := app.Run(t.Context(), []string{"--config", cfg, "transcripts", "get", notes[0].ID}); err != nil {
		t.Fatal(err)
	}
	export := t.TempDir()
	if err := app.Run(t.Context(), []string{"--config", cfg, "export", "markdown", "--out", export}); err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(export, "*.md"))
	if err != nil || len(files) != 1 {
		t.Fatalf("exports = %v, %v", files, err)
	}
	markdown, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	for view, tc := range map[string]struct{ data, unknown, midnight string }{
		"CLI":      {out.String(), "[unknown] Imported dialogue", "[00:00:00] Real midnight"},
		"TUI":      {detail, "`unknown` Imported dialogue", "`00:00:00` Real midnight"},
		"Markdown": {string(markdown), "`unknown` Imported dialogue", "`00:00:00` Real midnight"},
	} {
		if !strings.Contains(tc.data, tc.unknown) || !strings.Contains(tc.data, tc.midnight) {
			t.Errorf("%s rendered incorrect times: %s", view, tc.data)
		}
	}
}
