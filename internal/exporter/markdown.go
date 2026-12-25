package exporter

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/store"
	"github.com/openclaw/graincrawl/internal/timeutil"
)

type MarkdownResult struct {
	OutDir string   `json:"out_dir"`
	Count  int      `json:"count"`
	Files  []string `json:"files"`
}

func Markdown(ctx context.Context, st *store.Store, outDir string, limit int) (MarkdownResult, error) {
	if outDir == "" {
		return MarkdownResult{}, fmt.Errorf("export markdown requires --out <dir>")
	}
	notes, err := st.ListNotes(ctx, limit)
	if err != nil {
		return MarkdownResult{}, err
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		return MarkdownResult{}, err
	}
	result := MarkdownResult{OutDir: outDir}
	paths := make([]string, len(notes))
	seen := make(map[string]bool, len(notes))
	for i, note := range notes {
		name := noteFilename(note)
		key := strings.ToLower(name)
		if seen[key] {
			return MarkdownResult{}, fmt.Errorf("duplicate Markdown output filename")
		}
		seen[key] = true
		paths[i] = filepath.Join(outDir, name)
	}
	for i, note := range notes {
		path := paths[i]
		text, err := renderNote(ctx, st, note)
		if err != nil {
			return MarkdownResult{}, err
		}
		if err := writeMarkdown(path, text); err != nil {
			return MarkdownResult{}, err
		}
		result.Files = append(result.Files, path)
	}
	result.Count = len(result.Files)
	return result, nil
}

func writeMarkdown(path, text string) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".graincrawl-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if _, err := file.WriteString(text); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

func renderNote(ctx context.Context, st *store.Store, note model.Note) (string, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", valueOr(note.Title, note.ID))
	fmt.Fprintf(&b, "- id: `%s`\n", note.ID)
	fmt.Fprintf(&b, "- source: `%s`\n", note.Source)
	fmt.Fprintf(&b, "- created: `%s`\n", timeutil.FormatOrUnknown(note.CreatedAt, "2006-01-02T15:04:05Z07:00"))
	fmt.Fprintf(&b, "- updated: `%s`\n\n", timeutil.FormatOrUnknown(note.UpdatedAt, "2006-01-02T15:04:05Z07:00"))
	if text := valueOr(note.NotesMarkdown, ""); text != "" {
		b.WriteString(text)
		b.WriteString("\n\n")
	} else if text := valueOr(note.NotesPlain, ""); text != "" {
		b.WriteString(text)
		b.WriteString("\n\n")
	}
	if summary := valueOr(note.SummaryMarkdown, valueOr(note.SummaryText, "")); summary != "" {
		b.WriteString("## Summary\n\n")
		b.WriteString(summary)
		b.WriteString("\n\n")
	}
	chunks, err := st.ListTranscript(ctx, note.ID)
	if err != nil {
		return "", fmt.Errorf("read transcript for Markdown export: %w", err)
	}
	if len(chunks) > 0 {
		b.WriteString("## Transcript\n\n")
		for _, chunk := range chunks {
			fmt.Fprintf(&b, "- `%s` %s\n", timeutil.FormatOrUnknown(chunk.StartTimestamp, "15:04:05"), chunk.Text)
		}
		b.WriteString("\n")
	}
	panels, err := st.ListPanels(ctx, note.ID)
	if err != nil {
		return "", fmt.Errorf("read panels for Markdown export: %w", err)
	}
	if len(panels) > 0 {
		b.WriteString("## Panels\n\n")
		for _, panel := range panels {
			fmt.Fprintf(&b, "### %s\n\n", valueOr(panel.Title, panel.ID))
			if text := valueOr(panel.ContentMarkdown, ""); text != "" {
				b.WriteString(text)
				b.WriteString("\n\n")
			} else if text := valueOr(panel.ContentPlain, ""); text != "" {
				b.WriteString(text)
				b.WriteString("\n\n")
			}
		}
	}
	return b.String(), nil
}

func noteFilename(note model.Note) string {
	title := safeFilename(valueOr(note.Title, note.ID))
	date := note.CreatedAt.Format("2006-01-02")
	return fmt.Sprintf("%s-%s-%x.md", date, title, sha256.Sum256([]byte(note.ID)))
}

var filenameCleaner = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func safeFilename(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "untitled"
	}
	value = filenameCleaner.ReplaceAllString(value, "-")
	value = strings.Trim(value, ".-_")
	if len(value) > 80 {
		value = value[:80]
	}
	if value == "" {
		return "untitled"
	}
	return value
}

func valueOr(value *string, fallback string) string {
	if value == nil || *value == "" {
		return fallback
	}
	return *value
}
