package cli

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/syncer"
)

type commandOptions struct {
	syncer.Options
	outDir string
	query  []string
	help   bool
}

func parseOptions(cmd string, args []string) (commandOptions, error) {
	var opts commandOptions
	if cmd == "help" || (cmd == "sql" && helpArgument(args)) || (cmd != "sql" && cmd != "search" && (slices.Contains(args, "--help") || slices.Contains(args, "-h"))) {
		opts.help = true
		return opts, nil
	}
	syncCommand := cmd == "sync" || cmd == "refresh"
	switch cmd {
	case "sync", "refresh":
	case "runs":
		opts.Limit = 20
	case "search":
		opts.Limit = 50
	case "people", "workspaces", "notes":
		opts.Limit = 100
	case "export":
		if len(args) == 0 || args[0] != "markdown" {
			return opts, fmt.Errorf("usage: graincrawl export markdown --out <dir>")
		}
		opts.Limit = 100
		args = args[1:]
	case "tui":
		opts.Limit = 200
	case "snapshot":
		if len(args) == 0 || args[0] != "create" {
			return opts, fmt.Errorf("usage: graincrawl snapshot create [--out <dir>]")
		}
		args = args[1:]
	default:
		if cmd != "sql" {
			for _, arg := range args {
				if arg == "--config" || strings.HasPrefix(arg, "--config=") {
					return opts, fmt.Errorf("--config must precede the command")
				}
			}
		}
		return opts, nil
	}
	seen := make(map[string]bool)
	for len(args) > 0 {
		arg := args[0]
		name, _, _ := strings.Cut(arg, "=")
		switch {
		case cmd == "search" && arg == "--":
			opts.query = append(opts.query, args[1:]...)
			return opts, nil
		case cmd == "search" && name != "--limit":
			opts.query = append(opts.query, arg)
		case syncCommand && arg == "--no-transcripts":
			opts.SkipTranscripts = true
		case syncCommand && arg == "--no-panels":
			opts.SkipPanels = true
		case name == "--limit" && cmd != "snapshot",
			name == "--out" && (cmd == "snapshot" || cmd == "export"),
			syncCommand && (name == "--source" || name == "--unlock"):
			if seen[name] {
				return opts, fmt.Errorf("%s may only be specified once", name)
			}
			seen[name] = true
			value, rest, err := takeValue(args)
			if err != nil {
				return opts, err
			}
			switch name {
			case "--limit":
				n, err := strconv.Atoi(value)
				if err != nil || n <= 0 {
					return opts, fmt.Errorf("--limit must be a positive integer")
				}
				opts.Limit = n
			case "--out":
				opts.outDir = value
			case "--source":
				opts.Source = model.Source(value)
			case "--unlock":
				opts.UnlockSurface = value
			}
			args = rest
			continue
		default:
			return opts, fmt.Errorf("unexpected %s argument %q", cmd, arg)
		}
		args = args[1:]
	}
	opts.help = cmd == "search" && helpArgument(opts.query)
	if cmd == "export" && opts.outDir == "" {
		return opts, fmt.Errorf("export markdown requires --out <dir>")
	}
	return opts, nil
}
