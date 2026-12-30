package portable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	cksnapshot "github.com/openclaw/crawlkit/snapshot"
	ckstore "github.com/openclaw/crawlkit/store"
	"github.com/openclaw/graincrawl/internal/store"
)

var Tables = []string{
	"source_objects",
	"notes",
	"transcript_chunks",
	"document_panels",
	"sync_runs",
	"source_state",
}

type Options struct {
	RootDir string
	Replace bool
}

type Manifest = cksnapshot.Manifest

func Export(ctx context.Context, st *store.Store, opts Options) (Manifest, error) {
	return cksnapshot.Export(ctx, cksnapshot.ExportOptions{
		DB:      st.DB(),
		RootDir: opts.RootDir,
		Tables:  Tables,
	})
}

func ValidateCSVRows(ctx context.Context, tx *sql.Tx, fileID string, rows, chunks []string) (resultErr error) {
	if _, err := tx.ExecContext(ctx, "CREATE TEMP TABLE csv_validation_ids(kind TEXT, id TEXT, PRIMARY KEY(kind,id))"); err != nil {
		return err
	}
	defer func() {
		_, err := tx.ExecContext(ctx, "DROP TABLE temp.csv_validation_ids")
		resultErr = errors.Join(resultErr, err)
	}()
	for kind, ids := range map[string][]string{"csv_export": {fileID}, "csv_row": rows, "chunk": chunks} {
		if len(ids) == 0 {
			continue
		}
		raw, err := json.Marshal(ids)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO temp.csv_validation_ids SELECT ?, value FROM json_each(?)", kind, string(raw)); err != nil {
			return err
		}
	}
	expected := map[string]int{"csv_objects": len(rows) + 1, "csv_notes": len(rows), "csv_chunks": len(chunks)}
	for name, query := range csvValidationQueries {
		if expected[name] == 0 {
			delete(expected, name)
			continue
		}
		if _, err := tx.ExecContext(ctx, "CREATE TEMP VIEW "+name+" AS "+query); err != nil {
			return err
		}
		defer func() {
			_, err := tx.ExecContext(ctx, "DROP VIEW temp."+name)
			resultErr = errors.Join(resultErr, err)
		}()
	}
	return validateRows(ctx, tx, expected)
}

var csvValidationQueries = map[string]string{
	"csv_objects": `SELECT o.* FROM temp.csv_validation_ids i CROSS JOIN main.source_objects o
		WHERE i.kind IN ('csv_export','csv_row') AND o.source='csv-export' AND o.kind=i.kind AND o.source_id=i.id`,
	"csv_notes": `SELECT n.* FROM temp.csv_validation_ids i CROSS JOIN main.notes n
		WHERE i.kind='csv_row' AND n.id=i.id`,
	"csv_chunks": `SELECT c.* FROM temp.csv_validation_ids i CROSS JOIN main.transcript_chunks c
		WHERE i.kind='chunk' AND c.id=i.id`,
}

func validateRows(ctx context.Context, tx *sql.Tx, expected map[string]int) (resultErr error) {
	root, err := os.MkdirTemp("", "graincrawl-snapshot-validation-")
	if err != nil {
		return err
	}
	defer func() { resultErr = errors.Join(resultErr, os.RemoveAll(root)) }()
	manifest, err := cksnapshot.Export(ctx, cksnapshot.ExportOptions{
		ReadTx: tx, RootDir: root, Tables: slices.Sorted(maps.Keys(expected)),
	})
	if err != nil {
		return err
	}
	if len(manifest.Tables) != len(expected) {
		return errors.New("snapshot validation did not inspect all tables")
	}
	for _, table := range manifest.Tables {
		if count, ok := expected[table.Name]; !ok || table.Rows != count {
			return errors.New("snapshot validation did not inspect all imported records")
		}
	}
	return nil
}

func Import(ctx context.Context, st *store.Store, opts Options) (Manifest, error) {
	importOpts := cksnapshot.ImportOptions{
		DB:      st.DB(),
		RootDir: opts.RootDir,
		AfterImport: func(ctx context.Context, tx *sql.Tx) error {
			if err := store.CheckMCPAccount(ctx, tx, ""); err != nil {
				return err
			}
			return store.ReconcileTombstones(ctx, tx)
		},
	}
	if opts.Replace {
		importOpts.DeleteTables = Tables
	} else {
		importOpts.DeleteTable = func(context.Context, *sql.Tx, string) error { return nil }
		importOpts.ImportRow = make(rowMerger).merge
	}
	return cksnapshot.Import(ctx, importOpts)
}

var conflictColumns = map[string][]string{
	"source_objects":    {"source", "kind", "source_id"},
	"notes":             {"id"},
	"transcript_chunks": {"id"},
	"document_panels":   {"id"},
	"sync_runs":         {"id"},
	"source_state":      {"source", "entity_type", "entity_id"},
}

type rowMerger map[string]mergeStatement

type mergeStatement struct {
	columns []string
	stmt    *sql.Stmt
}

func (s mergeStatement) matches(row map[string]any) bool {
	if len(s.columns) != len(row) {
		return false
	}
	for _, col := range s.columns {
		if _, ok := row[col]; !ok {
			return false
		}
	}
	return true
}

func (m rowMerger) merge(ctx context.Context, tx *sql.Tx, table string, row map[string]any) error {
	plan, known := m[table]
	var query string
	if !known || !plan.matches(row) {
		keys, ok := conflictColumns[table]
		if !ok {
			return fmt.Errorf("snapshot contains unsupported table %q", table)
		}
		plan = mergeStatement{columns: slices.Sorted(maps.Keys(row))}
		query = mergeQuery(table, plan.columns, keys)
		if !known {
			stmt, err := tx.PrepareContext(ctx, query)
			if err != nil {
				return fmt.Errorf("merge %s row: %w", table, err)
			}
			plan.stmt = stmt
			m[table] = plan
		}
	}
	args := make([]any, len(plan.columns))
	for i, col := range plan.columns {
		args[i] = row[col]
	}
	var err error
	if plan.stmt != nil {
		_, err = plan.stmt.ExecContext(ctx, args...)
	} else {
		_, err = tx.ExecContext(ctx, query, args...)
	}
	if err != nil {
		return fmt.Errorf("merge %s row: %w", table, err)
	}
	return nil
}

func mergeQuery(table string, cols, keys []string) string {
	quoted := make([]string, 0, len(cols))
	holders := make([]string, 0, len(cols))
	updates := make([]string, 0, 3)
	for _, col := range cols {
		quotedCol := ckstore.QuoteIdent(col)
		quoted = append(quoted, quotedCol)
		holders = append(holders, "?")
		switch col {
		case "deleted_at":
			updates = append(updates, fmt.Sprintf("%s=COALESCE(%s.%s, excluded.%s)", quotedCol, ckstore.QuoteIdent(table), quotedCol, quotedCol))
		case "deletion_source", "deletion_reason":
			updates = append(updates, fmt.Sprintf("%s=COALESCE(NULLIF(%s.%s, ''), excluded.%s)", quotedCol, ckstore.QuoteIdent(table), quotedCol, quotedCol))
		}
	}
	conflict := make([]string, 0, len(keys))
	for _, key := range keys {
		conflict = append(conflict, ckstore.QuoteIdent(key))
	}
	action := "DO NOTHING"
	if len(updates) > 0 {
		action = "DO UPDATE SET " + strings.Join(updates, ",")
	}
	return fmt.Sprintf(
		"INSERT INTO %s(%s) VALUES(%s) ON CONFLICT(%s) %s",
		ckstore.QuoteIdent(table), strings.Join(quoted, ","), strings.Join(holders, ","),
		strings.Join(conflict, ","), action,
	)
}

func DefaultDir(root string, now time.Time) string {
	return filepath.Join(root, "snapshot-"+now.UTC().Format("20060102T150405Z"))
}
