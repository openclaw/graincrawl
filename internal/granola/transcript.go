package granola

import (
	"github.com/openclaw/graincrawl/internal/hashutil"
	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/timeutil"
)

type TranscriptChunk struct {
	DocumentID        string  `json:"document_id"`
	StartTimestamp    string  `json:"start_timestamp"`
	Text              string  `json:"text"`
	Source            string  `json:"source"`
	ID                string  `json:"id"`
	IsFinal           bool    `json:"is_final"`
	EndTimestamp      string  `json:"end_timestamp"`
	TranscriberUserID *string `json:"transcriber_user_id"`
}

func (chunk TranscriptChunk) Normalize() (model.TranscriptChunk, error) {
	start, err := timeutil.Parse(chunk.StartTimestamp)
	if err != nil {
		return model.TranscriptChunk{}, err
	}
	end, err := timeutil.Parse(chunk.EndTimestamp)
	if err != nil {
		return model.TranscriptChunk{}, err
	}
	return model.TranscriptChunk{
		ID:                chunk.ID,
		DocumentID:        chunk.DocumentID,
		StartTimestamp:    start,
		EndTimestamp:      end,
		Source:            chunk.Source,
		IsFinal:           chunk.IsFinal,
		TranscriberUserID: chunk.TranscriberUserID,
		Text:              chunk.Text,
		PayloadHash:       hashutil.JSON(chunk),
	}, nil
}
