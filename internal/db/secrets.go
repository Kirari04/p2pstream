package db

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/mattn/go-sqlite3"
)

const secretFormat = 0x50325031

// Each pool owns its key. Registering a process-wide driver per database
// would retain keys long after closing the pool.
type sqliteConnector struct {
	dsn    string
	driver *sqlite3.SQLiteDriver
}

func (c sqliteConnector) Connect(context.Context) (driver.Conn, error) { return c.driver.Open(c.dsn) }
func (c sqliteConnector) Driver() driver.Driver                        { return c.driver }

type secretCodec struct {
	aead   cipher.AEAD
	prefix string
}

func openSecretCodec(dsn string) (secretCodec, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return secretCodec{}, err
	}
	if path, ok := sqliteFilePathFromDSN(dsn); ok {
		name := path + ".key"
		// Publish a complete key without replacing a concurrent opener's key.
		if _, err := os.Lstat(name); errors.Is(err, os.ErrNotExist) {
			// Consult SQLite so the check also sees an uncheckpointed WAL.
			probe, err := sql.Open("sqlite3", dsn)
			if err != nil {
				return secretCodec{}, err
			}
			var version int
			err = probe.QueryRow("PRAGMA application_id").Scan(&version)
			if err = errors.Join(err, probe.Close()); err != nil {
				return secretCodec{}, err
			}
			if version != 0 {
				return secretCodec{}, fmt.Errorf("missing database key, restore %s", name)
			}
			f, err := os.CreateTemp(filepath.Dir(name), ".db-key-*")
			if err != nil {
				return secretCodec{}, err
			}
			defer os.Remove(f.Name())
			_, err = f.Write(key)
			if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
				return secretCodec{}, err
			}
			if err = os.Link(f.Name(), name); err != nil && !errors.Is(err, os.ErrExist) {
				return secretCodec{}, err
			}
			dir, err := os.Open(filepath.Dir(name))
			if err != nil {
				return secretCodec{}, err
			}
			if err := errors.Join(dir.Sync(), dir.Close()); err != nil {
				return secretCodec{}, err
			}
		}
		return loadSecretCodec(name)
	}
	return newSecretCodec(key)
}

func loadSecretCodec(name string) (secretCodec, error) {
	info, err := os.Lstat(name)
	if err != nil {
		return secretCodec{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() != 32 || (os.Geteuid() != 0 && info.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid())) {
		return secretCodec{}, fmt.Errorf("unsafe database key file %s (expected private 32-byte file)", name)
	}
	key, err := os.ReadFile(name)
	if err != nil {
		return secretCodec{}, err
	}
	return newSecretCodec(key)
}

func newSecretCodec(key []byte) (secretCodec, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return secretCodec{}, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	id := sha256.Sum256(key)
	return secretCodec{aead: aead, prefix: fmt.Sprintf("p2ps:v1:%x:", id[:8])}, err
}

func (c secretCodec) seal(scope string, id int64, value string) string {
	if value == "" {
		return ""
	}
	aad := fmt.Appendf(nil, "%s%s:%d", c.prefix, scope, id)
	return c.prefix + base64.RawStdEncoding.EncodeToString(c.aead.Seal(nil, nil, []byte(value), aad))
}
func (c secretCodec) open(scope string, id int64, value string) (string, error) {
	if value == "" {
		return "", nil
	}
	encoded, ok := strings.CutPrefix(value, c.prefix)
	if !ok {
		return "", errors.New("database secret key or format mismatch")
	}
	data, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return "", err
	}
	plain, err := c.aead.Open(nil, nil, data, fmt.Appendf(nil, "%s%s:%d", c.prefix, scope, id))
	return string(plain), err
}
func (c secretCodec) connect(conn *sqlite3.SQLiteConn) error {
	if err := conn.RegisterFunc("secret_seal", c.seal, false); err != nil {
		return err
	}
	return conn.RegisterFunc("secret_open", c.open, true)
}

var secretScopes = []string{
	"environments.access_token",
	"public_route_targets.upstream_basic_auth_password",
	"public_route_target_upstream_headers.value",
	"public_tls_dns_credentials.api_token",
	"public_waf_captcha_providers.secret_key",
	"public_waf_settings.cookie_signing_secret",
	"public_geo_ip_settings.maxmind_license_key",
}

// VerifyStoredSecrets authenticates saved credentials on a read-only snapshot.
// Legacy databases have no encryption marker and need no key until first startup.
func VerifyStoredSecrets(tx *sql.Tx, path string) error {
	var version int
	if err := tx.QueryRow("PRAGMA application_id").Scan(&version); err != nil {
		return err
	}
	if version == 0 {
		// Plaintext databases may predate the key. If present, startup
		// will reuse it for migration and requires a valid private key.
		_, err := loadSecretCodec(path + ".key")
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if version != secretFormat {
		return errors.New("unsupported database application ID")
	}
	codec, err := loadSecretCodec(path + ".key")
	if err != nil {
		return err
	}
	for _, scope := range secretScopes {
		table, column, _ := strings.Cut(scope, ".")
		rows, err := tx.Query(fmt.Sprintf("SELECT id,%s FROM %s WHERE %s<>''", column, table, column))
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var value string
			if err := rows.Scan(&id, &value); err != nil {
				rows.Close()
				return err
			}
			if _, err := codec.open(scope, id, value); err != nil {
				rows.Close()
				return fmt.Errorf("verify %s (restore the matching database key): %w", scope, err)
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}

// Mark the data format in the SQLite header in the same transaction. Never
// silently re-encrypt an unreadable ciphertext as a legacy plaintext.
func initializeSecrets(database *sql.DB) error {
	tx, err := database.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRow("PRAGMA application_id").Scan(&version); err != nil {
		return err
	}
	if version != 0 && version != secretFormat {
		return errors.New("unsupported database application ID")
	}
	for _, scope := range secretScopes {
		table, column, _ := strings.Cut(scope, ".")
		if version == 0 {
			if _, err := tx.Exec(fmt.Sprintf("UPDATE %s SET %s=secret_seal(?,id,%s) WHERE %s<>''", table, column, column, column), scope); err != nil {
				return err
			}
		} else {
			var count int64
			if err := tx.QueryRow(fmt.Sprintf("SELECT count(secret_open(?,id,%s)) FROM %s WHERE %s<>''", column, table, column), scope).Scan(&count); err != nil {
				return fmt.Errorf("verify %s (restore the matching database key): %w", scope, err)
			}
		}
	}
	if version == 0 {
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA application_id=%d", secretFormat)); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if version == 0 {
		if _, err := database.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
			return err
		}
	}
	return nil
}
