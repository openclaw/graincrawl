package privateapi

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/openclaw/graincrawl/internal/hashutil"
	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/timeutil"
)

func NoteFromDocument(doc Document, now time.Time) (model.Note, error) {
	created, err := timeutil.Parse(doc.CreatedAt)
	if err != nil {
		return model.Note{}, err
	}
	updated, err := timeutil.Parse(doc.UpdatedAt)
	if err != nil {
		return model.Note{}, err
	}
	deleted, err := timeutil.ParsePtr(doc.DeletedAt)
	if err != nil {
		return model.Note{}, err
	}
	noteType := doc.Type
	if noteType == "" {
		noteType = "meeting"
	}
	notesPlain := firstStringPtr(doc.NotesPlain, textFromJSON(doc.Notes, "plain", "text", "content"))
	notesMarkdown := firstStringPtr(doc.NotesMarkdown, textFromJSON(doc.Notes, "markdown", "markdown_text", "md"))
	summaryText := textFromJSON(doc.Summary, "plain", "text", "content", "summary")
	summaryMarkdown := textFromJSON(doc.Summary, "markdown", "markdown_text", "md")
	note := model.Note{
		ID:              doc.ID,
		Title:           doc.Title,
		Type:            noteType,
		Status:          doc.Status,
		CreatedAt:       created,
		UpdatedAt:       updated,
		DeletedAt:       deleted,
		WorkspaceID:     doc.WorkspaceID,
		NotesPlain:      notesPlain,
		NotesMarkdown:   notesMarkdown,
		SummaryText:     summaryText,
		SummaryMarkdown: summaryMarkdown,
		Source:          model.SourcePrivateAPI,
		PayloadHash:     hashutil.JSON(doc),
		LastSeenAt:      now,
	}
	if deleted != nil {
		note.DeletionSource = string(model.SourcePrivateAPI)
		note.DeletionReason = "source-deleted-at"
	}
	return note, nil
}

func PanelToModel(panel Panel) (model.Panel, error) {
	created, err := timeutil.Parse(panel.CreatedAt)
	if err != nil {
		return model.Panel{}, err
	}
	updated, err := timeutil.ParsePtr(panel.UpdatedAt)
	if err != nil {
		return model.Panel{}, err
	}
	viewed, err := timeutil.ParsePtr(panel.LastViewedAt)
	if err != nil {
		return model.Panel{}, err
	}
	modelPanel := model.Panel{
		ID:           panel.ID,
		DocumentID:   panel.DocumentID,
		Title:        panel.Title,
		TemplateSlug: panel.TemplateSlug,
		ContentPlain: panelText(panel.Content),
		ContentJSON:  string(panel.Content),
		CreatedAt:    created,
		UpdatedAt:    updated,
		LastViewedAt: viewed,
		YdocVersion:  panel.YdocVersion,
		Source:       model.SourcePrivateAPI,
	}
	deleted, err := timeutil.ParsePtr(panel.DeletedAt)
	if err != nil {
		return model.Panel{}, err
	}
	if deleted != nil {
		modelPanel.DeletedAt = deleted
		modelPanel.DeletionSource = string(model.SourcePrivateAPI)
		modelPanel.DeletionReason = "source-deleted-at"
	}
	return modelPanel, nil
}

func panelText(raw json.RawMessage) *string {
	if len(raw) == 0 {
		return nil
	}
	var decoded any
	if json.Unmarshal(raw, &decoded) != nil {
		return nil
	}
	var parts []string
	collectText(decoded, &parts, true)
	if len(parts) == 0 {
		return nil
	}
	return new(strings.Join(parts, "\n"))
}

func firstStringPtr(values ...*string) *string {
	for _, value := range values {
		if value != nil && *value != "" {
			return value
		}
	}
	return nil
}

func textFromJSON(raw json.RawMessage, keys ...string) *string {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var decoded any
	if json.Unmarshal(raw, &decoded) != nil {
		return nil
	}
	if text := textForKeys(decoded, keys); text != "" {
		return &text
	}
	return nil
}

func textForKeys(value any, keys []string) string {
	switch v := value.(type) {
	case string:
		return v
	case map[string]any:
		for _, key := range keys {
			if text, ok := v[key].(string); ok && text != "" {
				return text
			}
		}
	}
	var parts []string
	collectText(value, &parts, false)
	return strings.Join(parts, "\n")
}

func collectText(value any, parts *[]string, panel bool) {
	switch v := value.(type) {
	case map[string]any:
		if text, ok := v["text"].(string); ok && text != "" {
			*parts = append(*parts, text)
		}
		if panel {
			children, _ := v["content"].([]any)
			collectText(children, parts, true)
			return
		}
		collectText(v["content"], parts, false)
		collectText(v["children"], parts, false)
	case []any:
		for _, item := range v {
			collectText(item, parts, panel)
		}
	}
}
