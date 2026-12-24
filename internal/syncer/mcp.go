package syncer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/openclaw/graincrawl/internal/granolamcp"
	"github.com/openclaw/graincrawl/internal/hashutil"
	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/store"
)

func syncMCP(ctx context.Context, st *store.Store, started time.Time, meetings []granolamcp.Meeting) (Result, error) {
	result := Result{Source: model.SourceMCP}
	seen := make(map[string]bool, len(meetings))
	skipped := 0
	for _, m := range meetings {
		if !strings.HasPrefix(m.ID, "mcp:") || seen[m.ID] {
			return result, errors.New("MCP returned invalid or duplicate meeting identity")
		}
		seen[m.ID] = true
		if strings.TrimSpace(m.Summary) == "" {
			skipped++
		}
	}
	if len(meetings) == skipped {
		return result, errors.New("MCP returned no usable summaries; check the selected workspace or try again when summaries are available")
	}
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	prefix := meetings[0].ID[:strings.LastIndex(meetings[0].ID, ":")+1]
	var mixed bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM source_objects WHERE kind='mcp_meeting' AND instr(document_id,?) != 1)", prefix).Scan(&mixed); err != nil {
		return result, err
	}
	if mixed {
		return result, errors.New("Granola account changed; use a separate archive")
	}
	now := time.Now().UTC()
	for _, m := range meetings {
		if !strings.HasPrefix(m.ID, prefix) {
			return result, errors.New("mixed Granola accounts")
		}
		if strings.TrimSpace(m.Summary) == "" {
			continue
		}
		payload, err := json.Marshal(m)
		if err != nil {
			return result, err
		}
		revision := hashutil.String(string(payload))
		versionID := fmt.Sprintf("%s:revision:%s", m.ID, revision)
		if err := store.UpsertSourceObjectTx(ctx, tx, store.SourceObject{Source: model.SourceMCP, Kind: "mcp_meeting", SourceID: versionID, DocumentID: m.ID, PayloadJSON: string(payload), PayloadHash: revision, ObservedAt: now}); err != nil {
			return result, err
		}
		title := m.Title
		n := model.Note{ID: m.ID, Title: &title, Type: "meeting", CreatedAt: m.Start, UpdatedAt: now, LastSeenAt: now, Source: model.SourceMCP, PayloadHash: revision, SummaryText: &m.Summary}
		if err := store.UpsertNoteTx(ctx, tx, n); err != nil {
			return result, err
		}
		result.Notes++
	}
	if err := tx.Commit(); err != nil {
		return result, err
	}
	result.Message = fmt.Sprintf("30-day MCP summary scope; %d empty summaries skipped; transcripts unavailable; historical completeness unknown", skipped)
	return completeSync(ctx, st, started, result)
}
