package privateapi

import (
	"context"
	"slices"

	"github.com/openclaw/graincrawl/internal/granola"
)

func (c Client) GetDocuments(ctx context.Context, req DocumentsRequest) (DocumentsResponse, error) {
	var out DocumentsResponse
	err := c.post(ctx, "/v2/get-documents", req, &out)
	return out, err
}

func (c Client) GetDocumentsBatch(ctx context.Context, ids []string) (BatchResponse, error) {
	var out BatchResponse
	const batchSize = 50
	for batchIDs := range slices.Chunk(ids, batchSize) {
		var batch BatchResponse
		if err := c.post(ctx, "/v1/get-documents-batch", BatchRequest{DocumentIDs: batchIDs}, &batch); err != nil {
			return out, err
		}
		out.Docs = append(out.Docs, batch.Docs...)
	}
	return out, nil
}

func (c Client) GetDocumentTranscript(ctx context.Context, id string) ([]granola.TranscriptChunk, error) {
	var out []granola.TranscriptChunk
	err := c.post(ctx, "/v1/get-document-transcript", documentRequest{DocumentID: id}, &out)
	return out, err
}

func (c Client) GetDocumentPanels(ctx context.Context, id string) ([]Panel, error) {
	var out []Panel
	err := c.post(ctx, "/v1/get-document-panels", documentRequest{DocumentID: id}, &out)
	return out, err
}
