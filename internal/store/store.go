package store

import (
	"context"
	"database/sql"
	"fmt"

	ckstore "github.com/openclaw/crawlkit/store"
)

type sqlExecer interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}

type Store struct {
	inner *ckstore.Store
}

func Open(ctx context.Context, path string) (*Store, error) {
	inner, err := ckstore.Open(ctx, ckstore.Options{
		Path:         path,
		Schema:       Schema,
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		return nil, err
	}
	current, err := inner.SchemaVersion(ctx)
	if err != nil {
		_ = inner.Close()
		return nil, err
	}
	if current > SchemaVersion {
		_ = inner.Close()
		return nil, fmt.Errorf("database schema version %d is newer than supported version %d", current, SchemaVersion)
	}
	if current < SchemaVersion {
		if err := ensureDeletionColumns(ctx, inner.DB()); err != nil {
			_ = inner.Close()
			return nil, err
		}
		if err := inner.EnsureSchemaVersion(ctx, SchemaVersion); err != nil {
			_ = inner.Close()
			return nil, err
		}
	}
	return &Store{inner: inner}, nil
}

func ensureDeletionColumns(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin deletion migration: %w", err)
	}
	defer tx.Rollback()
	for _, table := range append([]string{"notes"}, childTables...) {
		for _, column := range []string{"deleted_at", "deletion_source", "deletion_reason"} {
			var exists int
			const query = "SELECT count(*) FROM pragma_table_info(?) WHERE name = ?"
			if err := tx.QueryRowContext(ctx, query, table, column).Scan(&exists); err != nil {
				return fmt.Errorf("inspect %s.%s: %w", table, column, err)
			}
			if exists != 0 {
				continue
			}
			stmt := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s TEXT", ckstore.QuoteIdent(table), ckstore.QuoteIdent(column))
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("add %s.%s: %w", table, column, err)
			}
		}
	}
	if err := ReconcileTombstones(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit deletion migration: %w", err)
	}
	return nil
}

func (s *Store) Close() error {
	if s == nil || s.inner == nil {
		return nil
	}
	return s.inner.Close()
}

func (s *Store) DB() *sql.DB {
	return s.inner.DB()
}

func (s *Store) Path() string {
	return s.inner.Path()
}
