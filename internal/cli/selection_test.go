package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCommandHelpBeforeOpeningArchive(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "invalid.toml")
	if err := os.WriteFile(configPath, []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
	paths := append([]string{"note get", "transcripts get", "panels get", "export markdown", "snapshot create", "import --replace", "unlock encrypted-json", "completion bash", "completion zsh"}, completionCommands...)
	for _, path := range paths {
		args := append([]string{"--config", configPath}, strings.Fields(path)...)
		var out, diagnostics bytes.Buffer
		app := App{Stdout: &out, Stderr: &diagnostics}
		if err := app.Run(t.Context(), append(args, "--help")); err != nil || diagnostics.Len() != 0 || !strings.Contains(out.String(), "Usage:") {
			t.Errorf("%s --help: %v", path, err)
		}
	}
}

func TestExplicitSelectorsBeforeConfig(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "invalid.toml")
	if err := os.WriteFile(cfg, []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ cmd, flag string }{
		{"status", "--config"}, {"sync", "--config"}, {"sync", "--source"}, {"refresh", "--source"}, {"sync", "--unlock"}, {"sync", "--limit"},
		{"notes", "--limit"}, {"runs", "--limit"}, {"people", "--limit"}, {"workspaces", "--limit"}, {"tui", "--limit"}, {"search term", "--limit"},
		{"export markdown --out target", "--limit"}, {"export markdown", "--out"}, {"snapshot create", "--out"},
	} {
		for _, values := range [][]string{nil, {""}, {" \t "}, {"--json"}} {
			args := []string{"--config", cfg}
			cmd := strings.Fields(tc.cmd)
			if tc.flag == "--config" {
				args = append(args, tc.flag)
				args = append(args, values...)
				if len(values) > 0 {
					args = append(args, cmd...)
				}
			} else {
				args = append(args, cmd...)
				args = append(args, tc.flag)
				args = append(args, values...)
			}
			if err := (App{}).Run(t.Context(), args); err == nil || !strings.Contains(err.Error(), tc.flag) {
				t.Errorf("%q: expected %s error, got %v", args, tc.flag, err)
			}
		}
	}
}

func TestValidSelectorsAndLiteralArguments(t *testing.T) {
	opts, err := parseOptions("export", []string{"markdown", "--limit=3", "--out=--directory"})
	if err != nil || opts.Limit != 3 || opts.outDir != "--directory" {
		t.Fatalf("inline export options: %v", err)
	}
	if _, err := parseOptions("sync", []string{"--source=desktop-cache", "--source", "private-api"}); err == nil {
		t.Fatal("accepted conflicting sources")
	}
	for _, term := range []string{"--help", "--json", "--limit", "--config"} {
		var out bytes.Buffer
		err := (App{Stdout: &out}).Run(t.Context(), []string{"--config", writeTestConfig(t), "--json", "search", "--", term})
		if err != nil || !strings.Contains(out.String(), term) || strings.Contains(out.String(), "Usage:") {
			t.Errorf("search %s: %v", term, err)
		}
	}
}

func TestSearchHelpWithOptions(t *testing.T) {
	cfg := writeTestConfig(t)
	for _, tc := range []struct {
		args []string
		help bool
	}{
		{[]string{"--limit", "5", "--help"}, true},
		{[]string{"--limit=5", "-h"}, true},
		{[]string{"--help", "installation"}, false},
		{[]string{"--limit=5", "--", "--help"}, false},
	} {
		var out bytes.Buffer
		args := append([]string{"--config", cfg, "--json", "search"}, tc.args...)
		if err := (App{Stdout: &out}).Run(t.Context(), args); err != nil || strings.Contains(out.String(), "Usage:") != tc.help {
			t.Errorf("search %q: wrong help behavior: %v", tc.args, err)
		}
	}
}
