package granolamcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const maxProgressBytes = 64 << 20
const progressLifetime = 7 * 24 * time.Hour

var errProgress = errors.New("Granola MCP checkpoint invalid or inaccessible; check permissions or move the damaged checkpoint aside in granola-mcp-progress in your user cache and retry; unfinished summaries may not be recovered")

var errProgressWrite = errors.New("could not write Granola MCP progress in granola-mcp-progress in your user cache; check disk space and permissions, then retry")

type savedProgress struct {
	Scope  string
	Rows   map[string]Meeting
	Digest string
}

func validDigest(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

func progressPath(scope string, create bool) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil || !filepath.IsAbs(cache) || !validDigest(scope) {
		return "", errProgress
	}
	dir := filepath.Join(cache, "granola-mcp-progress")
	if create {
		if err := os.MkdirAll(dir, 0700); err != nil {
			return "", errProgress
		}
	}
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) && !create {
		return "", nil
	}
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return "", errProgress
	}
	return filepath.Join(dir, scope+".json"), nil
}

func progressDigest(scope string, rows map[string]Meeting) (string, error) {
	if len(rows) == 0 {
		return "", errProgress
	}
	for id, m := range rows {
		parts := strings.Split(id, ":")
		if id != m.ID || len(parts) != 3 || parts[0] != "mcp" || !validDigest(parts[1]) || !validDigest(parts[2]) {
			return "", errProgress
		}
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		return "", errProgress
	}
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte(scope), raw...))), nil
}

func loadProgress(scope string) (map[string]Meeting, error) {
	empty := make(map[string]Meeting)
	path, err := progressPath(scope, false)
	if err != nil || path == "" {
		return empty, err
	}
	rows, err := loadActive(path, scope)
	if err != nil {
		return nil, errProgress
	}
	if expireUnlisted(filepath.Dir(path), scope) != nil {
		return rows, errRecoveryCleanup
	}
	return rows, nil
}

func loadActive(path, scope string) (map[string]Meeting, error) {
	empty := make(map[string]Meeting)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return empty, nil
	}
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > maxProgressBytes {
		return nil, errProgress
	}
	if time.Since(info.ModTime()) >= progressLifetime {
		return empty, nil
	}
	return readProgress(path, scope, info)
}

func readProgress(path, scope string, info os.FileInfo) (map[string]Meeting, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errProgress
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, errProgress
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxProgressBytes+1))
	var p savedProgress
	if err != nil || int64(len(raw)) != info.Size() || json.Unmarshal(raw, &p) != nil || p.Scope != scope {
		return nil, errProgress
	}
	digest, err := progressDigest(scope, p.Rows)
	if err != nil || digest != p.Digest {
		return nil, errProgress
	}
	if filepath.Base(path) != scope+".json" {
		canonical, err := json.Marshal(p)
		if err != nil || filepath.Base(path) != "unlisted-"+digest+".json" || !bytes.Equal(raw, canonical) {
			return nil, errProgress
		}
	}
	return p.Rows, nil
}

func expireUnlisted(dir, scope string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return errProgress
	}
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasPrefix(name, "unlisted-") || !strings.HasSuffix(name, ".json") ||
			!validDigest(strings.TrimSuffix(strings.TrimPrefix(name, "unlisted-"), ".json")) {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 ||
			info.Size() > maxProgressBytes || time.Since(info.ModTime()) < progressLifetime {
			continue
		}
		path := filepath.Join(dir, name)
		if _, err := readProgress(path, scope, info); err != nil {
			continue
		}
		current, err := os.Lstat(path)
		if err != nil || !os.SameFile(info, current) || !current.ModTime().Equal(info.ModTime()) || os.Remove(path) != nil {
			return errProgress
		}
	}
	return nil
}

func saveProgress(scope string, rows map[string]Meeting) error {
	if len(rows) == 0 {
		return clearProgress(scope)
	}
	return writeProgress(scope, rows, false)
}

func saveUnlisted(scope string, rows map[string]Meeting) error {
	return writeProgress(scope, rows, true)
}

func writeProgress(scope string, rows map[string]Meeting, unlisted bool) error {
	path, err := progressPath(scope, true)
	if err != nil {
		return err
	}
	digest, err := progressDigest(scope, rows)
	if err != nil {
		return err
	}
	if unlisted {
		path = filepath.Join(filepath.Dir(path), "unlisted-"+digest+".json")
	}
	raw, err := json.Marshal(savedProgress{scope, rows, digest})
	if err != nil || len(raw) > maxProgressBytes {
		return errProgress
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".batch-*")
	if err != nil {
		return errProgress
	}
	defer os.Remove(f.Name())
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errProgress
	}
	if os.Rename(f.Name(), path) != nil {
		return errProgress
	}
	return nil
}

func clearProgress(scope string) error {
	path, err := progressPath(scope, false)
	if err != nil || path == "" {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return errProgress
	}
	return nil
}
