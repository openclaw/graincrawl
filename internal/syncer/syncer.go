package syncer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/openclaw/graincrawl/internal/config"
	"github.com/openclaw/graincrawl/internal/encryptedjson"
	"github.com/openclaw/graincrawl/internal/granola"
	"github.com/openclaw/graincrawl/internal/granolamcp"
	"github.com/openclaw/graincrawl/internal/model"
	"github.com/openclaw/graincrawl/internal/security"
	"github.com/openclaw/graincrawl/internal/store"
)

func Run(ctx context.Context, cfg config.Config, st *store.Store, opts Options) (Result, error) {
	if opts.Source == model.SourceMCP {
		if opts.Limit != 0 || opts.SkipTranscripts || opts.SkipPanels || opts.UnlockSurface != "" {
			return Result{}, errors.New("mcp requires a full scan without limit, skip or unlock flags")
		}
		result := Result{Source: model.SourceMCP}
		started := time.Now().UTC()
		err := granolamcp.Read(ctx, func(prefix string) error {
			return store.CheckMCPAccount(ctx, st.DB(), prefix)
		}, func(rows []granolamcp.Meeting) error {
			var writeErr error
			result, writeErr = syncMCP(ctx, st, started, rows)
			return writeErr
		})
		return mcpReadResult(result, err)
	}
	sourceExplicit := opts.Source != ""
	if opts.Source == "" {
		opts.Source = model.Source(cfg.Granola.PreferredSource)
	}
	if opts.Limit == 0 {
		opts.Limit = cfg.Sync.DefaultLimit
	}
	opts.IncludeTranscripts = !opts.SkipTranscripts && (opts.IncludeTranscripts || cfg.Sync.IncludeTranscripts)
	opts.IncludePanels = !opts.SkipPanels && (opts.IncludePanels || cfg.Sync.IncludePanels)
	paths := granola.Paths(cfg.Granola.ProfilePath, cfg.Granola.AppPath)
	switch opts.Source {
	case model.SourcePrivateAPI:
		if !cfg.Granola.AllowPrivateAPI {
			return Result{}, fmt.Errorf("private-api source disabled in config")
		}
	case model.SourcePublicAPI:
		if !cfg.Granola.AllowPublicAPI {
			return Result{}, fmt.Errorf("public-api source disabled in config")
		}
		return PublicAPI(ctx, cfg, st, opts)
	case model.SourceDesktopCache:
		if !cfg.Granola.AllowDesktopCache {
			return Result{}, fmt.Errorf("desktop-cache source disabled in config")
		}
	default:
		return Result{}, fmt.Errorf("source %q is disabled or unsupported in this build", opts.Source)
	}
	if granola.PostMigrationState(paths) && granola.SourceStateEncrypted(paths, opts.Source) {
		fallback := opts.Source == model.SourcePrivateAPI && !sourceExplicit &&
			cfg.Granola.AllowDesktopCache && granola.PlaintextSourceStateUsable(paths, model.SourceDesktopCache)
		if !fallback {
			result := Result{Source: opts.Source, Message: granola.PostMigrationStateMessage}
			return result, fmt.Errorf("%s source is blocked: %s", opts.Source, granola.PostMigrationStateMessage)
		}
		opts.Source = model.SourceDesktopCache
	}
	decrypt, err := encryptedJSONDecryptor(cfg, opts)
	if err != nil {
		return Result{}, err
	}
	switch opts.Source {
	case model.SourcePrivateAPI:
		encryptedSupabase := granola.EncryptedSupabaseState(paths)
		if encryptedSupabase && decrypt == nil && !sourceExplicit && cfg.Granola.AllowDesktopCache {
			opts.Source = model.SourceDesktopCache
			return runDesktopCache(ctx, cfg, st, opts, decrypt)
		}
		if encryptedSupabase {
			if decrypt == nil {
				return Result{Source: model.SourcePrivateAPI, Message: granola.EncryptedOnlyStateMessage}, fmt.Errorf("private-api source requires plaintext supabase.json: %s", granola.EncryptedOnlyStateMessage)
			}
			names := []string{encryptedjson.SupabaseFile}
			encryptedCacheFallback := !sourceExplicit && cfg.Granola.AllowDesktopCache && granola.EncryptedCacheState(paths)
			if encryptedCacheFallback {
				names = append(names, encryptedjson.CacheFile)
			}
			files, err := decrypt(ctx, paths.Root, names...)
			if err != nil {
				return Result{Source: model.SourcePrivateAPI}, err
			}
			defer encryptedjson.Clear(files)
			raw, ok := files[encryptedjson.SupabaseFile]
			if !ok {
				return Result{Source: model.SourcePrivateAPI}, fmt.Errorf("encrypted storage decryptor omitted %s", encryptedjson.SupabaseFile)
			}
			result, err := privateAPIFromEncryptedSupabase(ctx, cfg, st, opts, raw)
			if err != nil && !sourceExplicit && cfg.Granola.AllowDesktopCache && privateAPIAuthUnavailable(err) {
				opts.Source = model.SourceDesktopCache
				if encryptedCacheFallback {
					cache, ok := files[encryptedjson.CacheFile]
					if !ok {
						return Result{Source: model.SourceEncryptedJSON}, fmt.Errorf("encrypted storage decryptor omitted %s", encryptedjson.CacheFile)
					}
					return encryptedDesktopCache(ctx, st, opts, cache)
				}
				return runDesktopCache(ctx, cfg, st, opts, nil)
			}
			return result, err
		}
		result, err := PrivateAPI(ctx, cfg, st, opts)
		if err != nil && !sourceExplicit && cfg.Granola.AllowDesktopCache && privateAPIAuthUnavailable(err) {
			opts.Source = model.SourceDesktopCache
			return runDesktopCache(ctx, cfg, st, opts, decrypt)
		}
		return result, err
	case model.SourceDesktopCache:
		return runDesktopCache(ctx, cfg, st, opts, decrypt)
	}
	return Result{}, fmt.Errorf("source %q is disabled or unsupported in this build", opts.Source)
}

func mcpReadResult(result Result, err error) (Result, error) {
	if _, ok := err.(granolamcp.CommittedWarning); ok || err == granolamcp.ErrCleanup {
		result.Message += "; " + err.Error()
		return result, nil
	}
	return result, err
}

func runDesktopCache(ctx context.Context, cfg config.Config, st *store.Store, opts Options, decrypt encryptedjson.DecryptFunc) (Result, error) {
	if !cfg.Granola.AllowDesktopCache {
		return Result{}, fmt.Errorf("desktop-cache source disabled in config")
	}
	paths := granola.Paths(cfg.Granola.ProfilePath, cfg.Granola.AppPath)
	if granola.EncryptedCacheState(paths) {
		if decrypt == nil {
			return DesktopCache(ctx, cfg, st, opts)
		}
		files, err := decrypt(ctx, paths.Root, encryptedjson.CacheFile)
		if err != nil {
			return Result{Source: model.SourceEncryptedJSON}, err
		}
		defer encryptedjson.Clear(files)
		raw, ok := files[encryptedjson.CacheFile]
		if !ok {
			return Result{Source: model.SourceEncryptedJSON}, fmt.Errorf("encrypted storage decryptor omitted %s", encryptedjson.CacheFile)
		}
		return encryptedDesktopCache(ctx, st, opts, raw)
	}
	return DesktopCache(ctx, cfg, st, opts)
}

func encryptedJSONDecryptor(cfg config.Config, opts Options) (encryptedjson.DecryptFunc, error) {
	if opts.UnlockSurface == "" {
		return nil, nil
	}
	if opts.UnlockSurface != "encrypted-json" {
		return nil, fmt.Errorf("unsupported unlock surface %q", opts.UnlockSurface)
	}
	if !cfg.Granola.AllowEncryptedJSON {
		return nil, fmt.Errorf("encrypted-json source disabled in config")
	}
	if !security.PromptAllowed(cfg.Security.KeychainPromptMode) {
		return nil, fmt.Errorf("keychain prompt mode %q blocks encrypted-json unlock", cfg.Security.KeychainPromptMode)
	}
	if opts.DecryptEncryptedJSON != nil {
		return opts.DecryptEncryptedJSON, nil
	}
	return encryptedjson.Decrypt, nil
}

func privateAPIAuthUnavailable(err error) bool {
	return errors.Is(err, ErrPrivateAPITokenNotFound) || errors.Is(err, ErrPrivateAPITokenExpired)
}
