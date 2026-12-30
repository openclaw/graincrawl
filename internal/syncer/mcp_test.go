package syncer

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openclaw/graincrawl/internal/granolamcp"
	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/store"
)

func TestMCPVersionsSkipEmptyAndKeepPriorTranscripts(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.UpsertTranscriptChunk(t.Context(), model.TranscriptChunk{ID: "previous", DocumentID: "mcp:synthetic", Text: "retained speech"}); err != nil {
		t.Fatal(err)
	}
	item := granolamcp.Meeting{ID: "mcp:synthetic", Title: "Synthetic", Summary: "Summary", Start: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	empty := granolamcp.Meeting{ID: "mcp:empty", Summary: "   "}
	started := time.Now().UTC().Add(-time.Minute)
	for i := 0; i < 2; i++ {
		result, err := syncMCP(t.Context(), st, started, []granolamcp.Meeting{item, empty})
		if err != nil || result.Notes != 1 || result.Transcripts != 0 || !strings.Contains(result.Message, "1 empty summaries skipped") {
			t.Fatalf("result %+v err %v", result, err)
		}
	}
	runs, err := st.ListSyncRuns(t.Context(), 1)
	if err != nil || len(runs) != 1 || !runs[0].StartedAt.Equal(started) {
		t.Fatalf("sync start not preserved: %v %v", runs, err)
	}
	var count int
	if err := st.DB().QueryRowContext(t.Context(), "SELECT count(*) FROM source_objects").Scan(&count); err != nil || count != 1 {
		t.Fatalf("versions %d err %v", count, err)
	}
	corrected := item
	corrected.Title = ""
	corrected.Start = item.Start.Add(-time.Hour)
	corrected.Summary = "new summary"
	if _, err := syncMCP(t.Context(), st, time.Now(), []granolamcp.Meeting{corrected}); err != nil {
		t.Fatal(err)
	}
	current, ok, err := st.GetNote(t.Context(), item.ID)
	if err != nil || !ok || !current.CreatedAt.Equal(corrected.Start) {
		t.Fatalf("start correction lost: %+v %v", current, err)
	}
	if err := st.DB().QueryRowContext(t.Context(), "SELECT count(*) FROM source_objects").Scan(&count); err != nil || count != 2 {
		t.Fatalf("versions %d err %v", count, err)
	}
	chunks, err := st.ListTranscript(t.Context(), item.ID)
	if err != nil || len(chunks) != 1 || chunks[0].Text != "retained speech" {
		t.Fatalf("transcript lost: %+v %v", chunks, err)
	}
	if _, err := syncMCP(t.Context(), st, time.Now(), []granolamcp.Meeting{empty}); err == nil {
		t.Fatal("empty scan succeeded")
	}
}
func TestMCPRollsBackOnFailure(t *testing.T) {
	st, err := store.Open(t.Context(), filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if _, err := st.DB().ExecContext(t.Context(), `CREATE TRIGGER stop_mcp BEFORE INSERT ON notes BEGIN SELECT RAISE(ABORT, 'synthetic'); END`); err != nil {
		t.Fatal(err)
	}
	_, err = syncMCP(t.Context(), st, time.Now(), []granolamcp.Meeting{{ID: "mcp:synthetic", Summary: "text"}})
	if err == nil {
		t.Fatal("expected failure")
	}
	for _, table := range []string{"notes", "transcript_chunks", "source_objects"} {
		var n int
		if err := st.DB().QueryRowContext(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s count %d err %v", table, n, err)
		}
	}
}

func TestMCPResultCleanupWarningKeepsCommittedOutcome(t *testing.T) {
	initial := Result{Source: model.SourceMCP, Notes: 1, Message: "completed"}
	result, err := mcpReadResult(initial, granolamcp.ErrCleanup)
	if err != nil || result.Notes != 1 || !strings.Contains(result.Message, "checkpoint") {
		t.Fatalf("result=%+v err=%v", result, err)
	}
}
