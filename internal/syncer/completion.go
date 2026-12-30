package syncer

import (
	"context"
	"fmt"
	"time"

	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/store"
)

func completeSync(ctx context.Context, st *store.Store, started time.Time, result Result) (Result, error) {
	_, err := store.InsertSyncRun(ctx, st.DB(), completedRun(started, result))
	if err != nil {
		return result, fmt.Errorf("record completed sync: %w", err)
	}
	return result, nil
}

func completedRun(started time.Time, result Result) model.SyncRun {
	return model.SyncRun{
		Source:      result.Source,
		StartedAt:   started,
		CompletedAt: time.Now().UTC(),
		Status:      "ok",
		Notes:       result.Notes,
		Transcripts: result.Transcripts,
		Panels:      result.Panels,
		Message:     result.Message,
	}
}
