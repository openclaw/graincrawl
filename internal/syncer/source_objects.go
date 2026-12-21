package syncer

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/openclaw/graincrawl/internal/granola"
	"github.com/openclaw/graincrawl/internal/hashutil"
	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/store"
)

func retainSourceObject(ctx context.Context, st *store.Store, source model.Source, kind, sourceID, documentID string, payload any, observed time.Time) error {
	if sourceID == "" {
		return nil
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("marshal %s %s: %w", kind, sourceID, err)
	}
	return st.UpsertSourceObject(ctx, store.SourceObject{
		Source:      source,
		Kind:        kind,
		SourceID:    sourceID,
		DocumentID:  documentID,
		PayloadJSON: string(data),
		PayloadHash: hashutil.String(string(data)),
		ObservedAt:  observed,
	})
}

func retainPeople(ctx context.Context, st *store.Store, source model.Source, documentID string, raw json.RawMessage, observed time.Time) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var people []map[string]any
	if err := json.Unmarshal(raw, &people); err != nil {
		return retainSourceObject(ctx, st, source, "people", documentID+":people", documentID, raw, observed)
	}
	for i, person := range people {
		id := stringField(person, "id")
		if id == "" {
			id = stringField(person, "user_id")
		}
		if id == "" {
			id = fmt.Sprintf("%s:person:%d", documentID, i)
		}
		if err := retainSourceObject(ctx, st, source, "person", id, documentID, person, observed); err != nil {
			return err
		}
	}
	return nil
}

func stringField(value map[string]any, key string) string {
	text, _ := value[key].(string)
	return text
}

func archiveTranscript(ctx context.Context, st *store.Store, result *Result, documentID string, chunks []granola.TranscriptChunk, observed time.Time) error {
	for _, chunk := range chunks {
		if err := retainSourceObject(ctx, st, result.Source, "transcript_chunk", chunk.ID, documentID, chunk, observed); err != nil {
			return err
		}
		normalized, err := chunk.Normalize()
		if err != nil {
			return err
		}
		if err := st.UpsertTranscriptChunk(ctx, normalized); err != nil {
			return err
		}
		result.Transcripts++
	}
	return nil
}
