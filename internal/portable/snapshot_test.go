package portable

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/store"
)

func TestCSVValidationLooksUpArchiveRowsByIndex(t *testing.T) {
	ctx := t.Context()
	st := openTestStore(t, ctx, "plan.db")
	defer st.Close()
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE csv_validation_ids(kind TEXT, id TEXT, PRIMARY KEY(kind,id))"); err != nil {
		t.Fatal(err)
	}
	for name, query := range csvValidationQueries {
		rows, err := tx.QueryContext(ctx, "EXPLAIN QUERY PLAN "+query)
		if err != nil {
			t.Fatal(err)
		}
		indexed := false
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
				t.Fatal(err)
			}
			t.Log(name, detail)
			if strings.HasPrefix(detail, "SCAN ") && !strings.HasPrefix(detail, "SCAN i") {
				t.Errorf("unexpected archive scan: %s", detail)
			}
			if strings.HasPrefix(detail, "SEARCH ") && !strings.HasPrefix(detail, "SEARCH i ") {
				indexed = true
			}
		}
		if err := rows.Err(); err != nil || !indexed {
			t.Fatalf("%s: no indexed lookup: %v", name, err)
		}
	}
}

func TestValidateRowsUsesTransactionAndCleansTemporarySnapshot(t *testing.T) {
	ctx := t.Context()
	st := openTestStore(t, ctx, "validation.db")
	defer st.Close()
	if _, err := st.DB().ExecContext(ctx, `ALTER TABLE notes ADD COLUMN snapshot_number INTEGER`); err != nil {
		t.Fatal(err)
	}
	upsertTestNote(t, ctx, st, "other", "Other", time.Now())
	if _, err := st.DB().ExecContext(ctx, `UPDATE notes SET snapshot_number = 9007199254740992 WHERE id = 'other'`); err != nil {
		t.Fatal(err)
	}
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO notes(id, type, created_at, updated_at, source, last_seen_at) VALUES ('selected', 'meeting', '', '', 'csv-export', '')`); err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	if _, err := tx.ExecContext(ctx, "CREATE TEMP VIEW selected_notes AS SELECT * FROM main.notes WHERE id='selected'"); err != nil {
		t.Fatal(err)
	}
	if err := validateRows(ctx, tx, map[string]int{"selected_notes": 1}); err != nil {
		t.Fatalf("valid selected row: %v", err)
	}
	if err := validateRows(ctx, tx, map[string]int{"selected_notes": 2}); err == nil {
		t.Fatal("accepted missing selected row")
	}
	if _, err := tx.ExecContext(ctx, `UPDATE notes SET snapshot_number = 9007199254740992 WHERE id = 'selected'`); err != nil {
		t.Fatal(err)
	}
	if err := validateRows(ctx, tx, map[string]int{"selected_notes": 1}); err == nil {
		t.Fatal("accepted value rejected by the snapshot encoder")
	}
	entries, err := os.ReadDir(tmp)
	if err != nil || len(entries) != 0 {
		t.Fatalf("temporary snapshot left behind: %v, %v", entries, err)
	}
}

func TestImportMergesByDefaultAndReplaceIsExplicit(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 7, 16, 12, 0, 0, 0, time.UTC)
	source := openTestStore(t, ctx, "source.db")
	defer source.Close()
	upsertTestNote(t, ctx, source, "snapshot-only", "Snapshot note", now)
	upsertTestNote(t, ctx, source, "shared-id", "Snapshot version", now)
	deletedAt := now.Add(time.Hour)
	deletedTitle := "Legacy deleted note"
	if err := source.UpsertNote(ctx, model.Note{
		ID: "legacy-deleted", Title: &deletedTitle, Type: "meeting", CreatedAt: now,
		UpdatedAt: now, DeletedAt: &deletedAt, Source: model.SourcePrivateAPI, LastSeenAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := source.UpsertTranscriptChunk(ctx, model.TranscriptChunk{
		ID: "legacy-chunk", DocumentID: "legacy-deleted", StartTimestamp: now,
		EndTimestamp: now.Add(time.Second), Source: "mic", Text: "retained",
	}); err != nil {
		t.Fatal(err)
	}
	if err := source.UpsertSourceObject(ctx, store.SourceObject{
		Source: model.SourcePrivateAPI, Kind: "document", SourceID: "legacy-deleted",
		DocumentID: "legacy-deleted", PayloadJSON: `{}`, PayloadHash: "hash", ObservedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	snapshotDir := filepath.Join(t.TempDir(), "snapshot")
	if _, err := Export(ctx, source, Options{RootDir: snapshotDir}); err != nil {
		t.Fatal(err)
	}

	destination := openTestStore(t, ctx, "destination.db")
	defer destination.Close()
	upsertTestNote(t, ctx, destination, "destination-only", "Local note", now)
	upsertTestNote(t, ctx, destination, "shared-id", "Local version", now)
	if err := destination.TombstoneDocument(ctx, "shared-id", store.Deletion{
		At: now.Add(time.Hour), Source: model.SourcePrivateAPI, Reason: store.DeletionReasonExplicitFeed,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := Import(ctx, destination, Options{RootDir: snapshotDir}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"destination-only", "snapshot-only", "shared-id"} {
		if _, ok, err := destination.GetNote(ctx, id); err != nil || !ok {
			t.Fatalf("merged note %s: ok=%v err=%v", id, ok, err)
		}
	}
	shared, _, err := destination.GetNote(ctx, "shared-id")
	if err != nil {
		t.Fatal(err)
	}
	if shared.DeletedAt == nil || shared.DeletionReason != store.DeletionReasonExplicitFeed {
		t.Fatalf("merge cleared tombstone: %#v", shared)
	}
	if shared.Title == nil || *shared.Title != "Local version" {
		t.Fatalf("merge overwrote destination payload: %#v", shared)
	}
	assertImportedLegacyTombstones(t, ctx, destination)

	if _, err := Import(ctx, destination, Options{RootDir: snapshotDir, Replace: true}); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := destination.GetNote(ctx, "destination-only"); err != nil || ok {
		t.Fatalf("replace retained destination-only note: ok=%v err=%v", ok, err)
	}
	if _, ok, err := destination.GetNote(ctx, "snapshot-only"); err != nil || !ok {
		t.Fatalf("replace lost snapshot note: ok=%v err=%v", ok, err)
	}
	shared, ok, err := destination.GetNote(ctx, "shared-id")
	if err != nil || !ok {
		t.Fatalf("replaced shared note: ok=%v err=%v", ok, err)
	}
	if shared.Title == nil || *shared.Title != "Snapshot version" {
		t.Fatalf("replace retained destination payload: %#v", shared)
	}
	if shared.DeletedAt != nil || shared.DeletionSource != "" || shared.DeletionReason != "" {
		t.Fatalf("replace retained destination tombstone: %#v", shared)
	}
	assertImportedLegacyTombstones(t, ctx, destination)
}

func assertImportedLegacyTombstones(t *testing.T, ctx context.Context, st *store.Store) {
	t.Helper()
	note, ok, err := st.GetNote(ctx, "legacy-deleted")
	if err != nil || !ok || note.DeletedAt == nil || note.DeletionSource != string(model.SourcePrivateAPI) || note.DeletionReason != store.DeletionReasonLegacyField {
		t.Fatalf("legacy imported note: ok=%v err=%v note=%#v", ok, err, note)
	}
	chunks, err := st.ListTranscript(ctx, "legacy-deleted")
	if err != nil || len(chunks) != 1 || chunks[0].DeletedAt == nil || chunks[0].DeletionReason != store.DeletionReasonLegacyField {
		t.Fatalf("legacy imported transcript: chunks=%#v err=%v", chunks, err)
	}
	objects, err := st.ListSourceObjects(ctx, "document", 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, object := range objects {
		if object.SourceID == "legacy-deleted" && object.DeletedAt != nil && object.DeletionReason == store.DeletionReasonLegacyField {
			return
		}
	}
	t.Fatalf("legacy imported source object not tombstoned: %#v", objects)
}

func openTestStore(t testing.TB, ctx context.Context, name string) *store.Store {
	t.Helper()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), name))
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func upsertTestNote(t *testing.T, ctx context.Context, st *store.Store, id, title string, now time.Time) {
	t.Helper()
	if err := st.UpsertNote(ctx, model.Note{
		ID: id, Title: &title, Type: "meeting", CreatedAt: now, UpdatedAt: now,
		Source: model.SourcePrivateAPI, LastSeenAt: now,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestMergeBindsEachRowByTableAndColumnNames(t *testing.T) {
	ctx := t.Context()
	st := openTestStore(t, ctx, "merge.db")
	defer st.Close()
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
CREATE TEMP TABLE notes(id TEXT PRIMARY KEY, title TEXT, deleted_at TEXT);
CREATE TEMP TABLE document_panels(id TEXT PRIMARY KEY, title TEXT, deleted_at TEXT);`); err != nil {
		t.Fatal(err)
	}

	merger := make(rowMerger)
	for _, r := range []struct {
		table string
		row   map[string]any
	}{
		{"notes", map[string]any{"id": "n1", "title": "local"}},
		{"notes", map[string]any{"title": nil, "id": "n2"}},
		{"notes", map[string]any{"id": "n1", "deleted_at": "first"}},
		{"notes", map[string]any{"deleted_at": "later", "id": "n1"}},
		{"document_panels", map[string]any{"id": "n1", "deleted_at": "panel"}},
		{"notes", map[string]any{"title": "last", "id": "n3"}},
	} {
		if err := merger.merge(ctx, tx, r.table, r.row); err != nil {
			t.Fatal(err)
		}
	}
	if len(merger) != 2 || !merger["notes"].matches(map[string]any{"id": "n", "title": nil}) {
		t.Fatal("expected one statement per table for its original columns")
	}
	if err := merger.merge(ctx, tx, "other", map[string]any{"id": "n", "title": nil}); err == nil {
		t.Fatal("unexpected table accepted")
	}
	var ok bool
	err = tx.QueryRowContext(ctx, `
SELECT EXISTS(SELECT 1 FROM notes WHERE id='n1' AND title='local' AND deleted_at='first')
   AND EXISTS(SELECT 1 FROM notes WHERE id='n2' AND title IS NULL AND deleted_at IS NULL)
   AND EXISTS(SELECT 1 FROM notes WHERE id='n3' AND title='last' AND deleted_at IS NULL)
   AND EXISTS(SELECT 1 FROM document_panels WHERE id='n1' AND deleted_at='panel')`).Scan(&ok)
	if err != nil || !ok {
		t.Fatalf("merged rows match = %t, err = %v", ok, err)
	}
}

func BenchmarkImportTranscriptReplay(b *testing.B) {
	ctx := b.Context()
	src := openTestStore(b, ctx, "source.db")
	defer src.Close()
	if _, err := src.DB().ExecContext(ctx, `
WITH RECURSIVE ids(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM ids WHERE n < 1000)
INSERT INTO transcript_chunks(id, document_id, start_timestamp, end_timestamp, source, is_final, text)
SELECT 'chunk-' || n, 'doc', '2026-01-01T00:00:00Z', '2026-01-01T00:00:01Z', 'mic', 1, 'sample ' || n
FROM ids`); err != nil {
		b.Fatal(err)
	}
	opts := Options{RootDir: filepath.Join(b.TempDir(), "snapshot")}
	if _, err := Export(ctx, src, opts); err != nil {
		b.Fatal(err)
	}
	dst := openTestStore(b, ctx, "destination.db")
	defer dst.Close()
	if _, err := Import(ctx, dst, opts); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, err := Import(ctx, dst, opts); err != nil {
			b.Fatal(err)
		}
	}
	var count int
	if err := dst.DB().QueryRowContext(ctx, "SELECT count(*) FROM transcript_chunks").Scan(&count); err != nil || count != 1000 {
		b.Fatalf("replayed chunks = %d, err = %v", count, err)
	}
}
