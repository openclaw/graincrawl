package granolamcp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

type Meeting struct {
	ID, Title, Summary string
	Start              time.Time
	FetchedAt          *time.Time `json:"FetchedAt,omitempty"`
}

var ErrIncomplete = errors.New("granola MCP returned an incomplete or unsupported response")

var ErrUnavailable = errors.New("granola MCP unavailable; check configuration and OAuth authorization")
var ErrServiceUnavailable = errors.New("granola MCP service unavailable; retry later")
var ErrEmpty = errors.New("granola MCP returned no meetings; check the selected workspace or try again after a meeting")

var ErrQuota = errors.New("granola MCP detail quota reached; retry after the hourly limit resets")

var ErrCleanup = errors.New("sync committed, but the MCP checkpoint could not be removed; check user cache permissions and remove the stale checkpoint")

var errStale = errors.New("old pending summaries preserved outside snapshots in granola-mcp-progress/stale-*.json in the user cache; review and remove manually")
var errRecovered = errors.New("unlisted summaries saved outside snapshots in granola-mcp-progress/unlisted-*.json in the user cache; review and remove manually")

type CommittedWarning struct{ error }

func (w CommittedWarning) Unwrap() error { return w.error }

type caller func(context.Context, string, any, any) error

func Read(ctx context.Context, checkAccount func(string) error, persist func([]Meeting) error) (result error) {
	config := os.Getenv("GRANOLA_MCP_CONFIG")
	if !filepath.IsAbs(config) {
		return errors.New("set GRANOLA_MCP_CONFIG to the absolute path of the dedicated Granola MCP configuration")
	}
	if err := validateConfig(config); err != nil {
		return err
	}
	if _, err := exec.LookPath("mcporter"); err != nil {
		return errors.New("mcporter executable not found on PATH; install mcporter and retry")
	}
	temporary, err := os.CreateTemp("", "graincrawl-granola-mcp-*.json")
	if err != nil {
		return ErrUnavailable
	}
	defer os.Remove(temporary.Name())
	_, writeErr := temporary.WriteString(`{"imports":[],"mcpServers":{"granola":{"url":"https://mcp.granola.ai/mcp","auth":"oauth"}}}`)
	closeErr := temporary.Close()
	if writeErr != nil || closeErr != nil {
		return ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	var scope string
	var warnings []error
	warn := func(err error) { warnings = append(warnings, err) }
	load := func(key string) (map[string]Meeting, error) {
		scope = key
		return loadWithRecovery(key, func() { warn(errStale) })
	}
	defer func() {
		if len(warnings) == 0 {
			return
		}
		if result == nil {
			result = CommittedWarning{errors.Join(warnings...)}
		} else {
			result = errors.Join(result, errors.Join(warnings...))
		}
	}()
	rows, err := collect(ctx, mcporter(temporary.Name()), time.Now().UTC(), progressOps{load: load, save: saveProgress, warn: warn, checkAccount: checkAccount})
	if err != nil {
		return err
	}
	archiveErr := persist(rows)
	if archiveErr != nil {
		for _, m := range rows {
			if strings.TrimSpace(m.Summary) != "" {
				return archiveErr
			}
		}
	}
	if err := clearProgress(scope); err != nil {
		if archiveErr != nil {
			return archiveErr
		}
		warn(ErrCleanup)
	}
	return archiveErr
}

func validateConfig(path string) error {
	unreadable := errors.New("cannot read Granola MCP configuration; check that the file specified by GRANOLA_MCP_CONFIG exists and is readable")
	info, err := os.Lstat(path)
	if err != nil {
		return unreadable
	}
	if !info.Mode().IsRegular() || info.Size() > 65536 {
		return errors.New("GRANOLA_MCP_CONFIG must point to a regular file of at most 64 KiB, not a symlink")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return unreadable
	}
	invalid := errors.New("granola MCP config must contain only the Granola HTTPS server and disable imports")
	var cfg struct {
		Imports []string                              `json:"imports"`
		Servers map[string]map[string]json.RawMessage `json:"mcpServers"`
	}
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || len(top) != 2 || top["imports"] == nil || top["mcpServers"] == nil || json.Unmarshal(raw, &cfg) != nil || cfg.Imports == nil || len(cfg.Imports) != 0 || len(cfg.Servers) != 1 {
		return invalid
	}
	server := cfg.Servers["granola"]
	var address string
	if (len(server) != 1 && len(server) != 2) || json.Unmarshal(server["url"], &address) != nil || address != "https://mcp.granola.ai/mcp" {
		return invalid
	}
	if len(server) == 2 {
		var auth string
		if json.Unmarshal(server["auth"], &auth) != nil || auth != "oauth" {
			return invalid
		}
	}
	return nil
}

func mcporter(config string) caller {
	next := map[string]time.Time{}
	return func(ctx context.Context, tool string, args, out any) error {
		if tool == "get_account_info" || tool == "search_meetings" {
			if delay := time.Until(next[tool]); delay > 0 {
				select {
				case <-ctx.Done():
					return ErrUnavailable
				case <-time.After(delay):
				}
			}
			next[tool] = time.Now().Add(500 * time.Millisecond)
		}
		payload, err := json.Marshal(args)
		if err != nil {
			return ErrIncomplete
		}
		ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "mcporter", "call", "granola."+tool, "--config", config, "--no-oauth", "--timeout", "40000", "--output", "json", "--args", "-")
		cmd.Stdin = bytes.NewReader(payload)
		var stdout, stderr limitedBuffer
		cmd.Stderr = &stderr
		cmd.Stdout = &stdout
		cmd.WaitDelay = 2 * time.Second
		if err := cmd.Run(); err != nil || stdout.exceeded {
			if e := providerError(stderr.data.Bytes()); e != nil {
				return e
			}
			if e := providerError(stdout.data.Bytes()); e != nil {
				return e
			}
			return ErrUnavailable
		}
		return decode(stdout.data.Bytes(), out)
	}
}

type limitedBuffer struct {
	data     bytes.Buffer
	exceeded bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	const limit = 8 << 20
	if len(p) > limit-b.data.Len() {
		b.exceeded = true
		return 0, errors.New("output limit")
	}
	return b.data.Write(p)
}

func providerError(raw []byte) error {
	for range 2 {
		var e struct {
			Code  string          `json:"code"`
			Type  string          `json:"type"`
			After int             `json:"retry_after_seconds"`
			Retry int             `json:"retry_after"`
			Error json.RawMessage `json:"error"`
			Issue struct {
				StatusCode int    `json:"statusCode"`
				Kind       string `json:"kind"`
			} `json:"issue"`
		}
		if json.Unmarshal(raw, &e) != nil {
			return nil
		}
		if e.Issue.Kind == "auth" || e.Issue.StatusCode == 401 || e.Issue.StatusCode == 403 {
			return errors.New("Granola OAuth authorization rejected; run mcporter auth granola --config \"$GRANOLA_MCP_CONFIG\" with the dedicated configuration and retry")
		}
		if e.Issue.Kind == "offline" || (e.Issue.StatusCode >= 500 && e.Issue.StatusCode < 600) {
			return ErrServiceUnavailable
		}
		if e.Code == "rate_limit" || e.Type == "rate_limit" || string(e.Error) == `"rate_limit"` || e.Issue.StatusCode == 429 {
			if e.After == 0 {
				e.After = e.Retry
			}
			if e.After > 0 && e.After <= 86400 {
				return fmt.Errorf("%w (retry in %d seconds)", ErrQuota, e.After)
			}
			return ErrQuota
		}
		if len(e.Error) == 0 || e.Error[0] != '{' {
			break
		}
		raw = e.Error
	}
	return nil
}

func decode(raw []byte, out any) error {
	if !utf8.Valid(raw) {
		return ErrIncomplete
	}
	var envelope struct {
		IsError    bool            `json:"isError"`
		Structured json.RawMessage `json:"structuredContent"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	raw = bytes.TrimSpace(raw)
	if bytes.HasPrefix(raw, []byte("<")) {
		return decodeTagged(raw, out)
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return ErrIncomplete
	}
	if e := providerError(raw); e != nil {
		return e
	}
	if len(envelope.Structured) > 0 && string(envelope.Structured) != "null" {
		raw = envelope.Structured
	} else if len(envelope.Content) > 0 {
		if len(envelope.Content) != 1 || envelope.Content[0].Type != "text" {
			return ErrIncomplete
		}
		raw = []byte(envelope.Content[0].Text)
	}
	if e := providerError(raw); e != nil {
		return e
	}
	if envelope.IsError {
		return ErrIncomplete
	}
	raw = bytes.TrimSpace(raw)
	if bytes.HasPrefix(raw, []byte("<")) {
		return decodeTagged(raw, out)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return ErrIncomplete
	}
	return nil
}

type listing struct {
	Email     string `json:"connected_user_email"`
	Workspace string `json:"workspace_name"`
	Meetings  []struct {
		ID        string `json:"id"`
		Duplicate struct {
			OtherIDs []string `json:"other_ids"`
		} `json:"duplicate_recordings"`
	} `json:"meetings"`
	Cursor string `json:"next_cursor"`
	Status string `json:"completion_status"`
}
type detail struct {
	Email    string `json:"connected_user_email"`
	Meetings []struct {
		ID      string          `json:"id"`
		Title   string          `json:"title"`
		Summary json.RawMessage `json:"summary"`
		Start   string          `json:"meeting_at"`
	} `json:"meetings"`
	Omitted []json.RawMessage `json:"omitted_meetings"`
}

type progressOps struct {
	checkAccount func(string) error
	load         func(string) (map[string]Meeting, error)
	save         func(string, map[string]Meeting) error
	warn         func(error)
}

func accountEmail(ctx context.Context, call caller) (string, error) {
	var account struct {
		Email string `json:"email"`
	}
	if err := call(ctx, "get_account_info", map[string]any{}, &account); err != nil {
		return "", err
	}
	email := strings.ToLower(strings.TrimSpace(account.Email))
	if email == "" {
		return "", ErrIncomplete
	}
	return email, nil
}
func sameAccount(ctx context.Context, call caller, email string) error {
	current, err := accountEmail(ctx, call)
	if err != nil {
		return err
	}
	if current != email {
		return ErrIncomplete
	}
	return nil
}
func scopeID(email string) string {
	hash := sha256.Sum256([]byte(email))
	return fmt.Sprintf("%x", hash)
}
func meetingID(email, id string) string {
	hash := sha256.Sum256([]byte(email + "\x00" + id))
	return fmt.Sprintf("mcp:%s:%x", scopeID(email), hash)
}
func collect(ctx context.Context, call caller, now time.Time, p progressOps) ([]Meeting, error) {
	email, err := accountEmail(ctx, call)
	if err != nil {
		return nil, err
	}
	if p.checkAccount != nil {
		if err := p.checkAccount("mcp:" + scopeID(email) + ":"); err != nil {
			return nil, err
		}
	}
	workspace := ""
	started := false
	ids := map[string]bool{}
	var scan func(time.Time, time.Time) error
	scan = func(from, to time.Time) error {
		windowIDs := map[string]bool{}
		cursors := map[string]bool{}
		args := map[string]any{"from_date": from.Format(time.RFC3339), "to_date": to.Format(time.RFC3339), "limit": 100}
		for pages := 0; ; pages++ {
			if pages >= 10000 {
				return ErrIncomplete
			}
			var page listing
			if err := call(ctx, "search_meetings", args, &page); err != nil {
				return err
			}
			if !started {
				started = true
				workspace = page.Workspace
			}
			if page.Workspace != workspace || (page.Email != "" && !strings.EqualFold(page.Email, email)) {
				return ErrIncomplete
			}
			if page.Status == "incomplete" {
				if to.Sub(from) <= 24*time.Hour {
					return fmt.Errorf("%w: Granola could not finish listing meetings even in a one-day window; nothing from this scan was committed; retry later or import an available CSV export", ErrIncomplete)
				}
				mid := from.Add(to.Sub(from) / 2).Truncate(time.Second)
				if err := scan(from, mid); err != nil {
					return err
				}
				return scan(mid, to)
			}
			if page.Meetings == nil || page.Status != "" && page.Status != "complete" {
				return ErrIncomplete
			}
			for _, m := range page.Meetings {
				if !validID(m.ID) {
					return ErrIncomplete
				}
				windowIDs[m.ID] = true
				for _, id := range m.Duplicate.OtherIDs {
					if !validID(id) {
						return ErrIncomplete
					}
					windowIDs[id] = true
				}
			}
			if page.Cursor == "" {
				if page.Status != "complete" {
					return ErrIncomplete
				}
				break
			}
			if cursors[page.Cursor] {
				return ErrIncomplete
			}
			cursors[page.Cursor] = true
			args["cursor"] = page.Cursor
		}
		for id := range windowIDs {
			ids[id] = true
		}
		return nil
	}
	if err := scan(now.Add(-30*24*time.Hour), now); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return nil, ErrEmpty
	}
	if err := sameAccount(ctx, call, email); err != nil {
		return nil, err
	}
	scope := scopeID(email)
	if workspace != "" {
		scope = scopeID(email + "\x00" + workspace)
	}
	cached, err := p.load(scope)
	if errors.Is(err, errProgressWrite) {
		return nil, errProgressWrite
	}
	if err != nil {
		return nil, errProgress
	}
	if cached == nil {
		cached = map[string]Meeting{}
	}
	valid := map[string]bool{}
	sorted := make([]string, 0, len(ids))
	for id := range ids {
		sorted = append(sorted, id)
		valid[meetingID(email, id)] = true
	}
	sort.Strings(sorted)
	orphaned := map[string]Meeting{}
	for id, m := range cached {
		if m.ID != id {
			return nil, ErrIncomplete
		}
		if !valid[id] {
			if strings.TrimSpace(m.Summary) != "" {
				orphaned[id] = m
			}
			delete(cached, id)
		}
	}
	if len(orphaned) > 0 {
		if err := saveUnlisted(scope, orphaned); err != nil {
			return nil, errProgressWrite
		}
		if p.warn != nil {
			p.warn(errRecovered)
		}
		if err := p.save(scope, cached); err != nil {
			return nil, errProgressWrite
		}
	}
	remaining := make([]string, 0, len(sorted))
	for _, id := range sorted {
		if _, ok := cached[meetingID(email, id)]; !ok {
			remaining = append(remaining, id)
		}
	}
	requests, batchSize := 0, 10
	for len(remaining) > 0 {
		if requests == 10 {
			return nil, ErrQuota
		}
		count := min(batchSize, len(remaining))
		batch := remaining[:count]
		var d detail
		requests++
		if err := call(ctx, "get_meetings", map[string]any{"meeting_ids": batch, "attachments": "none"}, &d); err != nil {
			return nil, err
		}
		fetchedAt := time.Now().UTC()
		requested := map[string]bool{}
		for _, id := range batch {
			requested[id] = true
		}
		observed := map[string]bool{}
		if d.Meetings == nil || (d.Email != "" && !strings.EqualFold(d.Email, email)) {
			return nil, ErrIncomplete
		}
		for _, m := range d.Meetings {
			if !requested[m.ID] || observed[m.ID] || m.Summary == nil || !utf8.ValidString(m.Title) {
				return nil, ErrIncomplete
			}
			var summary string
			if string(m.Summary) != "null" && json.Unmarshal(m.Summary, &summary) != nil {
				return nil, ErrIncomplete
			}
			if !utf8.ValidString(summary) {
				return nil, ErrIncomplete
			}
			var start time.Time
			if m.Start != "" {
				start, err = time.Parse(time.RFC3339, m.Start)
				if err != nil {
					return nil, ErrIncomplete
				}
			}
			key := meetingID(email, m.ID)
			cached[key] = Meeting{ID: key, Title: m.Title, Summary: summary, Start: start, FetchedAt: &fetchedAt}
			observed[m.ID] = true
		}
		omitted := make([]string, 0, len(d.Omitted))
		for _, raw := range d.Omitted {
			var id string
			if json.Unmarshal(raw, &id) != nil {
				var object struct {
					ID string `json:"id"`
				}
				if json.Unmarshal(raw, &object) != nil {
					return nil, ErrIncomplete
				}
				id = object.ID
			}
			if !requested[id] || observed[id] {
				return nil, ErrIncomplete
			}
			observed[id] = true
			omitted = append(omitted, id)
		}
		if len(observed) != len(requested) {
			return nil, fmt.Errorf("%w: requested meeting details are missing; check access in the selected workspace and retry or import an available CSV export", ErrIncomplete)
		}
		if len(d.Meetings) == 0 {
			if count == 1 {
				return nil, errors.New("Granola omitted a meeting summary; check access in the selected workspace or import an available CSV export")
			}
			batchSize = count / 2
			continue
		}
		remaining = append(omitted, remaining[count:]...)
		if d.Email == "" {
			if err := sameAccount(ctx, call, email); err != nil {
				return nil, err
			}
		}
		if err := p.save(scope, cached); err != nil {
			return nil, errProgressWrite
		}
	}
	if err := sameAccount(ctx, call, email); err != nil {
		return nil, err
	}
	result := make([]Meeting, 0, len(sorted))
	for _, id := range sorted {
		meeting := cached[meetingID(email, id)]
		if meeting.FetchedAt == nil {
			meeting.FetchedAt = &time.Time{}
		}
		result = append(result, meeting)
	}
	return result, nil
}

func validID(s string) bool { return s != "" && len(s) <= 256 && !strings.ContainsAny(s, "\r\n\x00") }
