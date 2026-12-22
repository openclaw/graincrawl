package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/openclaw/crawlkit/control"
	"github.com/openclaw/graincrawl/internal/config"
	"github.com/openclaw/graincrawl/internal/granola"
	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/output"
	"github.com/openclaw/graincrawl/internal/portable"
	"github.com/openclaw/graincrawl/internal/store"
)

func TestAppStatusAndSecurityCommandsUseTempConfig(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_STATE_HOME"} {
		t.Setenv(name, filepath.Join(root, name))
	}
	cfgPath := writeTestConfig(t)
	run := func(args ...string) []byte {
		t.Helper()
		var out bytes.Buffer
		app := App{Stdout: &out}
		if err := app.Run(context.Background(), args); err != nil {
			t.Fatalf("%v failed: %v", args, err)
		}
		return out.Bytes()
	}
	for _, command := range []string{"sources", "unlock", "secrets", "completion", "runs", "people", "workspaces"} {
		raw := run("--json", "--config", cfgPath, command)
		var envelope output.Envelope
		if err := json.Unmarshal(raw, &envelope); err != nil {
			t.Fatalf("%s envelope: %v\n%s", command, err, raw)
		}
		if !envelope.OK || envelope.Error != "" {
			t.Fatalf("%s did not return a successful envelope: %s", command, raw)
		}
	}

	raw := run("--json", "--config", cfgPath, "tui")
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatalf("empty tui rows: %v\n%s", err, raw)
	}
	if rows == nil || len(rows) != 0 {
		t.Fatalf("empty tui must return an empty array: %s", raw)
	}

	for _, args := range [][]string{
		{"--json", "--config", cfgPath, "status"},
		{"--config", cfgPath, "status", "--json"},
	} {
		raw := run(args...)
		var status control.Status
		if err := json.Unmarshal(raw, &status); err != nil {
			t.Fatalf("%v status: %v\n%s", args, err, raw)
		}
		if status.SchemaVersion != "crawlkit.control.v1" || status.AppID != "graincrawl" ||
			status.State != "ok" || status.ConfigPath != cfgPath {
			t.Fatalf("%v returned unexpected status: %s", args, raw)
		}
		if !slices.ContainsFunc(status.Counts, func(count control.Count) bool {
			return count.ID == "notes" && count.Value == 0
		}) {
			t.Fatalf("%v status lacks the empty archive's note count: %s", args, raw)
		}
	}

	raw = run("--json", "--config", cfgPath, "metadata")
	var manifest control.Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("metadata: %v\n%s", err, raw)
	}
	if manifest.SchemaVersion != "crawlkit.control.v1" || manifest.ID != "graincrawl" ||
		manifest.Paths.DefaultConfig != cfgPath || !slices.Contains(manifest.Capabilities, "desktop-cache") {
		t.Fatalf("unexpected metadata: %s", raw)
	}
	command := manifest.Commands["desktop-cache-import"]
	if !command.JSON || !command.Mutates || !slices.Equal(command.Argv,
		[]string{"graincrawl", "sync", "--source", "desktop-cache", "--json"}) {
		t.Fatalf("unexpected desktop cache import command: %#v", command)
	}
}

func TestAppGlobalVersionFlag(t *testing.T) {
	var out bytes.Buffer
	app := App{Stdout: &out}
	if err := app.Run(context.Background(), []string{"--version"}); err != nil {
		t.Fatalf("--version failed: %v", err)
	}
	if !strings.Contains(out.String(), "version") {
		t.Fatalf("--version output missing version: %s", out.String())
	}
}

func TestAppReportsEncryptedOnlyGranolaState(t *testing.T) {
	cfgPath := writeTestConfig(t)
	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.Granola.ProfilePath, 0o700); err != nil {
		t.Fatal(err)
	}
	cacheRaw := `{"cache":{"version":8,"state":{"transcripts":{}}}}`
	if err := os.WriteFile(filepath.Join(cfg.Granola.ProfilePath, "cache-v6.json"), []byte(cacheRaw), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"supabase.json.enc", "storage.dek"} {
		if err := os.WriteFile(filepath.Join(cfg.Granola.ProfilePath, name), []byte("encrypted"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	for _, command := range [][]string{
		{"--json", "--config", cfgPath, "doctor"},
		{"--config", cfgPath, "doctor"},
		{"--json", "--config", cfgPath, "sync"},
		{"--json", "--config", cfgPath, "sync", "--source", "desktop-cache"},
		{"--config", cfgPath, "sync", "--source", "desktop-cache"},
	} {
		var out bytes.Buffer
		app := App{Stdout: &out}
		if err := app.Run(context.Background(), command); err != nil {
			t.Fatalf("%v failed: %v", command, err)
		}
		text := out.String()
		for _, want := range []string{"encrypted-only", "explicit", "supabase.json"} {
			if !strings.Contains(text, want) {
				t.Fatalf("%v output missing %q:\n%s", command, want, text)
			}
		}
	}

	var unlockOut bytes.Buffer
	app := App{Stdout: &unlockOut}
	if err := app.Run(context.Background(), []string{"--json", "--config", cfgPath, "unlock"}); err != nil {
		t.Fatalf("unlock failed: %v", err)
	}
	if !strings.Contains(unlockOut.String(), "disabled") || strings.Contains(unlockOut.String(), "keychain_accessed") {
		t.Fatalf("unlock status should remain prompt-free when disabled:\n%s", unlockOut.String())
	}
}

func TestAppBlocksPostMigrationGranolaState(t *testing.T) {
	cfgPath := writeTestConfig(t)
	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Granola.AllowEncryptedJSON = true
	cfg.Security.KeychainPromptMode = "explicit"
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.Granola.ProfilePath, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"cache-v6.json.enc", "supabase.json.enc"} {
		if err := os.WriteFile(filepath.Join(cfg.Granola.ProfilePath, name), []byte("encrypted"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	decryptCalls := 0
	app := App{
		DecryptEncryptedJSON: func(context.Context, string, ...string) (map[string]json.RawMessage, error) {
			decryptCalls++
			return nil, nil
		},
	}

	for _, command := range [][]string{
		{"--json", "--config", cfgPath, "doctor"},
		{"--config", cfgPath, "doctor"},
		{"--json", "--config", cfgPath, "unlock"},
		{"--config", cfgPath, "unlock"},
	} {
		var out bytes.Buffer
		app.Stdout = &out
		if err := app.Run(context.Background(), command); err != nil {
			t.Fatalf("%v failed: %v", command, err)
		}
		if !strings.Contains(out.String(), granola.PostMigrationStateMessage) {
			t.Fatalf("%v output missing migration diagnostic:\n%s", command, out.String())
		}
		for _, forbidden := range []string{"explicit encrypted-json unlock", "current plaintext source"} {
			if strings.Contains(out.String(), forbidden) {
				t.Fatalf("%v output contains dead-end advice %q:\n%s", command, forbidden, out.String())
			}
		}
	}

	var sourcesOut bytes.Buffer
	app.Stdout = &sourcesOut
	if err := app.Run(context.Background(), []string{"--json", "--config", cfgPath, "sources"}); err != nil {
		t.Fatal(err)
	}
	var response struct {
		Result struct {
			Sources []struct {
				Source  model.Source `json:"source"`
				Allowed bool         `json:"allowed"`
				Notes   string       `json:"notes"`
			} `json:"sources"`
		} `json:"result"`
	}
	if err := json.Unmarshal(sourcesOut.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	blocked := map[model.Source]bool{
		model.SourcePrivateAPI:   false,
		model.SourceDesktopCache: false,
	}
	for _, source := range response.Result.Sources {
		if _, ok := blocked[source.Source]; !ok {
			continue
		}
		if source.Allowed || source.Notes != granola.PostMigrationStateMessage {
			t.Fatalf("source support = %#v", source)
		}
		blocked[source.Source] = true
	}
	for source, seen := range blocked {
		if !seen {
			t.Fatalf("sources output did not include blocked %s: %s", source, sourcesOut.String())
		}
	}

	for _, command := range [][]string{
		{"--config", cfgPath, "sync", "--source", "private-api"},
		{"--config", cfgPath, "sync", "--source", "private-api", "--unlock", "encrypted-json"},
		{"--config", cfgPath, "sync", "--source", "desktop-cache"},
		{"--config", cfgPath, "sync", "--source", "desktop-cache", "--unlock", "encrypted-json"},
		{"--config", cfgPath, "unlock", "encrypted-json"},
	} {
		var out bytes.Buffer
		app.Stdout = &out
		err := app.Run(context.Background(), command)
		if err == nil {
			t.Fatalf("%v succeeded; want nonzero command error", command)
		}
		if !strings.Contains(err.Error(), granola.PostMigrationStateMessage) {
			t.Fatalf("%v error missing migration diagnostic: %v", command, err)
		}
		for _, forbidden := range []string{"explicit encrypted-json unlock", "current plaintext source"} {
			if strings.Contains(err.Error(), forbidden) {
				t.Fatalf("%v error contains dead-end advice %q: %v", command, forbidden, err)
			}
		}
	}
	if decryptCalls != 0 {
		t.Fatalf("post-migration commands invoked decryptor %d times", decryptCalls)
	}
}

func TestAppExplicitEncryptedJSONUnlockRedactsPayload(t *testing.T) {
	cfgPath := writeTestConfig(t)
	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Granola.AllowEncryptedJSON = true
	cfg.Security.KeychainPromptMode = "explicit"
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cfg.Granola.ProfilePath, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"storage.dek", "cache-v6.json.enc", "supabase.json.enc"} {
		if err := os.WriteFile(filepath.Join(cfg.Granola.ProfilePath, name), []byte("encrypted"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cacheRaw := json.RawMessage(`{"cache":{"version":8,"state":{"documents":{"doc1":{"id":"doc1","created_at":"2026-05-06T01:00:00Z","updated_at":"2026-05-06T02:00:00Z","title":"Sensitive title","notes_plain":"Sensitive note"}},"transcripts":{}}}}`)
	supabaseRaw := json.RawMessage(`{"workos_tokens":"{\"access_token\":\"synthetic-secret-token\",\"refresh_token\":\"synthetic-refresh-token\",\"obtained_at\":4102444800000,\"expires_in\":3600}","user_info":"{\"email\":\"private@example.com\"}"}`)
	decryptCalls := 0
	app := App{
		DecryptEncryptedJSON: func(_ context.Context, _ string, names ...string) (map[string]json.RawMessage, error) {
			decryptCalls++
			return map[string]json.RawMessage{
				"cache-v6.json.enc": cacheRaw,
				"supabase.json.enc": supabaseRaw,
			}, nil
		},
	}

	var doctorOut bytes.Buffer
	app.Stdout = &doctorOut
	if err := app.Run(context.Background(), []string{"--json", "--config", cfgPath, "doctor"}); err != nil {
		t.Fatal(err)
	}
	if decryptCalls != 0 {
		t.Fatal("doctor invoked encrypted-json decryptor")
	}

	var unlockOut bytes.Buffer
	app.Stdout = &unlockOut
	if err := app.Run(context.Background(), []string{"--json", "--config", cfgPath, "unlock", "encrypted-json"}); err != nil {
		t.Fatal(err)
	}
	if decryptCalls != 1 {
		t.Fatalf("expected one explicit decryptor call, got %d", decryptCalls)
	}
	var payload map[string]any
	if err := json.Unmarshal(unlockOut.Bytes(), &payload); err != nil {
		t.Fatalf("decode unlock output: %v", err)
	}
	if payload["ok"] != true {
		t.Fatalf("unlock envelope = %v", payload)
	}
	result, ok := payload["result"].(map[string]any)
	if !ok || result["surface"] != "encrypted-json" || result["keychain_accessed"] != true {
		t.Fatalf("unlock result = %v", payload["result"])
	}
	cache, ok := result["cache"].(map[string]any)
	if !ok || cache["document_count"] != float64(1) {
		t.Fatalf("unlock cache summary = %v", result["cache"])
	}
	token, ok := result["token"].(map[string]any)
	if !ok || token["present"] != true {
		t.Fatalf("unlock token summary = %v", result["token"])
	}
	normalized, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	text := string(normalized)
	for _, forbidden := range []string{"synthetic-secret-token", "synthetic-refresh-token", "Sensitive title", "Sensitive note", "private@example.com"} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("unlock output leaked %q:\n%s", forbidden, text)
		}
	}
}

func TestAppFormerEncryptedJSONHelperCommandCannotDecrypt(t *testing.T) {
	decryptCalls := 0
	var out bytes.Buffer
	app := App{
		Stdout: &out,
		DecryptEncryptedJSON: func(context.Context, string, ...string) (map[string]json.RawMessage, error) {
			decryptCalls++
			return nil, nil
		},
	}
	err := app.Run(context.Background(), []string{"_encrypted-json-helper"})
	if err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("expected former helper command rejection, got %v", err)
	}
	if decryptCalls != 0 {
		t.Fatalf("former helper command invoked decryptor %d times", decryptCalls)
	}
	if out.Len() != 0 {
		t.Fatalf("former helper command wrote output: %q", out.String())
	}
}

func TestAppSnapshotExportImportUseTempArchive(t *testing.T) {
	ctx := context.Background()
	sourceConfigPath := writeTestConfig(t)
	sourceConfig, _, err := config.Load(sourceConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	source, err := store.Open(ctx, sourceConfig.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	title, body := "Snapshot note", "Synthetic archived note body"
	now := time.Date(2026, 7, 16, 12, 0, 0, 0, time.UTC)
	if err := source.UpsertNote(ctx, model.Note{
		ID: "snapshot-note", Title: &title, NotesPlain: &body, Type: "meeting",
		CreatedAt: now, UpdatedAt: now, LastSeenAt: now, Source: model.SourcePrivateAPI,
	}); err != nil {
		t.Fatal(err)
	}

	destinationConfigPath := writeTestConfig(t)
	snapshotDir := filepath.Join(t.TempDir(), "snapshot")
	for _, step := range []struct {
		args []string
		mode string
	}{
		{args: []string{"--json", "--config", sourceConfigPath, "snapshot", "create", "--out", snapshotDir}},
		{args: []string{"--json", "--config", destinationConfigPath, "import", snapshotDir}, mode: "merge"},
	} {
		var out bytes.Buffer
		app := App{Stdout: &out}
		if err := app.Run(ctx, step.args); err != nil {
			t.Fatalf("snapshot command %q failed: %v", step.args, err)
		}
		var envelope struct {
			OK     bool `json:"ok"`
			Result struct {
				SnapshotDir string             `json:"snapshot_dir"`
				Mode        string             `json:"mode"`
				Manifest    *portable.Manifest `json:"manifest"`
			} `json:"result"`
		}
		if err := json.Unmarshal(out.Bytes(), &envelope); err != nil {
			t.Fatalf("decode snapshot command %q: %v", step.args, err)
		}
		if !envelope.OK || envelope.Result.SnapshotDir != snapshotDir || envelope.Result.Mode != step.mode || envelope.Result.Manifest == nil || len(envelope.Result.Manifest.Tables) == 0 {
			t.Fatalf("snapshot command %q returned unexpected envelope: %s", step.args, out.String())
		}
	}

	destinationConfig, _, err := config.Load(destinationConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	destination, err := store.Open(ctx, destinationConfig.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer destination.Close()
	note, ok, err := destination.GetNote(ctx, "snapshot-note")
	if err != nil || !ok {
		t.Fatalf("imported snapshot note: ok=%v err=%v", ok, err)
	}
	if note.Title == nil || *note.Title != title || note.NotesPlain == nil || *note.NotesPlain != body || note.Source != model.SourcePrivateAPI {
		t.Fatalf("imported snapshot note payload changed: %#v", note)
	}
}

func TestTUIJSONIncludesNoteTranscriptAndPanelDetails(t *testing.T) {
	ctx := context.Background()
	cfgPath := writeTestConfig(t)
	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, cfg.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	title := "Product Review"
	noteText := "note body decision"
	panelText := "panel action item"
	if err := st.UpsertNote(ctx, model.Note{
		ID:            "doc-1",
		Title:         &title,
		Type:          "meeting",
		CreatedAt:     now,
		UpdatedAt:     now,
		NotesMarkdown: &noteText,
		Source:        model.SourcePrivateAPI,
		LastSeenAt:    now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTranscriptChunk(ctx, model.TranscriptChunk{
		ID:             "chunk-1",
		DocumentID:     "doc-1",
		StartTimestamp: now,
		EndTimestamp:   now.Add(time.Second),
		Source:         "mic",
		Text:           "conversation transcript text",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertPanel(ctx, model.Panel{
		ID:              "panel-1",
		DocumentID:      "doc-1",
		Title:           &title,
		ContentMarkdown: &panelText,
		CreatedAt:       now,
		Source:          model.SourcePrivateAPI,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	app := App{Stdout: &out}
	if err := app.Run(ctx, []string{"--json", "--config", cfgPath, "tui"}); err != nil {
		t.Fatalf("tui json failed: %v", err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(out.Bytes(), &rows); err != nil {
		t.Fatalf("parse tui rows: %v\n%s", err, out.String())
	}
	if len(rows) != 1 {
		t.Fatalf("expected 1 tui row, got %d", len(rows))
	}
	detail := rows[0]["detail"].(string)
	for _, want := range []string{"## Notes", "note body decision", "## Conversation", "conversation transcript text", "## Panels", "panel action item"} {
		if !strings.Contains(detail, want) {
			t.Fatalf("detail missing %q:\n%s", want, detail)
		}
	}
}

func TestAppSQLRunsReadOnlyQueries(t *testing.T) {
	ctx := context.Background()
	cfgPath := writeTestConfig(t)
	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, cfg.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 5, 6, 10, 0, 0, 0, time.UTC)
	title := "Planning"
	if err := st.UpsertNote(ctx, model.Note{
		ID:         "doc-1",
		Title:      &title,
		Type:       "meeting",
		CreatedAt:  now,
		UpdatedAt:  now,
		Source:     model.SourcePrivateAPI,
		LastSeenAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	app := App{Stdout: &out}
	if err := app.Run(ctx, []string{"--json", "--config", cfgPath, "sql", "select source, count(*) as notes from notes group by source"}); err != nil {
		t.Fatalf("sql failed: %v", err)
	}
	var envelope struct {
		OK     bool   `json:"ok"`
		Error  string `json:"error"`
		Result struct {
			Columns []string   `json:"columns"`
			Rows    [][]string `json:"rows"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &envelope); err != nil {
		t.Fatalf("decode sql result: %v", err)
	}
	if !envelope.OK || envelope.Error != "" || !slices.Equal(envelope.Result.Columns, []string{"source", "notes"}) || len(envelope.Result.Rows) != 1 || !slices.Equal(envelope.Result.Rows[0], []string{"private-api", "1"}) {
		t.Fatalf("unexpected sql result: %s", out.String())
	}
	if err := app.Run(ctx, []string{"--config", cfgPath, "sql", "delete from notes"}); err == nil || !strings.Contains(err.Error(), "only read-only sql is allowed") {
		t.Fatalf("expected read-only rejection, got %v", err)
	}
	st, err = store.Open(ctx, cfg.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	note, ok, err := st.GetNote(ctx, "doc-1")
	if err != nil || !ok {
		t.Fatalf("note after rejected write: ok=%v err=%v", ok, err)
	}
	if note.Title == nil || *note.Title != title || note.Source != model.SourcePrivateAPI {
		t.Fatalf("rejected write changed note: %#v", note)
	}
}

func TestAppPreservesFlagLikeCommandArguments(t *testing.T) {
	ctx := context.Background()
	cfgPath := writeTestConfig(t)

	var sqlOut bytes.Buffer
	app := App{Stdout: &sqlOut}
	if err := app.Run(ctx, []string{"--json", "--config", cfgPath, "sql", "select '--json' as flag"}); err != nil {
		t.Fatalf("sql with flag-like literal failed: %v", err)
	}
	if !strings.Contains(sqlOut.String(), "--json") {
		t.Fatalf("sql output lost flag-like literal: %s", sqlOut.String())
	}

	var searchOut bytes.Buffer
	app.Stdout = &searchOut
	if err := app.Run(ctx, []string{"--json", "--config", cfgPath, "search", "--config"}); err != nil {
		t.Fatalf("search with flag-like term failed: %v", err)
	}
	if !strings.Contains(searchOut.String(), "--config") {
		t.Fatalf("search output lost flag-like query: %s", searchOut.String())
	}
}

func TestAppPreservesTrailingJSONSearchArgument(t *testing.T) {
	ctx := context.Background()
	cfgPath := writeTestConfig(t)
	cfg, _, err := config.Load(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, cfg.Paths.DBPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	title := "literal --json query"
	if err := st.UpsertNote(ctx, model.Note{ID: "literal-json", Title: &title, Type: "meeting"}); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	app := App{Stdout: &out}
	if err := app.Run(ctx, []string{"--config", cfgPath, "search", "--json"}); err != nil {
		t.Fatalf("search with literal trailing --json failed: %v", err)
	}
	if got := out.String(); !strings.HasPrefix(got, "literal-json\t"+title+"\t") {
		t.Fatalf("literal --json search lost its match or changed output format: %q", got)
	}
}

func TestAppAcceptsTrailingJSONAfterSearchQuery(t *testing.T) {
	cfgPath := writeTestConfig(t)
	var out bytes.Buffer
	app := App{Stdout: &out}

	if err := app.Run(context.Background(), []string{"--config", cfgPath, "search", "needle", "--json"}); err != nil {
		t.Fatalf("search with trailing --json failed: %v", err)
	}
	if !strings.Contains(out.String(), `"ok": true`) || !strings.Contains(out.String(), `"notes"`) {
		t.Fatalf("search with trailing --json did not emit JSON: %s", out.String())
	}
}

func TestParseGlobalFlagsPreservesFreeFormJSONArguments(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantJSON bool
		wantRest []string
	}{
		{
			name:     "search literal",
			args:     []string{"search", "--json"},
			wantRest: []string{"search", "--json"},
		},
		{
			name:     "search json output prefix",
			args:     []string{"--json", "search", "--json"},
			wantJSON: true,
			wantRest: []string{"search", "--json"},
		},
		{
			name:     "search trailing json output",
			args:     []string{"search", "needle", "--json"},
			wantJSON: true,
			wantRest: []string{"search", "needle"},
		},
		{
			name:     "sql trailing argument",
			args:     []string{"sql", "select 1", "--json"},
			wantRest: []string{"sql", "select 1", "--json"},
		},
		{
			name:     "sql json output prefix",
			args:     []string{"--json", "sql", "select 1", "--json"},
			wantJSON: true,
			wantRest: []string{"sql", "select 1", "--json"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flags, rest, err := parseGlobalFlags(tt.args)
			if err != nil {
				t.Fatal(err)
			}
			if flags.JSON != tt.wantJSON {
				t.Fatalf("JSON flag = %v, want %v", flags.JSON, tt.wantJSON)
			}
			if !slices.Equal(rest, tt.wantRest) {
				t.Fatalf("command arguments changed: got %q want %q", rest, tt.wantRest)
			}
		})
	}
}

func TestParseGlobalFlagsDoesNotConsumeCommandConfigArgument(t *testing.T) {
	flags, rest, err := parseGlobalFlags([]string{"search", "--config", "foo"})
	if err != nil {
		t.Fatal(err)
	}
	if flags.ConfigPath != "" {
		t.Fatalf("command argument became global config path: %q", flags.ConfigPath)
	}
	want := []string{"search", "--config", "foo"}
	if !slices.Equal(rest, want) {
		t.Fatalf("command arguments changed: got %q want %q", rest, want)
	}
}

func TestAppInitDoesNotOverwriteExistingConfig(t *testing.T) {
	root := t.TempDir()
	cfgPath := filepath.Join(root, "config.toml")
	sentinel := []byte("sentinel = true\n")
	if err := os.WriteFile(cfgPath, sentinel, 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	app := App{Stdout: &out}
	err := app.Run(context.Background(), []string{"--config", cfgPath, "init", "--json"})
	if err == nil || !strings.Contains(err.Error(), "config already exists") {
		t.Fatalf("expected config exists error, got %v", err)
	}
	got, err := os.ReadFile(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, sentinel) {
		t.Fatalf("init overwrote existing config: %q", string(got))
	}
}

func TestAppRejectsUnknownCommand(t *testing.T) {
	var out bytes.Buffer
	app := App{Stdout: &out}
	if err := app.Run(context.Background(), []string{"bogus"}); err == nil {
		t.Fatal("expected unknown command error")
	}
}

func TestParseSyncOptionsKeepsSkipFlags(t *testing.T) {
	opts, err := parseOptions("sync", []string{"--source", "desktop-cache", "--limit", "2", "--unlock", "encrypted-json", "--no-transcripts", "--no-panels"})
	if err != nil {
		t.Fatal(err)
	}
	if opts.Source != model.SourceDesktopCache || opts.Limit != 2 {
		t.Fatalf("bad source or limit: %#v", opts)
	}
	if opts.UnlockSurface != "encrypted-json" {
		t.Fatalf("unlock surface = %q", opts.UnlockSurface)
	}
	if !opts.SkipTranscripts || !opts.SkipPanels {
		t.Fatalf("expected skip flags, got %#v", opts)
	}
}

func TestParseSyncOptionsRejectsInvalidLimit(t *testing.T) {
	for _, args := range [][]string{
		{"--limit", "0"},
		{"--limit", "-1"},
		{"--limit", "many"},
	} {
		if _, err := parseOptions("sync", args); err == nil {
			t.Fatalf("sync %v succeeded with invalid limit", args)
		}
	}
}

func TestShellCompletions(t *testing.T) {
	for shell, completion := range map[string]string{
		"bash": bashCompletion(),
		"zsh":  zshCompletion(),
	} {
		for _, want := range []string{"check-update", "--unlock", "encrypted-json", "private-api", "public-api", "desktop-cache"} {
			if !strings.Contains(completion, want) {
				t.Errorf("%s completion missing %q", shell, want)
			}
		}
		for _, unsupported := range []string{"companion-cli", "opfs"} {
			if strings.Contains(completion, unsupported) {
				t.Errorf("%s suggests unsupported source %q", shell, unsupported)
			}
		}
	}
}

func writeTestConfig(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	cfg, _, err := config.Defaults()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Paths.DBPath = filepath.Join(root, "graincrawl.db")
	cfg.Paths.CacheDir = filepath.Join(root, "cache")
	cfg.Paths.LogDir = filepath.Join(root, "logs")
	cfg.Paths.SnapshotDir = filepath.Join(root, "snapshots")
	cfg.Granola.ProfilePath = filepath.Join(root, "Granola")
	cfgPath := filepath.Join(root, "config.toml")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	return cfgPath
}

func TestZshCompletionRegistersWhenSourced(t *testing.T) {
	zsh, err := exec.LookPath("zsh")
	if err != nil {
		t.Skip("zsh unavailable")
	}
	script := filepath.Join(t.TempDir(), "graincrawl.zsh")
	if err := os.WriteFile(script, []byte(zshCompletion()), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(zsh, "-f", "-c", `autoload -Uz compinit && compinit -i -D && source "$1" && [[ ${_comps[graincrawl]} == _graincrawl ]]`, "--", script)
	cmd.Env = append(os.Environ(), "HOME="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("source completion: %v: %s", err, out)
	}
}
