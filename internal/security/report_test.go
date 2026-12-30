package security

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/openclaw/graincrawl/internal/config"
	"github.com/openclaw/graincrawl/internal/granola"
	"github.com/openclaw/graincrawl/internal/model"
)

func TestUnlockReportDoesNotRequireCompanion(t *testing.T) {
	cfg := config.Config{
		Granola:  config.GranolaConfig{AllowEncryptedJSON: true},
		Security: config.SecurityConfig{KeychainPromptMode: "explicit"},
	}
	report := Unlock(cfg, false)
	if report.RequiresCompanion {
		t.Fatal("in-process encrypted JSON unlock must not require a companion")
	}
	if !report.PromptAllowed || !strings.Contains(report.Message, "explicit unlock") {
		t.Fatalf("unexpected encrypted JSON unlock report: %#v", report)
	}
}

func TestPublicAPISupportIsImplementedAndUnaffectedByLocalEncryption(t *testing.T) {
	cfg := config.Config{Granola: config.GranolaConfig{AllowPublicAPI: true}}
	profile := t.TempDir()
	if err := os.WriteFile(filepath.Join(profile, "cache-v6.json.enc"), []byte("encrypted"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, source := range Sources(cfg, granola.Paths(profile, "")) {
		if source.Source != model.SourcePublicAPI {
			continue
		}
		if !source.Allowed || !source.Implemented || !source.NeedsSecret || !strings.Contains(source.Notes, "GRANOLA_PUBLIC_API_KEY") {
			t.Fatalf("public API support = %#v", source)
		}
		return
	}
	t.Fatal("public API source missing")
}

func TestMCPSupportIsExplicitAndUnaffectedByLocalEncryption(t *testing.T) {
	profile := t.TempDir()
	if err := os.WriteFile(filepath.Join(profile, "cache-v6.json.enc"), []byte("encrypted"), 0o600); err != nil {
		t.Fatal(err)
	}
	sources := Sources(config.Config{}, granola.Paths(profile, ""))
	if len(sources) == 0 || sources[0].Source != model.SourcePrivateAPI {
		t.Fatalf("existing source order changed: %#v", sources)
	}
	for _, source := range sources {
		if source.Source == model.SourceMCP {
			if !source.Allowed || !source.Implemented || !source.NeedsSecret || !strings.Contains(source.Notes, "explicit") {
				t.Fatalf("MCP support = %#v", source)
			}
			return
		}
	}
	t.Fatal("MCP source missing")
}

func TestUnlockReportExplainsUnsupportedOPFSWithoutCompanion(t *testing.T) {
	report := Unlock(config.Config{Granola: config.GranolaConfig{AllowOPFS: true}}, false)
	if report.RequiresCompanion {
		t.Fatal("unsupported OPFS must not claim a running companion requirement")
	}
	if !strings.Contains(report.Message, "unsupported") || !strings.Contains(report.Message, "no companion") {
		t.Fatalf("unexpected OPFS unlock report: %#v", report)
	}
}

func TestMigratedProfileBlocksLocalSourcesAndUnlock(t *testing.T) {
	cfg := config.Config{
		Granola: config.GranolaConfig{
			AllowPrivateAPI:    true,
			AllowDesktopCache:  true,
			AllowEncryptedJSON: true,
		},
		Security: config.SecurityConfig{KeychainPromptMode: "explicit"},
	}
	profile := t.TempDir()
	for _, name := range []string{"cache-v6.json.enc", "supabase.json.enc"} {
		if err := os.WriteFile(filepath.Join(profile, name), []byte("encrypted"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	paths := granola.Paths(profile, "")
	blockedSources := make(map[model.Source]bool)
	for _, source := range Sources(cfg, paths) {
		switch source.Source {
		case "private-api", "desktop-cache", "encrypted-json":
			blockedSources[source.Source] = true
			if source.Allowed || source.Notes != granola.PostMigrationStateMessage {
				t.Fatalf("migrated source support = %#v", source)
			}
		}
	}
	if len(blockedSources) != 3 {
		t.Fatalf("migrated local sources missing: got %v", blockedSources)
	}

	mixed := t.TempDir()
	if err := os.WriteFile(filepath.Join(mixed, "supabase.json.enc"), []byte("encrypted"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mixed, "cache-v6.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	mixedSources := make(map[model.Source]bool)
	for _, source := range Sources(cfg, granola.Paths(mixed, "")) {
		switch source.Source {
		case "desktop-cache":
			mixedSources[source.Source] = true
			if !source.Allowed {
				t.Fatalf("usable plaintext cache reported unavailable: %#v", source)
			}
		case "private-api":
			mixedSources[source.Source] = true
			if source.Allowed {
				t.Fatalf("encrypted supabase state should block private-api: %#v", source)
			}
		}
	}
	if len(mixedSources) != 2 {
		t.Fatalf("mixed-profile local sources missing: got %v", mixedSources)
	}

	report := Unlock(cfg, true)
	if report.PromptAllowed || report.Message != granola.PostMigrationStateMessage {
		t.Fatalf("migrated unlock report = %#v", report)
	}
}

func TestMigratedProfileKeepsPlaintextPrivateAPIAvailable(t *testing.T) {
	cfg := config.Config{
		Granola: config.GranolaConfig{AllowPrivateAPI: true, AllowDesktopCache: true},
	}
	profile := t.TempDir()
	for _, name := range []string{"supabase.json", "cache-v6.json.enc"} {
		if err := os.WriteFile(filepath.Join(profile, name), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	allowed := make(map[model.Source]bool)
	for _, source := range Sources(cfg, granola.Paths(profile, "")) {
		allowed[source.Source] = source.Allowed
	}
	privateAPI, hasAPI := allowed[model.SourcePrivateAPI]
	desktopCache, hasCache := allowed[model.SourceDesktopCache]
	if !hasAPI || !privateAPI || !hasCache || desktopCache {
		t.Fatalf("source availability = %v", allowed)
	}
}
