package db

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/rs/zerolog/log"
)

// SQLite resolves database symlinks before picking its WAL and SHM paths.
// Use the same physical path for permissions and the encryption key.
func resolveSQLiteFile(dsn string) (string, error) {
	path, ok := sqliteFilePathFromDSN(dsn)
	if !ok {
		return dsn, nil
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return dsn, nil
	}
	if err != nil {
		return "", err
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return dsn, nil
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return "", err
	}
	target, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if !target.Mode().IsRegular() || target.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return "", fmt.Errorf("unsafe SQLite link target %q", resolved)
	}
	_, query, _ := strings.Cut(dsn, "?")
	return "file:" + (&url.URL{Path: resolved}).EscapedPath() + "?" + query, nil
}

func ensureSQLiteDir(dsn string) error {
	path, ok := sqliteFilePathFromDSN(dsn)
	if !ok {
		return nil
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return err
	}
	// A custom URL may name a shared directory. Never chmod its parent.
	if info.Mode().Perm()&0077 != 0 {
		log.Warn().Str("directory", dir).Msg("Use a private 0700 directory for SQLite and its key")
	}
	if info.Mode().Perm()&0002 != 0 && info.Mode()&os.ModeSticky == 0 {
		return fmt.Errorf("SQLite directory %q is writable by other users", dir)
	}
	if err := hardenSQLiteFiles(dsn); err != nil {
		return err
	}
	if strings.Contains(dsn, "mode=rwc") {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if errors.Is(err, os.ErrExist) {
			return nil
		}
		if err != nil {
			return err
		}
		return f.Close()
	}
	return nil
}

func hardenSQLiteFiles(dsn string) error {
	path, ok := sqliteFilePathFromDSN(dsn)
	if !ok {
		return nil
	}
	for _, candidate := range []string{path, path + "-wal", path + "-shm"} {
		if info, err := os.Lstat(candidate); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("failed to stat sqlite file %q: %w", candidate, err)
		} else if !info.Mode().IsRegular() {
			return fmt.Errorf("unsafe SQLite file %q", candidate)
		}
		if err := os.Chmod(candidate, 0600); err != nil {
			return fmt.Errorf("failed to secure sqlite file %q: %w", candidate, err)
		}
	}
	return nil
}
