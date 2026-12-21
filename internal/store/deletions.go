package store

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/openclaw/graincrawl/internal/model"
)

const (
	DeletionReasonExplicitFeed = "explicit-delete-feed"
	DeletionReasonSourceField  = "source-deleted-at"
	DeletionReasonLegacyField  = "legacy-deleted-at"
)

var childTables = []string{"transcript_chunks", "document_panels", "source_objects"}

type Deletion struct {
	At     time.Time
	Source model.Source
	Reason string
}

func ReconcileTombstones(ctx context.Context, tx *sql.Tx) error {
	legacyTables := []string{"notes", "document_panels", "source_objects"}
	for i, table := range legacyTables {
		_, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s
			SET deletion_source=COALESCE(NULLIF(deletion_source, ''), NULLIF(source, ''), 'unknown'),
			    deletion_reason=COALESCE(NULLIF(deletion_reason, ''), ?)
			WHERE deleted_at IS NOT NULL`, table), DeletionReasonLegacyField)
		if err != nil {
			return fmt.Errorf("reconcile tombstones step %d: %w", i+1, err)
		}
	}
	for i, table := range childTables {
		_, err := tx.ExecContext(ctx, fmt.Sprintf(`UPDATE %s AS child
			SET deleted_at=COALESCE(child.deleted_at, notes.deleted_at),
			    deletion_source=COALESCE(NULLIF(child.deletion_source, ''), notes.deletion_source),
			    deletion_reason=COALESCE(NULLIF(child.deletion_reason, ''), notes.deletion_reason)
			FROM notes WHERE notes.id = child.document_id AND notes.deleted_at IS NOT NULL`, table))
		if err != nil {
			return fmt.Errorf("reconcile tombstones step %d: %w", len(legacyTables)+i+1, err)
		}
	}
	return nil
}

func (s *Store) TombstoneSourceObject(ctx context.Context, source model.Source, kind, sourceID string, deletion Deletion) error {
	if sourceID == "" {
		return nil
	}
	if deletion.At.IsZero() {
		deletion.At = time.Now().UTC()
	}
	_, err := s.DB().ExecContext(ctx, `
UPDATE source_objects
SET deleted_at=COALESCE(deleted_at, ?),
    deletion_source=COALESCE(deletion_source, ?),
    deletion_reason=COALESCE(deletion_reason, ?)
WHERE source = ? AND kind = ? AND source_id = ?`,
		deletion.At.UTC().Format(time.RFC3339Nano), string(deletion.Source), deletion.Reason,
		string(source), kind, sourceID)
	if err != nil {
		return fmt.Errorf("tombstone source object %s/%s/%s: %w", source, kind, sourceID, err)
	}
	return nil
}

func (s *Store) TombstoneDocument(ctx context.Context, documentID string, deletion Deletion) error {
	if documentID == "" {
		return nil
	}
	if deletion.At.IsZero() {
		deletion.At = time.Now().UTC()
	}
	deletedAt := deletion.At.UTC().Format(time.RFC3339Nano)
	tx, err := s.DB().BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tombstone: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
INSERT INTO notes (
  id, type, created_at, updated_at, deleted_at, source, last_seen_at,
  deletion_source, deletion_reason
) VALUES (?, 'unknown', ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  deleted_at=COALESCE(notes.deleted_at, excluded.deleted_at),
  deletion_source=COALESCE(notes.deletion_source, excluded.deletion_source),
  deletion_reason=COALESCE(notes.deletion_reason, excluded.deletion_reason)`,
		documentID, deletedAt, deletedAt, deletedAt, string(deletion.Source), deletedAt,
		string(deletion.Source), deletion.Reason); err != nil {
		return fmt.Errorf("tombstone note %s: %w", documentID, err)
	}
	for _, table := range childTables {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`
UPDATE %s
SET deleted_at=COALESCE(deleted_at, ?),
    deletion_source=COALESCE(deletion_source, ?),
    deletion_reason=COALESCE(deletion_reason, ?)
WHERE document_id = ?`, table), deletedAt, string(deletion.Source), deletion.Reason, documentID); err != nil {
			return fmt.Errorf("tombstone %s for %s: %w", table, documentID, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tombstone: %w", err)
	}
	return nil
}
