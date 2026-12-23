package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/openclaw/graincrawl/internal/config"
	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/store"
)

func TestTextOutputShowsControlCharactersAsCodes(t *testing.T) {
	ctx := context.Background()
	cfgPath := writeTestConfig(t)
	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, cfg.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	title := "ti\atle\x1b[1m\nx\u009b\u2028 👋🏽"
	body := "one\ttwo\nthree\r\x7f שלום"
	if err := st.UpsertNote(ctx, model.Note{
		ID: "doc-1", Title: &title, Type: "meeting", NotesMarkdown: &body, SummaryMarkdown: &body,
		CreatedAt: now, UpdatedAt: now, Source: model.SourcePrivateAPI, LastSeenAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	titleText := `ti\u0007tle\u001b[1m\u000ax\u009b\u2028 👋🏽`
	bodyText := "one\ttwo\nthree\\u000d\\u007f שלום"
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"notes"}, "doc-1\t" + titleText + "\t2026-05-06\n"},
		{[]string{"search", "three"}, "doc-1\t" + titleText + "\t2026-05-06\n"},
		{[]string{"note", "get", "doc-1"}, "title: " + titleText + "\ncreated: 2026-05-06 10:00:00\n\n" + bodyText + "\n\nSummary\n" + bodyText + "\n"},
		{[]string{"sql", "select notes_markdown as [note\ntext] from notes"}, "note\\u000atext\n" + bodyText + "\n"},
	}
	for _, tc := range tests {
		var out bytes.Buffer
		if err := (App{Stdout: &out}).Run(ctx, append([]string{"--config", cfgPath}, tc.args...)); err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(out.String(), tc.want) {
			t.Fatalf("%v output = %q, want %q", tc.args, out.String(), tc.want)
		}
	}

	var out bytes.Buffer
	if err := (App{Stdout: &out}).Run(ctx, []string{"--json", "--config", cfgPath, "note", "get", "doc-1"}); err != nil {
		t.Fatal(err)
	}
	var envelope struct{ Result model.Note }
	if err := json.Unmarshal(out.Bytes(), &envelope); err != nil {
		t.Fatal(err)
	}
	if note := envelope.Result; note.Title == nil || *note.Title != title || note.NotesMarkdown == nil || *note.NotesMarkdown != body {
		t.Fatalf("JSON values changed: %#v", note)
	}
}
