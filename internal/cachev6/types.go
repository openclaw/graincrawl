package cachev6

import (
	"encoding/json"

	"github.com/openclaw/graincrawl/internal/granola"
)

type File struct {
	Cache Cache `json:"cache"`
}

type Cache struct {
	Version int   `json:"version"`
	State   State `json:"state"`
}

type State struct {
	Documents        map[string]Document                  `json:"documents"`
	Transcripts      map[string][]granola.TranscriptChunk `json:"transcripts"`
	MeetingsMetadata map[string]json.RawMessage           `json:"meetingsMetadata"`
	FeatureFlags     map[string]any                       `json:"featureFlags"`
}

type Document struct {
	ID                  string          `json:"id"`
	CreatedAt           string          `json:"created_at"`
	Title               *string         `json:"title"`
	UserID              string          `json:"user_id"`
	NotesPlain          *string         `json:"notes_plain"`
	NotesMarkdown       *string         `json:"notes_markdown"`
	UpdatedAt           string          `json:"updated_at"`
	DeletedAt           *string         `json:"deleted_at"`
	Type                string          `json:"type"`
	Status              *string         `json:"status"`
	WorkspaceID         *string         `json:"workspace_id"`
	GoogleCalendarEvent json.RawMessage `json:"google_calendar_event"`
	People              json.RawMessage `json:"people"`
}
