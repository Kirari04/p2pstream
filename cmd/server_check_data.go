package cmd

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"p2pstream/internal/agentupdateauthority"
	"p2pstream/internal/db"
	"p2pstream/internal/server"
)

// The updater runs this in a networkless helper with a read-only data mount.
// Never open a recovery point through db.Open: that would initialize or migrate it.
func init() {
	var diagnose, withTLS bool
	check := &cobra.Command{Use: "server-check-data", Hidden: true, Args: cobra.NoArgs, RunE: func(cmd *cobra.Command, args []string) error {
		id, err := checkServerData("/data/p2pstream.db")
		failure := "invalid"
		if err == nil && withTLS {
			var trust string
			trust, err = server.ManagementTLSIdentity("/data")
			failure = "invalid-tls"
			id += ":" + trust
		}
		if err != nil {
			if diagnose {
				// Separate a completed validation failure from a failed Docker exec.
				fmt.Fprintln(cmd.ErrOrStderr(), err)
				fmt.Fprintln(cmd.OutOrStdout(), failure)
				return nil
			}
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), id)
		return nil
	}}
	check.Flags().BoolVar(&diagnose, "diagnose", false, "Report invalid data separately from a failed check")
	check.Flags().BoolVar(&withTLS, "with-tls", false, "Verify management credentials and include the TLS trust fingerprint")
	rootCmd.AddCommand(check)
}

func checkServerData(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return "", errors.New("missing or empty server database")
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_query_only=1"}
	// A cleanly closed WAL database has no shared memory file. SQLite
	// must not try to create one, nor ignore an outstanding WAL.
	if _, err = os.Stat(path + "-wal"); os.IsNotExist(err) {
		u.RawQuery += "&immutable=1"
	} else if err != nil {
		return "", err
	}
	database, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return "", err
	}
	defer database.Close()
	tx, err := database.Begin()
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var result string
	if err = tx.QueryRow("PRAGMA quick_check").Scan(&result); err != nil || result != "ok" {
		return "", errors.New("server database failed SQLite integrity check")
	}
	if err := db.VerifyStoredSecrets(tx, path); err != nil {
		return "", fmt.Errorf("cannot verify encrypted database credentials: %w", err)
	}
	if err := checkStoredAuthority(tx, filepath.Join(filepath.Dir(path), "agent-update-management-authority.json")); err != nil {
		return "", fmt.Errorf("cannot verify agent update credentials: %w", err)
	}
	// Use stable application records that survive startup and migrations.
	// Only the digest crosses the process boundary.
	hash := sha256.New()
	for index, q := range []string{
		"SELECT CAST(tstamp AS TEXT) FROM goose_db_version WHERE version_id=1 AND is_applied=1 ORDER BY id LIMIT 1",
		"SELECT key_id FROM agent_update_management_authority ORDER BY id",
		"SELECT printf('%d:%s',id,username) FROM users ORDER BY id",
		"SELECT public_id FROM agents ORDER BY id",
	} {
		rows, err := tx.Query(q)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(hash, "|%d|", index)
		n := 0
		for rows.Next() {
			var value string
			if err = rows.Scan(&value); err != nil {
				rows.Close()
				return "", err
			}
			fmt.Fprintf(hash, "%d:%s", len(value), value)
			n++
		}
		if err = rows.Err(); err != nil {
			return "", err
		}
		if index == 0 && n == 0 {
			return "", errors.New("missing server migration history")
		}
	}
	return fmt.Sprintf("%x", hash.Sum(nil)), nil
}

// Reuse the server's read-only key loader. Never create or adopt a key during
// verification. A database without managed updates can have no authority.
func checkStoredAuthority(tx *sql.Tx, path string) error {
	var expected agentupdateauthority.Identity
	err := tx.QueryRow("SELECT key_id, public_key, epoch FROM agent_update_management_authority WHERE id=1").
		Scan(&expected.KeyID, &expected.PublicKey, &expected.Epoch)
	if errors.Is(err, sql.ErrNoRows) {
		var managed bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM agent_updater_identities)
			OR EXISTS(SELECT 1 FROM agent_updater_enrollment_tokens)
			OR EXISTS(SELECT 1 FROM agent_update_campaigns)
			OR EXISTS(SELECT 1 FROM agent_update_assignments)`).Scan(&managed); err != nil {
			return err
		}
		if _, err := os.Lstat(path); !managed && os.IsNotExist(err) {
			return nil
		}
		return errors.New("missing pinned management authority")
	}
	if err != nil {
		return err
	}
	_, err = agentupdateauthority.Load(path, expected)
	return err
}
