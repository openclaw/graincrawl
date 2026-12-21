package doctor

import (
	"time"

	"github.com/openclaw/graincrawl/internal/config"
	"github.com/openclaw/graincrawl/internal/granola"
)

type Report struct {
	ConfigPath  string                `json:"config_path"`
	DBPath      string                `json:"db_path"`
	GranolaApp  granola.AppInfo       `json:"granola_app"`
	Profile     granola.ProfilePaths  `json:"profile"`
	Files       FileReport            `json:"files"`
	Token       *granola.TokenSummary `json:"token,omitempty"`
	Unlock      UnlockReport          `json:"unlock"`
	Diagnostics []Diagnostic          `json:"diagnostics,omitempty"`
}

type FileReport struct {
	CacheV6           granola.FileState `json:"cache_v6"`
	CacheV6Encrypted  granola.FileState `json:"cache_v6_encrypted"`
	Supabase          granola.FileState `json:"supabase"`
	SupabaseEncrypted granola.FileState `json:"supabase_encrypted"`
	StorageDEK        granola.FileState `json:"storage_dek"`
	IndexedDB         granola.FileState `json:"indexed_db"`
	FileSystem        granola.FileState `json:"file_system"`
	CompanionBinary   granola.FileState `json:"companion_binary"`
}

type UnlockReport struct {
	EncryptedJSONRequired bool `json:"encrypted_json_required"`
	PostMigrationState    bool `json:"post_migration_state"`
	OPFSPresent           bool `json:"opfs_present"`
	KeychainMayPrompt     bool `json:"keychain_may_prompt"`
}

type Diagnostic struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

func Run(cfg config.Config, configPath string, now time.Time) Report {
	paths := granola.Paths(cfg.Granola.ProfilePath, cfg.Granola.AppPath)
	report := Report{
		ConfigPath: configPath,
		DBPath:     cfg.Paths.DBPath,
		GranolaApp: granola.InspectApp(cfg.Granola.AppPath),
		Profile:    paths,
		Files: FileReport{
			CacheV6:           granola.StatFile(paths.CacheV6),
			CacheV6Encrypted:  granola.StatFile(paths.CacheV6Encrypted),
			Supabase:          granola.StatFile(paths.Supabase),
			SupabaseEncrypted: granola.StatFile(paths.SupabaseEncrypted),
			StorageDEK:        granola.StatFile(paths.StorageDEK),
			IndexedDB:         granola.StatFile(paths.IndexedDB),
			FileSystem:        granola.StatFile(paths.FileSystem),
			CompanionBinary:   granola.StatFile(paths.CompanionBinaryPath),
		},
	}
	if _, tokens, _, err := granola.ReadSupabase(paths.Supabase); err == nil {
		summary := granola.SummarizeToken(tokens, now)
		report.Token = &summary
	}
	report.Unlock.EncryptedJSONRequired = granola.EncryptedOnlyState(paths)
	report.Unlock.PostMigrationState = granola.PostMigrationState(paths)
	report.Unlock.OPFSPresent = report.Files.IndexedDB.Exists && report.Files.FileSystem.Exists
	if report.Unlock.PostMigrationState {
		report.Diagnostics = append(report.Diagnostics, Diagnostic{
			Code:     "granola_dek_keychain_migration",
			Severity: "error",
			Message:  granola.PostMigrationDiagnostic(report.GranolaApp.Version),
		})
	} else if report.Unlock.EncryptedJSONRequired {
		report.Diagnostics = append(report.Diagnostics, Diagnostic{
			Code:     "granola_encrypted_only_state",
			Severity: "warning",
			Message:  granola.EncryptedOnlyStateMessage,
		})
	}
	return report
}
