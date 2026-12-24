package granolamcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func stub(t *testing.T, status string) caller {
	t.Helper()
	return func(_ context.Context, tool string, args, out any) error {
		var x any
		switch tool {
		case "get_account_info":
			x = map[string]any{"email": "Synthetic@Example.test"}
		case "search_meetings":
			if status == "incomplete" {
				x = map[string]any{"meetings": []any{}, "completion_status": "incomplete"}
				break
			}
			a := args.(map[string]any)
			if a["cursor"] == nil {
				x = map[string]any{"meetings": []any{}, "next_cursor": "next"}
			} else {
				x = map[string]any{"meetings": []any{map[string]any{"id": "a", "duplicate_recordings": map[string]any{"other_ids": []string{"b"}}}}, "completion_status": "complete"}
			}
		case "get_meetings":
			ids := args.(map[string]any)["meeting_ids"].([]string)
			rows := []any{}
			for _, id := range ids {
				rows = append(rows, map[string]any{"id": id, "title": "Synthetic", "summary": "summary", "meeting_at": "2026-01-03T00:00:00Z", "private_notes": "secret", "url": "https://secret"})
			}
			x = map[string]any{"meetings": rows}
		default:
			t.Fatalf("unexpected method %s", tool)
		}
		raw, _ := json.Marshal(x)
		return json.Unmarshal(raw, out)
	}
}
func TestReadSynthetic(t *testing.T) {
	now := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	rows, err := read(t.Context(), stub(t, "ok"), now)
	if err != nil || len(rows) != 2 || rows[0].ID == rows[1].ID || rows[0].Summary != "summary" || strings.Contains(fmt.Sprint(rows), "secret") {
		t.Fatalf("rows=%+v err=%v", rows, err)
	}
	again, err := read(t.Context(), stub(t, "ok"), now)
	if err != nil || rows[0].ID != again[0].ID {
		t.Fatal("identity is unstable")
	}
	if rows, err := read(t.Context(), stub(t, "incomplete"), now); !errors.Is(err, ErrIncomplete) || len(rows) > 0 {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
}
func TestConfigStrict(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	for _, tc := range []struct {
		value string
		good  bool
	}{
		{`{"imports":[],"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp"}}}`, true},
		{`{"imports":[],"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp","auth":"oauth"}}}`, true},
		{`{"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp"}}}`, false},
		{`{"imports":[],"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp","command":"evil"}}}`, false},
		{`{"imports":[],"mcpServers":{"granola":{"url":"https://example.test/mcp"}}}`, false},
	} {
		if err := os.WriteFile(p, []byte(tc.value), 0600); err != nil {
			t.Fatal(err)
		}
		if (validateConfig(p) == nil) != tc.good {
			t.Fatalf("unexpected config result for %s", tc.value)
		}
	}
}
func TestDecode(t *testing.T) {
	for _, s := range []string{`{"email":"fixture"}`, `{"structuredContent":{"email":"fixture"}}`, `{"content":[{"type":"text","text":"{\"email\":\"fixture\"}"}]}`} {
		var v struct {
			Email string `json:"email"`
		}
		if err := decode([]byte(s), &v); err != nil || v.Email != "fixture" {
			t.Fatalf("%s %+v %v", s, v, err)
		}
	}
	var out any
	if !errors.Is(decode([]byte(`{"isError":true}`), &out), ErrIncomplete) {
		t.Fatal("accepted error")
	}
}

func TestMCPorterCachedOAuthSynthetic(t *testing.T) {
	binary, err := exec.LookPath("mcporter")
	if err != nil {
		t.Skip("mcporter unavailable")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	const token = "synthetic-test-token"
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if len(req.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "synthetic", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "get_meetings", "inputSchema": map[string]any{"type": "object"}}, map[string]any{"name": "get_account_info", "inputSchema": map[string]any{"type": "object"}}}}
		case "tools/call":
			body := `{"email":"synthetic@example.test"}`
			if req.Params.Name == "get_meetings" {
				body = `<connected_user_email>synthetic@example.test</connected_user_email>
Synthetic banner
<meetings_data count="1"><meeting id="a" title="Fixture"><summary>Tagged &amp; safe</summary></meeting></meetings_data>`
			}
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": body}}}
		default:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "error": map[string]any{"code": -32601, "message": "unsupported"}})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	})
	server := httptest.NewServer(handler)
	defer server.Close()
	cfg := filepath.Join(home, "mcporter.json")
	if err := os.WriteFile(cfg, []byte(fmt.Sprintf(`{"imports":[],"mcpServers":{"granola":{"url":%q,"auth":"oauth"}}}`, server.URL)), 0600); err != nil {
		t.Fatal(err)
	}
	tokens := filepath.Join(home, "tokens.json")
	if err := os.WriteFile(tokens, []byte(`{"tokens":{"access_token":"synthetic-test-token","token_type":"Bearer"},"clientInfo":{"client_id":"synthetic-client"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	seed := exec.CommandContext(ctx, binary, "vault", "set", "granola", "--config", cfg, "--tokens-file", tokens)
	if out, err := seed.CombinedOutput(); err != nil {
		t.Fatalf("seed: %v %s", err, out)
	}
	isolatedCfg := filepath.Join(home, "isolated.json")
	if err := os.WriteFile(isolatedCfg, []byte(fmt.Sprintf(`{"imports":[],"mcpServers":{"granola":{"url":%q,"auth":"oauth"}}}`, server.URL)), 0600); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Email string `json:"email"`
	}
	if err := mcporter(isolatedCfg)(ctx, "get_account_info", map[string]any{}, &got); err != nil || got.Email != "synthetic@example.test" {
		t.Fatalf("call %v %+v", err, got)
	}
	var d detail
	if err := mcporter(isolatedCfg)(ctx, "get_meetings", map[string]any{"meeting_ids": []string{"a"}}, &d); err != nil || len(d.Meetings) != 1 || string(d.Meetings[0].Summary) != `"Tagged \u0026 safe"` {
		t.Fatalf("tagged response: %v %+v", err, d)
	}

}

func TestRejectsIncompleteListings(t *testing.T) {
	now := time.Now()
	for _, scenario := range []string{"missing-status", "repeated-cursor", "missing-id", "unavailable", "missing-summary", "missing-meeting", "duplicate", "unknown-omitted"} {
		t.Run(scenario, func(t *testing.T) {
			base := stub(t, "ok")
			fake := func(ctx context.Context, tool string, args, out any) error {
				if tool == "search_meetings" {
					switch scenario {
					case "missing-status":
						return decode([]byte(`{"meetings":[]}`), out)
					case "repeated-cursor":
						return decode([]byte(`{"meetings":[],"next_cursor":"same"}`), out)
					case "missing-id":
						return decode([]byte(`{"meetings":[{}],"completion_status":"complete"}`), out)
					case "unavailable":
						return ErrUnavailable
					}
				}
				if tool == "get_meetings" {
					switch scenario {
					case "missing-summary":
						return decode([]byte(`{"meetings":[{"id":"a"},{"id":"b","summary":"ok"}]}`), out)
					case "missing-meeting":
						return decode([]byte(`{"meetings":[{"id":"a","summary":"ok"}]}`), out)
					case "duplicate":
						return decode([]byte(`{"meetings":[{"id":"a","summary":"ok"},{"id":"a","summary":"ok"}]}`), out)
					case "unknown-omitted":
						return decode([]byte(`{"meetings":[{"id":"a","summary":"ok"}],"omitted_meetings":["other"]}`), out)
					}
				}
				return base(ctx, tool, args, out)
			}
			rows, err := read(t.Context(), fake, now)
			expected := ErrIncomplete
			if scenario == "unavailable" {
				expected = ErrUnavailable
			}
			if !errors.Is(err, expected) || len(rows) != 0 {
				t.Fatalf("rows=%v err=%v", rows, err)
			}
		})
	}
}

func TestEmptyListingGuidance(t *testing.T) {
	base := stub(t, "ok")
	fake := func(ctx context.Context, tool string, args, out any) error {
		if tool == "search_meetings" {
			return decode([]byte(`{"meetings":[],"completion_status":"complete"}`), out)
		}
		return base(ctx, tool, args, out)
	}
	_, err := read(t.Context(), fake, time.Now())
	if !errors.Is(err, ErrEmpty) || !strings.Contains(err.Error(), "workspace") || !strings.Contains(err.Error(), "meeting") {
		t.Fatalf("empty listing: %v", err)
	}
}

func TestServiceUnavailableGuidance(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want error
	}{
		{`{"issue":{"statusCode":503,"message":"synthetic-private"}}`, ErrServiceUnavailable},
		{`{"error":{"issue":{"statusCode":503}}}`, ErrServiceUnavailable},
		{`{"issue":{"statusCode":429}}`, ErrQuota},
	} {
		var out map[string]any
		err := decode([]byte(tc.raw), &out)
		if !errors.Is(err, tc.want) || strings.Contains(err.Error(), "synthetic-private") {
			t.Fatalf("error: %v", err)
		}
	}
}

func TestReadEndToEndSyntheticCommand(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "mcporter.json")
	if err := os.WriteFile(config, []byte(`{"imports":[],"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
case "$2" in
 granola.get_account_info) printf '%s' '{"email":"synthetic@example.test"}' ;;
 granola.search_meetings) printf '%s' '{"meetings":[{"id":"one"}],"completion_status":"complete"}' ;;
 granola.get_meetings) printf '%s' '{"meetings":[{"id":"one","title":"Synthetic","summary":"summary"}]}' ;;
 *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "mcporter"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GRANOLA_MCP_CONFIG", config)
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	failure := errors.New("synthetic transaction failure")
	if err := Read(t.Context(), nil, func([]Meeting) error { return failure }); !errors.Is(err, failure) {
		t.Fatal(err)
	}
	scope := scopeID("synthetic@example.test")
	if staged, err := loadProgress(scope); err != nil || len(staged) != 1 {
		t.Fatalf("checkpoint lost: %v", err)
	}
	var got []Meeting
	err := Read(t.Context(), nil, func(rows []Meeting) error { got = rows; return nil })
	if staged, err := loadProgress(scope); err != nil || len(staged) != 0 {
		t.Fatalf("checkpoint retained: %v", err)
	}
	if err != nil || len(got) != 1 || got[0].Summary != "summary" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestAccountChangeAbortsObservation(t *testing.T) {
	base := stub(t, "ok")
	calls := 0
	changed := func(ctx context.Context, tool string, args, out any) error {
		if tool == "get_account_info" {
			calls++
			if calls > 1 {
				return decode([]byte(`{"email":"second@example.test"}`), out)
			}
		}
		return base(ctx, tool, args, out)
	}
	if rows, err := read(t.Context(), changed, time.Now()); !errors.Is(err, ErrIncomplete) || len(rows) > 0 {
		t.Fatal("mixed accounts accepted")
	}
}

func TestDetailQuotaResumesWithoutRefetching(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	p := progressOps{load: loadProgress, save: saveProgress}
	detailCalls := 0
	searchCalls := 0
	fake := func(ctx context.Context, tool string, args, out any) error {
		var x any
		switch tool {
		case "get_account_info":
			x = map[string]any{"email": "synthetic@example.test"}
		case "search_meetings":
			searchCalls++
			meetings := make([]any, 101)
			for i := range meetings {
				meetings[i] = map[string]any{"id": fmt.Sprintf("id-%03d", i)}
			}
			x = map[string]any{"meetings": meetings, "completion_status": "complete"}
		case "get_meetings":
			detailCalls++
			items := []any{}
			for _, id := range args.(map[string]any)["meeting_ids"].([]string) {
				summary := ""
				if id == "id-100" {
					summary = "synthetic"
				}
				items = append(items, map[string]any{"id": id, "summary": summary, "title": "synthetic"})
			}
			x = map[string]any{"meetings": items}
		default:
			t.Fatalf("unexpected call %s", tool)
		}
		raw, _ := json.Marshal(x)
		return json.Unmarshal(raw, out)
	}
	now := time.Now()
	if rows, err := collect(t.Context(), fake, now, p); !errors.Is(err, ErrQuota) || len(rows) != 0 || detailCalls != 10 {
		t.Fatalf("rows=%d err=%v calls=%d", len(rows), err, detailCalls)
	}
	cached, err := loadProgress(scopeID("synthetic@example.test"))
	if err != nil || len(cached) != 100 {
		t.Fatalf("staged=%d %v", len(cached), err)
	}
	for id := range cached {
		if !strings.HasPrefix(id, "mcp:") || strings.Contains(id, "id-") {
			t.Fatal("cache contains raw ID")
		}
	}
	rows, err := collect(t.Context(), fake, now, p)
	if err != nil || len(rows) != 101 || rows[100].Summary != "synthetic" || detailCalls != 11 || searchCalls != 2 {
		t.Fatalf("rows=%d err=%v detail=%d listings=%d", len(rows), err, detailCalls, searchCalls)
	}
	cached, err = loadProgress(scopeID("synthetic@example.test"))
	if err != nil || len(cached) != 101 {
		t.Fatalf("checkpoint lost before commit %v", err)
	}
}

func TestBatchOmissionsAndEmptySummary(t *testing.T) {
	calls := 0
	fake := func(ctx context.Context, tool string, args, out any) error {
		var x any
		switch tool {
		case "get_account_info":
			x = map[string]any{"email": "synthetic@example.test"}
		case "search_meetings":
			x = map[string]any{"meetings": []any{map[string]any{"id": "a"}, map[string]any{"id": "b"}}, "completion_status": "complete"}
		case "get_meetings":
			calls++
			if calls == 1 {
				x = map[string]any{"meetings": []any{map[string]any{"id": "a", "summary": nil}}, "omitted_meetings": []any{"b"}}
			} else {
				x = map[string]any{"meetings": []any{map[string]any{"id": "b", "summary": "ok"}}}
			}
		default:
			t.Fatalf("unexpected %s", tool)
		}
		raw, _ := json.Marshal(x)
		return json.Unmarshal(raw, out)
	}
	rows, err := read(t.Context(), fake, time.Now())
	if err != nil || len(rows) != 2 || rows[0].Summary != "" || rows[1].Summary != "ok" || calls != 2 {
		t.Fatalf("rows=%+v calls=%d err=%v", rows, calls, err)
	}
}

func TestDetailFailureKeepsCompletedBatch(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	p := progressOps{load: loadProgress, save: saveProgress}
	calls := 0
	fail := true
	fake := func(ctx context.Context, tool string, args, out any) error {
		var x any
		switch tool {
		case "get_account_info":
			x = map[string]any{"email": "synthetic@example.test"}
		case "search_meetings":
			meetings := make([]any, 11)
			for i := range meetings {
				meetings[i] = map[string]any{"id": fmt.Sprintf("id-%02d", i)}
			}
			x = map[string]any{"meetings": meetings, "completion_status": "complete"}
		case "get_meetings":
			calls++
			if calls == 2 && fail {
				return ErrUnavailable
			}
			meetings := []any{}
			for _, id := range args.(map[string]any)["meeting_ids"].([]string) {
				meetings = append(meetings, map[string]any{"id": id, "summary": "summary"})
			}
			x = map[string]any{"meetings": meetings}
		default:
			t.Fatalf("unexpected %s", tool)
		}
		raw, _ := json.Marshal(x)
		return json.Unmarshal(raw, out)
	}
	if _, err := collect(t.Context(), fake, time.Now(), p); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err=%v", err)
	}
	cached, err := loadProgress(scopeID("synthetic@example.test"))
	if err != nil || len(cached) != 10 {
		t.Fatalf("cached=%d err=%v", len(cached), err)
	}
	fail = false
	rows, err := collect(t.Context(), fake, time.Now(), p)
	if err != nil || len(rows) != 11 || calls != 3 {
		t.Fatalf("rows=%d err=%v calls=%d", len(rows), err, calls)
	}
}

func read(ctx context.Context, call caller, now time.Time) ([]Meeting, error) {
	p := progressOps{load: func(string) (map[string]Meeting, error) { return map[string]Meeting{}, nil }, save: func(string, map[string]Meeting) error { return nil }}
	return collect(ctx, call, now, p)
}

func TestProviderQuotaAndIdentity(t *testing.T) {
	var d detail
	err := decode([]byte(`{"isError":true,"content":[{"type":"text","text":"{\"error\":\"rate_limit\",\"retry_after_seconds\":47,\"message\":\"sensitive\"}"}]}`), &d)
	if !errors.Is(err, ErrQuota) || !strings.Contains(err.Error(), "47") || strings.Contains(err.Error(), "sensitive") {
		t.Fatalf("quota without safe delay: %v", err)
	}
	for _, step := range []string{"search_meetings", "get_meetings"} {
		fake := func(_ context.Context, tool string, _ any, out any) error {
			email := "first@example.test"
			if step == tool {
				email = "other@example.test"
			}
			return decode([]byte(`{"email":"first@example.test","connected_user_email":"`+email+`","meetings":[{"id":"a","summary":"text"}],"completion_status":"complete"}`), out)
		}
		if _, err := read(t.Context(), fake, time.Now()); !errors.Is(err, ErrIncomplete) {
			t.Fatalf("mixed identity at %s: %v", step, err)
		}
	}
}

func TestNarrowIncompleteWindow(t *testing.T) {
	base := stub(t, "ok")
	calls := 0
	var boundary string
	fake := func(ctx context.Context, tool string, args, out any) error {
		if tool != "search_meetings" {
			return base(ctx, tool, args, out)
		}
		calls++
		a := args.(map[string]any)
		if calls == 1 {
			return decode([]byte(strings.Replace(listSample, "exhausted", "incomplete", 1)), out)
		}
		if calls == 2 {
			boundary = a["to_date"].(string)
		} else if a["from_date"] != boundary {
			t.Fatal("gap at split")
		}
		return decode([]byte(`{"workspace_name":"Synthetic","meetings":[{"id":"shared"}],"completion_status":"complete"}`), out)
	}
	rows, err := read(t.Context(), fake, time.Now())
	if err != nil || len(rows) != 1 || calls != 3 {
		t.Fatalf("rows=%d calls=%d err=%v", len(rows), calls, err)
	}
}

func TestFullyOmittedBatchShrinks(t *testing.T) {
	for _, always := range []bool{false, true} {
		base := stub(t, "ok")
		calls := 0
		fake := func(ctx context.Context, tool string, args, out any) error {
			if tool == "get_meetings" {
				calls++
				ids := args.(map[string]any)["meeting_ids"].([]string)
				if always || len(ids) > 1 {
					raw, _ := json.Marshal(map[string]any{"meetings": []any{}, "omitted_meetings": ids})
					return decode(raw, out)
				}
			}
			return base(ctx, tool, args, out)
		}
		rows, err := read(t.Context(), fake, time.Now())
		if always {
			if err == nil || !strings.Contains(err.Error(), "omitted") || calls != 2 {
				t.Fatalf("expected single refusal: %v %d", err, calls)
			}
		} else if err != nil || len(rows) != 2 || calls != 3 {
			t.Fatalf("failed split: %v %d", err, calls)
		}
	}
}

func TestVerifiedDetailsSurviveFinalAccountOutage(t *testing.T) {
	for _, identified := range []bool{false, true} {
		base := stub(t, "ok")
		fetched, saved := false, 0
		call := func(ctx context.Context, tool string, args, out any) error {
			if tool == "get_account_info" && fetched {
				return ErrServiceUnavailable
			}
			err := base(ctx, tool, args, out)
			if tool == "get_meetings" {
				fetched = true
				if identified {
					out.(*detail).Email = "synthetic@example.test"
				}
			}
			return err
		}
		p := progressOps{
			load: func(string) (map[string]Meeting, error) { return nil, nil },
			save: func(_ string, rows map[string]Meeting) error { saved = len(rows); return nil },
		}
		rows, err := collect(t.Context(), call, time.Now(), p)
		if !errors.Is(err, ErrServiceUnavailable) || len(rows) != 0 || (identified && saved != 2) || (!identified && saved != 0) {
			t.Fatalf("identified=%v saved=%d err=%v", identified, saved, err)
		}
	}
}

func TestUnlistedProgressIsPreservedOutsideArchive(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	email := "synthetic@example.test"
	scope := scopeID(email)
	id := meetingID(email, "expired")
	if err := saveProgress(scope, map[string]Meeting{id: {ID: id, Summary: "aged out"}}); err != nil {
		t.Fatal(err)
	}
	rows, err := collect(t.Context(), stub(t, "ok"), time.Now(), progressOps{load: loadProgress, save: saveProgress})
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows=%v err=%v", rows, err)
	}
	path, err := progressPath(scope, false)
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(filepath.Dir(path), "unlisted-*.json"))
	if err != nil || len(files) != 1 {
		t.Fatalf("missing unlisted record: %v", err)
	}
	data, err := os.ReadFile(files[0])
	if err != nil || !strings.Contains(string(data), "aged out") {
		t.Fatal("lost prior summary")
	}
}

func TestReadReportsActionableSetupAndQuota(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("GRANOLA_MCP_CONFIG", "")
	if err := Read(t.Context(), nil, func([]Meeting) error { return nil }); err == nil || !strings.Contains(err.Error(), "GRANOLA_MCP_CONFIG") {
		t.Fatalf("missing config guidance: %v", err)
	}
	config := filepath.Join(dir, "config.json")
	if err := os.WriteFile(config, []byte(`{"imports":[],"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRANOLA_MCP_CONFIG", config)
	if err := Read(t.Context(), nil, func([]Meeting) error { return nil }); err == nil || !strings.Contains(err.Error(), "mcporter") {
		t.Fatalf("missing executable guidance: %v", err)
	}
	script := "#!/bin/sh\necho '{\"issue\":{\"statusCode\":429,\"message\":\"synthetic-private\"}}'\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "mcporter"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	err := Read(t.Context(), nil, func([]Meeting) error { return nil })
	if !errors.Is(err, ErrQuota) || strings.Contains(err.Error(), "synthetic-private") {
		t.Fatalf("quota result: %v", err)
	}
}

func TestReadSignalsCommittedCleanupFailure(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("PATH", dir)
	config := filepath.Join(dir, "config.json")
	if err := os.WriteFile(config, []byte(`{"imports":[],"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp"}}}`), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GRANOLA_MCP_CONFIG", config)
	script := `#!/bin/sh
case "$2" in
 granola.get_account_info) printf '%s' '{"email":"synthetic@example.test"}' ;;
 granola.search_meetings) printf '%s' '{"meetings":[{"id":"one"}],"completion_status":"complete"}' ;;
 granola.get_meetings) printf '%s' '{"meetings":[{"id":"one","summary":"summary"}]}' ;;
 *) exit 1 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "mcporter"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	committed := false
	err := Read(t.Context(), nil, func(rows []Meeting) error {
		committed = true
		path, err := progressPath(scopeID("synthetic@example.test"), false)
		if err != nil {
			return err
		}
		if err = os.Remove(path); err != nil {
			return err
		}
		if err = os.Mkdir(path, 0700); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(path, "synthetic"), []byte("fixture"), 0600)
	})
	if !committed || err == nil || !strings.Contains(err.Error(), "checkpoint") || strings.Contains(err.Error(), "OAuth") {
		t.Fatalf("committed=%v err=%v", committed, err)
	}
}

func TestCorruptCheckpointReportsRecoveryWithoutFetchingDetails(t *testing.T) {
	for _, name := range []string{"truncated", "invalid-digest"} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
			scope := scopeID("synthetic@example.test")
			data := `{"Scope":"synthetic-private-marker"`
			if name == "invalid-digest" {
				id := meetingID("synthetic@example.test", "a")
				raw, err := json.Marshal(savedProgress{Scope: scope, Rows: map[string]Meeting{id: {ID: id, Summary: "synthetic-private-marker"}}, Digest: strings.Repeat("0", 64)})
				if err != nil {
					t.Fatal(err)
				}
				data = string(raw)
			}
			path, err := progressPath(scope, true)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			details := 0
			base := stub(t, "ok")
			call := func(ctx context.Context, tool string, args, out any) error {
				if tool == "get_meetings" {
					details++
				}
				return base(ctx, tool, args, out)
			}
			rows, err := collect(t.Context(), call, time.Now(), progressOps{load: loadProgress, save: saveProgress})
			if err == nil || !strings.Contains(err.Error(), "checkpoint") || !strings.Contains(err.Error(), "granola-mcp-progress") || strings.Contains(err.Error(), "OAuth") || strings.Contains(err.Error(), "synthetic-private-marker") {
				t.Fatalf("expected sanitized checkpoint recovery, got %v", err)
			}
			if details != 0 || len(rows) != 0 {
				t.Fatalf("fetched details or returned rows: %d %d", details, len(rows))
			}
			preserved, err := os.ReadFile(path)
			if err != nil || string(preserved) != data {
				t.Fatal("checkpoint was modified")
			}
		})
	}
}

func TestProgressWriteFailuresReportDiskGuidance(t *testing.T) {
	for _, scenario := range []string{"checkpoint", "unlisted"} {
		t.Run(scenario, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
			operations := progressOps{
				load: func(string) (map[string]Meeting, error) { return map[string]Meeting{}, nil },
				save: func(string, map[string]Meeting) error { return errors.New("synthetic-private-marker") },
			}
			if scenario == "unlisted" {
				cache, err := os.UserCacheDir()
				if err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(cache, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(cache, "granola-mcp-progress"), []byte("synthetic"), 0600); err != nil {
					t.Fatal(err)
				}
				id := meetingID("synthetic@example.test", "no-longer-listed")
				operations.load = func(string) (map[string]Meeting, error) {
					return map[string]Meeting{id: {ID: id, Summary: "synthetic-private-marker"}}, nil
				}
			}
			rows, err := collect(t.Context(), stub(t, "ok"), time.Now(), operations)
			if err == nil || !strings.Contains(err.Error(), "write") || !strings.Contains(err.Error(), "space") || !strings.Contains(err.Error(), "permissions") || strings.Contains(err.Error(), "OAuth") || strings.Contains(err.Error(), "synthetic-private-marker") || strings.Contains(err.Error(), "delete") {
				t.Fatalf("expected sanitized cache write guidance, got %v", err)
			}
			if len(rows) != 0 {
				t.Fatalf("returned partial rows after cache write failed: %d", len(rows))
			}
		})
	}
}
