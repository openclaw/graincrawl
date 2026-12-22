package cli

import (
	"context"

	"io"

	"github.com/openclaw/graincrawl/internal/exporter"
	"github.com/openclaw/graincrawl/internal/output"
	gruntime "github.com/openclaw/graincrawl/internal/runtime"
)

func (a App) runExport(ctx context.Context, w io.Writer, flags GlobalFlags, opts commandOptions) error {
	rt, err := gruntime.Open(ctx, flags.ConfigPath)
	if err != nil {
		return err
	}
	defer rt.Close()
	result, err := exporter.Markdown(ctx, rt.Store, opts.outDir, opts.Limit)
	if err != nil {
		return err
	}
	if flags.JSON {
		return output.WriteEnvelope(w, result)
	}
	output.PrintKV(w, "out", result.OutDir)
	output.PrintKV(w, "files", result.Count)
	return nil
}
