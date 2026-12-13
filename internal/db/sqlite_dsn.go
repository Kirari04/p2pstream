package db

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
)

func normalizeSQLiteDSN(databaseURL string) (string, error) {
	databaseURL = strings.TrimSpace(databaseURL)
	if databaseURL == "" {
		databaseURL = "file:p2pstream.db?mode=rwc"
	}

	if strings.HasPrefix(databaseURL, "file:") {
		prefix, rawQuery, _ := strings.Cut(databaseURL, "?")
		values, err := url.ParseQuery(rawQuery)
		if err != nil {
			return "", fmt.Errorf("invalid sqlite database URL %q: %w", databaseURL, err)
		}
		if values.Get("mode") == "" && prefix != "file::memory:" {
			values.Set("mode", "rwc")
		}
		applySQLitePragmas(values)
		return prefix + "?" + values.Encode(), nil
	}

	values := url.Values{}
	values.Set("mode", "rwc")
	applySQLitePragmas(values)
	return "file:" + databaseURL + "?" + values.Encode(), nil
}

func applySQLitePragmas(values url.Values) {
	// Keep connection-open DSN pragmas aligned with Open's runtime PRAGMA block.
	// The DSN values apply to every sqlite3 connection the pool creates.
	values.Set("_journal_mode", "WAL")
	values.Set("_synchronous", "NORMAL")
	values.Set("_busy_timeout", "10000")
	// Reserve the single SQLite writer when a write transaction begins. A
	// deferred transaction can otherwise lose a read-to-write upgrade with
	// SQLITE_BUSY without honoring the busy timeout.
	values.Set("_txlock", "immediate")
	values.Set("_secure_delete", "on")
	values.Set("_loc", "UTC")
	values.Set("_fk", "1")
	values.Set("cache", "private")
}

func sqliteFilePathFromDSN(dsn string) (string, bool) {
	if !strings.HasPrefix(dsn, "file:") {
		return "", false
	}
	prefix, rawQuery, _ := strings.Cut(dsn, "?")
	values, err := url.ParseQuery(rawQuery)
	if err == nil && strings.EqualFold(values.Get("mode"), "memory") {
		return "", false
	}
	path := strings.TrimPrefix(prefix, "file:")
	if path == "" || path == ":memory:" || strings.HasPrefix(path, ":memory:") {
		return "", false
	}
	if unescaped, err := url.PathUnescape(path); err == nil {
		path = unescaped
	}
	return filepath.Clean(path), true
}
