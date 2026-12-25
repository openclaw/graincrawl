package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openclaw/graincrawl/internal/config"
	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/portable"
	"github.com/openclaw/graincrawl/internal/store"
)

func TestCSVImportRetainsOriginalAndLeavesExistingRecords(t *testing.T) {
	root := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
		t.Setenv(key, filepath.Join(root, key))
	}
	cfgPath := writeTestConfig(t)
	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), cfg.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	previous := "prior transcript"
	if err := st.UpsertNote(t.Context(), model.Note{ID: "original", Type: "meeting", Source: model.SourcePrivateAPI, SummaryText: &previous}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTranscriptChunk(t.Context(), model.TranscriptChunk{ID: "existing", DocumentID: "original", Text: previous, Source: "private"}); err != nil {
		t.Fatal(err)
	}
	st.Close()
	file := filepath.Join(root, "input.csv")
	original := []byte("Title,Summary,Transcript,Other\r\nMeeting,\"First, note\",Synthetic speech,extra\r\n")
	if err := os.WriteFile(file, original, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--json", "--config", cfgPath, "import-csv", "--namespace", "personal", "--title-column", "Title", "--summary-column", "Summary", "--transcript-column", "Transcript", file}
	for i := 0; i < 2; i++ {
		var out bytes.Buffer
		if err := (App{Stdout: &out}).Run(context.Background(), args); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), `"notes": 1`) {
			t.Fatal(out.String())
		}
	}
	withoutTranscript := []string{"--json", "--config", cfgPath, "import-csv", "--namespace=personal", "--title-column=Title", "--summary-column=Summary", file}
	var result bytes.Buffer
	if err := (App{Stdout: &result}).Run(context.Background(), withoutTranscript); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.String(), `"transcripts": 0`) {
		t.Fatal(result.String())
	}
	st, err = store.Open(t.Context(), cfg.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	list, err := st.ListNotes(t.Context(), 10)
	if err != nil || len(list) != 3 {
		t.Fatalf("notes=%d err=%v", len(list), err)
	}
	csvWithTranscript := 0
	for _, note := range list {
		if note.Source != csvSource {
			continue
		}
		chunks, err := st.ListTranscript(t.Context(), note.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(chunks) == 1 && chunks[0].Text == "Synthetic speech" {
			csvWithTranscript++
		} else if len(chunks) != 0 {
			t.Fatalf("unexpected CSV transcript: %+v", chunks)
		}
	}
	if csvWithTranscript != 1 {
		t.Fatalf("lost original CSV transcript: %d", csvWithTranscript)
	}
	chunks, err := st.ListTranscript(t.Context(), "original")
	if err != nil || len(chunks) != 1 || chunks[0].Text != previous {
		t.Fatalf("existing transcript changed: %+v %v", chunks, err)
	}
	objects, err := st.ListSourceObjects(t.Context(), "csv_export", 10)
	if err != nil || len(objects) != 1 {
		t.Fatalf("objects %+v %v", objects, err)
	}
	var got []byte
	if err = json.Unmarshal([]byte(objects[0].PayloadJSON), &got); err != nil || !bytes.Equal(got, original) {
		t.Fatal("original CSV was not retained", err)
	}
}

func TestCSVImportRejectsAmbiguousAndPartialInput(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "input.csv")
	m := csvMapping{path: file, namespace: "personal", title: "Title", summary: "Summary"}
	for _, input := range []string{"Title,Title\nA,B\n", "Title,Summary\nA,\n", "Title,Summary\nA,ok\nB\n", "Title,Summary\nA,ok\nA,ok\n", "Title,Summary\nA,\xff\n"} {
		if err := os.WriteFile(file, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := readCSV(m); err == nil {
			t.Fatalf("accepted %q", input)
		}
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "missing"), file); err != nil {
		t.Fatal(err)
	}
	if _, _, err := readCSV(m); err == nil {
		t.Fatal("accepted link")
	}
}

func TestCSVMappingIsPartOfIdentity(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "input.csv")
	if err := os.WriteFile(file, []byte("Title,Summary,Transcript\nSynthetic,Synthetic summary,Synthetic transcript\n"), 0600); err != nil {
		t.Fatal(err)
	}
	withTranscript := csvMapping{path: file, namespace: "one", title: "Title", summary: "Summary", transcript: "Transcript"}
	withoutTranscript := csvMapping{path: file, namespace: "one", title: "Title", summary: "Summary"}
	_, first, err := readCSV(withTranscript)
	if err != nil {
		t.Fatal(err)
	}
	_, second, err := readCSV(withoutTranscript)
	if err != nil {
		t.Fatal(err)
	}
	if first[0].id == second[0].id {
		t.Fatal("different mappings use the same record identity")
	}
}

func TestCSVArgumentForms(t *testing.T) {
	valid := []string{"--namespace=personal", "--title-column=Title", "--summary-column=Summary", "file.csv"}
	m, err := parseCSVArgs(valid)
	if err != nil || m.namespace != "personal" || m.title != "Title" || m.summary != "Summary" || m.path != "file.csv" {
		t.Fatalf("mapping %+v err %v", m, err)
	}
	for _, args := range [][]string{
		{"--namespace", "--title-column", "Title", "--summary-column", "Summary", "file.csv"},
		{"--namespace=", "--title-column=Title", "--summary-column=Summary", "file.csv"},
		{"--namespace=personal", "--namespace", "other", "--title-column=Title", "--summary-column=Summary", "file.csv"},
	} {
		if _, err := parseCSVArgs(args); err == nil {
			t.Fatalf("accepted %q", args)
		}
	}
}

func TestCSVImportRollsBackOnTranscriptFailure(t *testing.T) {
	root := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
		t.Setenv(key, filepath.Join(root, key))
	}
	cfgPath := writeTestConfig(t)
	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), cfg.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.DB().ExecContext(t.Context(), `CREATE TRIGGER reject_transcript BEFORE INSERT ON transcript_chunks WHEN NEW.text = 'Fail transcript' BEGIN SELECT RAISE(ABORT, 'synthetic error'); END`); err != nil {
		t.Fatal(err)
	}
	st.Close()
	file := filepath.Join(root, "input.csv")
	if err := os.WriteFile(file, []byte("Title,Summary,Transcript\nFirst,Good,Good transcript\nSecond,Good,Fail transcript\n"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--config", cfgPath, "import-csv", "--namespace", "personal", "--title-column", "Title", "--summary-column", "Summary", "--transcript-column", "Transcript", file}
	if err := (App{}).Run(context.Background(), args); err == nil {
		t.Fatal("expected error")
	}
	st, err = store.Open(t.Context(), cfg.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, table := range []string{"notes", "transcript_chunks", "source_objects"} {
		var n int
		if err := st.DB().QueryRowContext(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s has %d rows: %v", table, n, err)
		}
	}
}

func TestCSVImportSkipsBlankTranscriptCells(t *testing.T) {
	root := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
		t.Setenv(key, filepath.Join(root, key))
	}
	cfgPath := writeTestConfig(t)
	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "input.csv")
	if err := os.WriteFile(file, []byte("Title,Summary,Transcript\nSynthetic,Summary,   \n"), 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--json", "--config", cfgPath, "import-csv", "--namespace", "personal", "--title-column", "Title", "--summary-column", "Summary", "--transcript-column", "Transcript", file}
	var out bytes.Buffer
	if err := (App{Stdout: &out}).Run(context.Background(), args); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"transcripts": 0`) {
		t.Fatal(out.String())
	}
	st, err := store.Open(t.Context(), cfg.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var count int
	if err := st.DB().QueryRowContext(t.Context(), "SELECT count(*) FROM transcript_chunks").Scan(&count); err != nil || count != 0 {
		t.Fatalf("transcripts %d error %v", count, err)
	}
	objects, err := st.ListSourceObjects(t.Context(), "csv_row", 1)
	if err != nil || len(objects) != 1 || !strings.Contains(objects[0].PayloadJSON, `"Transcript":"   "`) {
		t.Fatalf("original whitespace not retained: %+v %v", objects, err)
	}
}

func TestCSVImportRejectsRowsThatCannotBeSnapshotted(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input func() string
	}{
		{"oversized file record", func() string {
			var b strings.Builder
			b.WriteString("Title,Summary,Padding\n")
			for i := 0; i < 800; i++ {
				fmt.Fprintf(&b, "item%d,summary,%s\n", i, strings.Repeat("x", 65536))
			}
			return b.String()
		}},
		{"escaped row record", func() string { return "Title,Summary\nitem," + strings.Repeat("<", 10<<20) + "\n" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
				t.Setenv(key, filepath.Join(root, key))
			}
			cfgPath := writeTestConfig(t)
			cfg, _, err := config.Load(cfgPath)
			if err != nil {
				t.Fatal(err)
			}
			st, err := store.Open(t.Context(), cfg.Paths.DBPath)
			if err != nil {
				t.Fatal(err)
			}
			prior := "prior summary"
			if err := st.UpsertNote(t.Context(), model.Note{ID: "original", Type: "meeting", Source: model.SourcePrivateAPI, SummaryText: &prior}); err != nil {
				t.Fatal(err)
			}
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(root, "input.csv")
			if err := os.WriteFile(file, []byte(tc.input()), 0600); err != nil {
				t.Fatal(err)
			}
			args := []string{"--config", cfgPath, "import-csv", "--namespace", "personal", "--title-column", "Title", "--summary-column", "Summary", file}
			if err := (App{}).Run(context.Background(), args); err == nil || !strings.Contains(err.Error(), "snapshot") {
				t.Fatalf("expected snapshot size rejection, got %v", err)
			}
			st, err = store.Open(t.Context(), cfg.Paths.DBPath)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			for table, want := range map[string]int{"notes": 1, "transcript_chunks": 0, "source_objects": 0} {
				var count int
				if err := st.DB().QueryRowContext(t.Context(), "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != want {
					t.Fatalf("%s has %d, want %d: %v", table, count, want, err)
				}
			}
			if _, err := portable.Export(t.Context(), st, portable.Options{RootDir: filepath.Join(root, "snapshot")}); err != nil {
				t.Fatalf("previous archive cannot be snapshotted: %v", err)
			}
		})
	}
}

func TestCSVImportRejectsValuesSnapshotCannotRepresent(t *testing.T) {
	root := t.TempDir()
	for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
		t.Setenv(key, filepath.Join(root, key))
	}
	cfgPath := writeTestConfig(t)
	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.Context(), cfg.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`ALTER TABLE notes ADD COLUMN snapshot_number INTEGER`,
		`CREATE TRIGGER invalid_snapshot_number AFTER INSERT ON notes BEGIN UPDATE notes SET snapshot_number = 9007199254740992 WHERE id = NEW.id; END`,
	} {
		if _, err := st.DB().ExecContext(t.Context(), query); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, "input.csv")
	if err := os.WriteFile(file, []byte("Title,Summary\nSynthetic,Summary\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	args := []string{"--config", cfgPath, "import-csv", "--namespace", "synthetic", "--title-column", "Title", "--summary-column", "Summary", file}
	if err := (App{}).Run(t.Context(), args); err == nil {
		t.Fatal("import accepted a value that the snapshot encoder rejects")
	}
	st, err = store.Open(t.Context(), cfg.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, table := range []string{"notes", "transcript_chunks", "source_objects"} {
		var count int
		if err := st.DB().QueryRowContext(t.Context(), "SELECT count(*) FROM "+table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("%s has %d rows: %v", table, count, err)
		}
	}
}

func TestCSVImportDiagnosticsAreActionableAndPrivate(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "synthetic-private-path.csv")
	m := csvMapping{path: file, namespace: "personal", title: "Title", summary: "Summary"}
	if _, _, err := readCSV(m); err == nil || !strings.Contains(err.Error(), "path or permissions") || strings.Contains(err.Error(), file) {
		t.Fatalf("missing file diagnostic: %v", err)
	}
	for _, tc := range []struct{ input, want string }{
		{"Title,Summary\nsecret,valid\nprivate\n", "line 3: wrong number of fields"},
		{"Title,Summary\nsecret,valid\nprivate,\"broken\n", "line 3: invalid quoted field"},
		{"Title,Summary\nsecret,valid\n,private\n", "line 3: row needs title and mapped content"},
	} {
		if err := os.WriteFile(file, []byte(tc.input), 0600); err != nil {
			t.Fatal(err)
		}
		_, _, err := readCSV(m)
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private") || strings.Contains(err.Error(), "secret") {
			t.Fatalf("expected %q without row contents, got %v", tc.want, err)
		}
	}
}
