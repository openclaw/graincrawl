package cli

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/openclaw/graincrawl/internal/config"
	"github.com/openclaw/graincrawl/internal/model"
	gruntime "github.com/openclaw/graincrawl/internal/runtime"
	"github.com/openclaw/graincrawl/internal/store"
)

func TestUnknownDatesInHumanOutput(t *testing.T) {
	cfgPath := writeTestConfig(t)
	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), cfg.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	title, summary := "Synthetic", "searchable"
	if err := st.UpsertNote(t.Context(), model.Note{ID: "synthetic", Title: &title, SummaryText: &summary, Type: "meeting", Source: model.Source("csv")}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"notes"}, {"note", "get", "synthetic"}, {"search", "searchable"}} {
		var out bytes.Buffer
		err := (App{Stdout: &out}).Run(t.Context(), append([]string{"--config", cfgPath}, args...))
		if err != nil || !strings.Contains(out.String(), "unknown") || strings.Contains(out.String(), "0001-01-01") {
			t.Fatalf("%v: %v %q", args, err, out.String())
		}
	}
	var out bytes.Buffer
	if err := (App{Stdout: &out}).Run(t.Context(), []string{"--config", cfgPath, "--json", "notes"}); err != nil || !strings.Contains(out.String(), "0001-01-01") {
		t.Fatalf("JSON changed: %v %s", err, out.String())
	}
	rt, err := gruntime.Open(t.Context(), cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	row, err := noteRow(t.Context(), rt, model.Note{ID: "test"}, false)
	if err != nil || row.CreatedAt != "unknown" || row.UpdatedAt != "unknown" {
		t.Fatalf("TUI: %+v %v", row, err)
	}
	row, err = noteRow(t.Context(), rt, model.Note{ID: "test"}, true)
	if err != nil || row.CreatedAt != "0001-01-01T00:00:00Z" {
		t.Fatalf("TUI JSON: %+v %v", row, err)
	}
	when := time.Date(2026, 5, 6, 12, 0, 0, 0, time.UTC)
	row, err = noteRow(t.Context(), rt, model.Note{ID: "test", CreatedAt: when, UpdatedAt: when}, false)
	if err != nil || row.CreatedAt != "2026-05-06T12:00:00Z" {
		t.Fatalf("TUI real date: %+v %v", row, err)
	}
}
