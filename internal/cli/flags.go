package cli

import (
	"fmt"
	"slices"
	"strings"
)

type GlobalFlags struct {
	ConfigPath string
	JSON       bool
	Help       bool
	Version    bool
}

func parseGlobalFlags(args []string) (GlobalFlags, []string, error) {
	var flags GlobalFlags
	for len(args) > 0 {
		arg := args[0]
		name, _, _ := strings.Cut(arg, "=")
		switch {
		case arg == "--json":
			flags.JSON = true
		case arg == "--help" || arg == "-h":
			flags.Help = true
		case arg == "--version" || arg == "-v":
			flags.Version = true
		case name == "--config":
			value, rest, err := takeValue(args)
			if err != nil {
				return flags, nil, err
			}
			flags.ConfigPath = value
			args = rest
			if len(args) == 0 && !flags.Help && !flags.Version {
				return flags, nil, fmt.Errorf("--config requires a path followed by a command")
			}
			continue
		default:
			if acceptsTrailingJSON(args) {
				flags.JSON = true
				args = args[:len(args)-1]
			}
			return flags, args, nil
		}
		args = args[1:]
	}
	return flags, nil, nil
}

func takeValue(args []string) (string, []string, error) {
	name, value, inline := strings.Cut(args[0], "=")
	rest := args[1:]
	if !inline && len(rest) > 0 {
		value, rest = rest[0], rest[1:]
		if strings.HasPrefix(value, "--") || value == "-h" || value == "-v" {
			return "", nil, fmt.Errorf("%s requires a value", name)
		}
	}
	if strings.TrimSpace(value) == "" {
		return "", nil, fmt.Errorf("%s requires a non-empty value", name)
	}
	return value, rest, nil
}

func helpArgument(args []string) bool {
	return len(args) == 1 && (args[0] == "--help" || args[0] == "-h")
}

func acceptsTrailingJSON(args []string) bool {
	if len(args) < 2 || args[len(args)-1] != "--json" {
		return false
	}
	switch args[0] {
	case "search":
		return len(args) > 2 && !slices.Contains(args[1:], "--")
	case "sql":
		return false
	default:
		return true
	}
}
