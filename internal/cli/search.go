package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/openclaw/graincrawl/internal/output"
	gruntime "github.com/openclaw/graincrawl/internal/runtime"
	"github.com/openclaw/graincrawl/internal/timeutil"
)

func (a App) runSearch(ctx context.Context, w io.Writer, flags GlobalFlags, opts commandOptions) error {
	query := strings.TrimSpace(strings.Join(opts.query, " "))
	if query == "" {
		return fmt.Errorf("usage: graincrawl search <query> [--limit <n>]")
	}
	rt, err := gruntime.Open(ctx, flags.ConfigPath)
	if err != nil {
		return err
	}
	defer rt.Close()
	notes, err := rt.Store.SearchNotes(ctx, query, opts.Limit)
	if err != nil {
		return err
	}
	if flags.JSON {
		return output.WriteEnvelope(w, map[string]any{"query": query, "notes": notes})
	}
	for _, note := range notes {
		fmt.Fprintf(w, "%s\t%s\t%s\n", output.EscapeLine(note.ID), output.EscapeLine(stringValue(note.Title)), timeutil.FormatOrUnknown(note.UpdatedAt, "2006-01-02"))
	}
	return nil
}
