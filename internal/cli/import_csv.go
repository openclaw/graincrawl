package cli

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/openclaw/graincrawl/internal/hashutil"
	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/output"
	gruntime "github.com/openclaw/graincrawl/internal/runtime"
	"github.com/openclaw/graincrawl/internal/store"
)

const csvLimit = 64 << 20
const csvSnapshotRowLimit = 64 << 20
const csvSource model.Source = "csv-export"

type csvMapping struct{ path, namespace, title, summary, transcript string }

type csvRow struct {
	data                       map[string]string
	id                         string
	title, summary, transcript string
}

func parseCSVArgs(args []string) (csvMapping, error) {
	var out csvMapping
	fields := map[string]*string{"--namespace": &out.namespace, "--title-column": &out.title, "--summary-column": &out.summary, "--transcript-column": &out.transcript}
	for i := 0; i < len(args); i++ {
		name, value, hasValue := strings.Cut(args[i], "=")
		if p, ok := fields[name]; ok {
			if !hasValue {
				if i+1 >= len(args) || strings.HasPrefix(args[i+1], "-") {
					return out, errors.New("CSV mapping requires one value per flag")
				}
				i++
				value = args[i]
			}
			if *p != "" || strings.TrimSpace(value) == "" {
				return out, errors.New("CSV mapping requires one value per flag")
			}
			*p = value
			continue
		}
		if strings.HasPrefix(args[i], "-") || out.path != "" {
			return out, errors.New("usage: import-csv --namespace NAME --title-column HEADER [--summary-column HEADER] [--transcript-column HEADER] FILE")
		}
		out.path = args[i]
	}
	if out.path == "" || strings.TrimSpace(out.namespace) == "" || out.title == "" || (out.summary == "" && out.transcript == "") {
		return out, errors.New("import-csv requires a file, namespace, title column and a summary or transcript column")
	}
	return out, nil
}

func readCSV(m csvMapping) ([]byte, []csvRow, error) {
	info, err := os.Lstat(m.path)
	if err != nil {
		return nil, nil, errors.New("cannot access CSV; check the file path or permissions")
	}
	if !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > csvLimit {
		return nil, nil, errors.New("CSV must be a regular file of at most 64 MiB")
	}
	f, err := os.Open(m.path)
	if err != nil {
		return nil, nil, errors.New("cannot open CSV; check the file path or permissions")
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, nil, errors.New("CSV changed while opening")
	}
	raw, err := io.ReadAll(io.LimitReader(f, csvLimit+1))
	if err != nil || int64(len(raw)) != info.Size() || !utf8.Valid(raw) {
		return nil, nil, errors.New("invalid or incomplete CSV")
	}
	after, err := os.Lstat(m.path)
	if err != nil || !os.SameFile(info, after) || after.Size() != info.Size() || !after.ModTime().Equal(info.ModTime()) {
		return nil, nil, errors.New("CSV changed during read")
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(raw), "\ufeff")))
	header, err := reader.Read()
	if err != nil {
		return nil, nil, csvReadError(err)
	}
	indices := map[string]int{}
	for i, h := range header {
		if h == "" {
			return nil, nil, errors.New("empty CSV header")
		}
		if _, ok := indices[h]; ok {
			return nil, nil, errors.New("duplicate CSV header")
		}
		indices[h] = i
	}
	for _, name := range []string{m.title, m.summary, m.transcript} {
		if name != "" {
			if _, ok := indices[name]; !ok {
				return nil, nil, fmt.Errorf("CSV header %q not found", name)
			}
		}
	}
	var rows []csvRow
	seen := map[string]bool{}
	for {
		fields, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, csvReadError(err)
		}
		line, _ := reader.FieldPos(0)
		values := make(map[string]string, len(header))
		for i, h := range header {
			values[h] = fields[i]
		}
		title := values[m.title]
		summary := values[m.summary]
		transcript := values[m.transcript]
		if strings.TrimSpace(title) == "" || (strings.TrimSpace(summary) == "" && strings.TrimSpace(transcript) == "") {
			return nil, nil, fmt.Errorf("CSV line %d: row needs title and mapped content", line)
		}
		encoded, err := json.Marshal(values)
		if err != nil {
			return nil, nil, err
		}
		identity, err := json.Marshal([]string{m.namespace, m.title, m.summary, m.transcript, string(encoded)})
		if err != nil {
			return nil, nil, err
		}
		id := "csv:" + hashutil.String(string(identity))
		if seen[id] {
			return nil, nil, fmt.Errorf("CSV line %d: duplicate row", line)
		}
		seen[id] = true
		rows = append(rows, csvRow{data: values, id: id, title: title, summary: summary, transcript: transcript})
	}
	if len(rows) == 0 {
		return nil, nil, errors.New("CSV has no notes")
	}
	return raw, rows, nil
}

func csvReadError(err error) error {
	var parse *csv.ParseError
	if !errors.As(err, &parse) {
		return errors.New("cannot parse CSV")
	}
	reason := "invalid record"
	switch parse.Err {
	case csv.ErrFieldCount:
		reason = "wrong number of fields"
	case csv.ErrBareQuote:
		reason = "unexpected quote in unquoted field"
	case csv.ErrQuote:
		reason = "invalid quoted field"
	}
	return fmt.Errorf("CSV line %d: %s", parse.Line, reason)
}

func (a App) runImportCSV(ctx context.Context, w io.Writer, flags GlobalFlags, args []string) error {
	mapping, err := parseCSVArgs(args)
	if err != nil {
		return err
	}
	raw, rows, err := readCSV(mapping)
	if err != nil {
		return err
	}
	rt, err := gruntime.Open(ctx, flags.ConfigPath)
	if err != nil {
		return err
	}
	defer rt.Close()
	tx, err := rt.Store.DB().BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC()
	fileID := hashutil.String(mapping.namespace + "\x00" + string(raw))
	payload, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	if err = store.UpsertSourceObjectTx(ctx, tx, store.SourceObject{Source: csvSource, Kind: "csv_export", SourceID: fileID, PayloadJSON: string(payload), PayloadHash: hashutil.String(string(payload)), ObservedAt: now}); err != nil {
		return err
	}
	if err = checkCSVSnapshotRow(ctx, tx, `SELECT * FROM source_objects WHERE source = ? AND kind = ? AND source_id = ?`, string(csvSource), "csv_export", fileID); err != nil {
		return err
	}
	transcripts := 0
	for _, row := range rows {
		object, err := json.Marshal(row.data)
		if err != nil {
			return err
		}
		if err = store.UpsertSourceObjectTx(ctx, tx, store.SourceObject{Source: csvSource, Kind: "csv_row", SourceID: row.id, DocumentID: row.id, PayloadJSON: string(object), PayloadHash: hashutil.String(string(object)), ObservedAt: now}); err != nil {
			return err
		}
		n := model.Note{ID: row.id, Title: &row.title, Type: "meeting", Source: csvSource, CreatedAt: time.Time{}, UpdatedAt: time.Time{}, LastSeenAt: now, PayloadHash: hashutil.String(string(object))}
		if strings.TrimSpace(row.summary) != "" {
			n.SummaryText = &row.summary
		}
		if err = store.UpsertNoteTx(ctx, tx, n); err != nil {
			return err
		}
		if strings.TrimSpace(row.transcript) != "" {
			chunk := model.TranscriptChunk{ID: row.id + ":transcript", DocumentID: row.id, Source: "csv-export", Text: row.transcript, PayloadHash: hashutil.String(row.transcript), IsFinal: true}
			if err = store.UpsertTranscriptChunkTx(ctx, tx, chunk); err != nil {
				return err
			}
			transcripts++
			if err = checkCSVSnapshotRow(ctx, tx, `SELECT * FROM transcript_chunks WHERE id = ?`, chunk.ID); err != nil {
				return err
			}
		}
		if err = checkCSVSnapshotRow(ctx, tx, `SELECT * FROM source_objects WHERE source = ? AND kind = ? AND source_id = ?`, string(csvSource), "csv_row", row.id); err != nil {
			return err
		}
		if err = checkCSVSnapshotRow(ctx, tx, `SELECT * FROM notes WHERE id = ?`, row.id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	result := map[string]any{"source": csvSource, "notes": len(rows), "transcripts": transcripts, "message": "CSV imports are separate records and do not establish completeness"}
	if flags.JSON {
		return output.WriteEnvelope(w, result)
	}
	output.PrintKV(w, "notes", len(rows))
	output.PrintKV(w, "transcripts", transcripts)
	return nil
}

func checkCSVSnapshotRow(ctx context.Context, tx *sql.Tx, query string, args ...any) error {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return errors.New("CSV snapshot validation could not find record")
	}
	values := make([]any, len(cols))
	ptrs := make([]any, len(cols))
	for i := range values {
		ptrs[i] = &values[i]
	}
	if err := rows.Scan(ptrs...); err != nil {
		return err
	}
	record := make(map[string]any, len(cols))
	for i, col := range cols {
		if _, ok := values[i].([]byte); ok {
			return errors.New("CSV record cannot be stored in a portable snapshot")
		}
		record[col] = values[i]
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return err
	}
	if len(encoded)+1 > csvSnapshotRowLimit {
		return errors.New("CSV record exceeds the 64 MiB snapshot row limit; use a smaller export")
	}
	return rows.Err()
}
