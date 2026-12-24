package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/output"
	gruntime "github.com/openclaw/graincrawl/internal/runtime"
	"github.com/openclaw/graincrawl/internal/timeutil"
)

func (a App) runNotes(ctx context.Context, w io.Writer, flags GlobalFlags, limit int) error {
	rt, err := gruntime.Open(ctx, flags.ConfigPath)
	if err != nil {
		return err
	}
	defer rt.Close()
	notes, err := rt.Store.ListNotes(ctx, limit)
	if err != nil {
		return err
	}
	if flags.JSON {
		return output.WriteEnvelope(w, map[string]any{"notes": notes})
	}
	for _, note := range notes {
		fmt.Fprintf(w, "%s\t%s\t%s\n", output.EscapeLine(note.ID), output.EscapeLine(stringValue(note.Title)), timeutil.FormatOrUnknown(note.CreatedAt, "2006-01-02"))
	}
	return nil
}

func (a App) runNote(ctx context.Context, w io.Writer, flags GlobalFlags, args []string) error {
	if len(args) != 2 || args[0] != "get" || strings.TrimSpace(args[1]) == "" {
		return fmt.Errorf("usage: graincrawl note get <id>")
	}
	rt, err := gruntime.Open(ctx, flags.ConfigPath)
	if err != nil {
		return err
	}
	defer rt.Close()
	note, ok, err := rt.Store.GetNote(ctx, args[1])
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("note %q not found", args[1])
	}
	if flags.JSON {
		return output.WriteEnvelope(w, note)
	}
	printNote(w, note)
	return nil
}

func (a App) runTranscripts(ctx context.Context, w io.Writer, flags GlobalFlags, args []string) error {
	if len(args) != 2 || args[0] != "get" || strings.TrimSpace(args[1]) == "" {
		return fmt.Errorf("usage: graincrawl transcripts get <id>")
	}
	rt, err := gruntime.Open(ctx, flags.ConfigPath)
	if err != nil {
		return err
	}
	defer rt.Close()
	chunks, err := rt.Store.ListTranscript(ctx, args[1])
	if err != nil {
		return err
	}
	if flags.JSON {
		return output.WriteEnvelope(w, map[string]any{"document_id": args[1], "chunks": chunks})
	}
	for _, chunk := range chunks {
		fmt.Fprintf(w, "[%s] %s\n", timeutil.FormatOrUnknown(chunk.StartTimestamp, "15:04:05"), output.EscapeText(chunk.Text))
	}
	return nil
}

func (a App) runPanels(ctx context.Context, w io.Writer, flags GlobalFlags, args []string) error {
	if len(args) != 2 || args[0] != "get" || strings.TrimSpace(args[1]) == "" {
		return fmt.Errorf("usage: graincrawl panels get <id>")
	}
	rt, err := gruntime.Open(ctx, flags.ConfigPath)
	if err != nil {
		return err
	}
	defer rt.Close()
	panels, err := rt.Store.ListPanels(ctx, args[1])
	if err != nil {
		return err
	}
	if flags.JSON {
		return output.WriteEnvelope(w, map[string]any{"document_id": args[1], "panels": panels})
	}
	for _, panel := range panels {
		fmt.Fprintf(w, "%s\t%s\n", output.EscapeLine(panel.ID), output.EscapeLine(stringValue(panel.Title)))
		if text := stringValue(panel.ContentMarkdown); text != "" {
			fmt.Fprintln(w, output.EscapeText(text))
		} else if text := stringValue(panel.ContentPlain); text != "" {
			fmt.Fprintln(w, output.EscapeText(text))
		}
	}
	return nil
}

func printNote(w io.Writer, note model.Note) {
	output.PrintKV(w, "id", note.ID)
	output.PrintKV(w, "title", stringValue(note.Title))
	output.PrintKV(w, "created", timeutil.FormatOrUnknown(note.CreatedAt, "2006-01-02 15:04:05"))
	if text := stringValue(note.NotesMarkdown); text != "" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, output.EscapeText(text))
	} else if text := stringValue(note.NotesPlain); text != "" {
		fmt.Fprintln(w)
		fmt.Fprintln(w, output.EscapeText(text))
	}
	summary := stringValue(note.SummaryMarkdown)
	if summary == "" {
		summary = stringValue(note.SummaryText)
	}
	if summary != "" {
		fmt.Fprintln(w, "\nSummary")
		fmt.Fprintln(w, output.EscapeText(summary))
	}
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
