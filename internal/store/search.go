package store

import (
	"context"
	"database/sql/driver"
	"fmt"
	"strings"

	ckstore "github.com/openclaw/crawlkit/store"
	"github.com/openclaw/graincrawl/internal/model"
	"modernc.org/sqlite"
)

func init() {
	sqlite.MustRegisterDeterministicScalarFunction("unicode_lower", 1, unicodeLower)
}

func unicodeLower(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
	if len(args) != 1 || args[0] == nil {
		return nil, nil
	}
	switch text := args[0].(type) {
	case string:
		return strings.ToLower(text), nil
	case []byte:
		return strings.ToLower(string(text)), nil
	default:
		return nil, fmt.Errorf("unicode_lower expects text")
	}
}

func (s *Store) SearchNotes(ctx context.Context, query string, limit int) ([]model.Note, error) {
	if limit <= 0 {
		limit = 50
	}
	needle := "%" + ckstore.EscapeLike(strings.ToLower(strings.TrimSpace(query))) + "%"
	rows, err := s.DB().QueryContext(ctx, selectNotes+`
WHERE unicode_lower(coalesce(notes.title, '')) LIKE ?1 ESCAPE '\'
   OR unicode_lower(coalesce(notes.notes_plain, '')) LIKE ?1 ESCAPE '\'
   OR unicode_lower(coalesce(notes.notes_markdown, '')) LIKE ?1 ESCAPE '\'
   OR unicode_lower(coalesce(notes.summary_text, '')) LIKE ?1 ESCAPE '\'
   OR unicode_lower(coalesce(notes.summary_markdown, '')) LIKE ?1 ESCAPE '\'
   OR EXISTS (
     SELECT 1 FROM transcript_chunks WHERE document_id = notes.id
       AND unicode_lower(text) LIKE ?1 ESCAPE '\'
   )
   OR EXISTS (
     SELECT 1 FROM document_panels WHERE document_id = notes.id
       AND (unicode_lower(content_plain) LIKE ?1 ESCAPE '\'
         OR unicode_lower(content_markdown) LIKE ?1 ESCAPE '\')
   )
ORDER BY notes.updated_at DESC
LIMIT ?2`, needle, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanNotes(rows)
}
