package db

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"p2pstream/internal/db/migrations"

	"github.com/pressly/goose/v3"
)

func TestUpgradeThroughDatabaseSymlink(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "stored data.db")
	alias := filepath.Join(dir, "current.db")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if err := runEmbeddedMigrations(raw); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Base(path), alias); err != nil {
		t.Fatal(err)
	}
	database, err := Open(alias)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.UpsertPublicWafSettings(context.Background(), "existing secret"); err != nil {
		t.Fatal(err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(alias + ".key"); !os.IsNotExist(err) {
		t.Fatal("key bound to symlink")
	}
	database, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if row, err := database.GetPublicWafSettings(context.Background()); err != nil || row.CookieSigningSecret != "existing secret" {
		t.Fatalf("reopen after upgrade: %v", err)
	}
}

func TestDatabaseSecretUpgradeAndBinding(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	raw, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if err := runEmbeddedMigrations(raw); err != nil {
		t.Fatal(err)
	}
	// v0.1.55 used schema 21, without destination policies or encryption.
	provider, err := goose.NewProvider(goose.DialectSQLite3, raw, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(t.Context(), 21); err != nil {
		t.Fatal(err)
	}
	const secret = "test-management-token-never-plaintext"
	if _, err := raw.Exec(`
        INSERT INTO public_listeners(id,name,port,protocol) VALUES (1,'legacy',8080,'http');
        INSERT INTO public_routes(id,listener_id,priority,path_prefix) VALUES (1,1,1,'/');
        INSERT INTO public_route_targets(id,route_id,position,url,upstream_basic_auth_password) VALUES (3,1,0,'https://origin.test',?);
        INSERT INTO public_route_target_upstream_headers(target_id,position,name,value,sensitive) VALUES (3,0,'X-Private',?,1);
        INSERT INTO environments(name,management_url,access_token) VALUES ('remote','https://remote.test',?);
        INSERT INTO public_tls_dns_credentials(name,provider,cloudflare_zone_id,api_token,enabled) VALUES ('legacy','cloudflare','zone',?,1);
        INSERT INTO public_waf_captcha_providers(name,provider_type,site_key,secret_key) VALUES ('captcha','turnstile','example',?);
        INSERT INTO public_waf_settings(id,cookie_signing_secret) VALUES (1,?);
        UPDATE public_geo_ip_settings SET maxmind_license_key=? WHERE id=1;
    `, secret, secret, secret, secret, secret, secret, secret); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	verify := func(database *DB) {
		t.Helper()
		target, err := database.GetPublicRouteTarget(ctx, 3)
		if err != nil || target.UpstreamBasicAuthPassword != secret || target.DestinationPolicyJson != "" {
			t.Fatalf("route target: %v", err)
		}
		headers, err := database.ListPublicRouteTargetUpstreamHeadersByTarget(ctx, 3)
		if err != nil || len(headers) != 1 || headers[0].Value != secret {
			t.Fatalf("header: %v", err)
		}
		if row, err := database.GetEnvironment(ctx, 1); err != nil || row.AccessToken != secret {
			t.Fatalf("environment: %v", err)
		}
		if row, err := database.GetPublicTlsDnsCredential(ctx, 1); err != nil || row.ApiToken != secret {
			t.Fatalf("DNS: %v", err)
		}
		if row, err := database.GetPublicWafCaptchaProvider(ctx, 1); err != nil || row.SecretKey != secret {
			t.Fatalf("captcha: %v", err)
		}
		if row, err := database.GetPublicWafSettings(ctx); err != nil || row.CookieSigningSecret != secret {
			t.Fatalf("WAF: %v", err)
		}
		if row, err := database.GetPublicGeoIpSettings(ctx); err != nil || row.MaxmindLicenseKey != secret {
			t.Fatalf("GeoIP: %v", err)
		}
	}
	verify(d)
	other, err := d.CreatePublicTlsDnsCredential(ctx, CreatePublicTlsDnsCredentialParams{Name: "second", Provider: "cloudflare", CloudflareZoneID: "zone", ApiToken: secret, Enabled: 1})
	if err != nil || other.ApiToken != secret {
		t.Fatalf("create credential: %v", err)
	}
	for _, name := range []string{path, path + ".key", path + "-wal", path + "-shm"} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Errorf("%s has mode %o", name, info.Mode().Perm())
		}
		data, err := os.ReadFile(name)
		if err != nil || bytes.Contains(data, []byte(secret)) {
			t.Fatalf("plaintext or unreadable %s: %v", name, err)
		}
	}
	tx, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec("UPDATE public_tls_dns_credentials SET api_token=(SELECT api_token FROM public_tls_dns_credentials WHERE id=1) WHERE id=?", other.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := d.WithTx(tx).GetPublicTlsDnsCredential(ctx, other.ID); err == nil {
		t.Error("ciphertext was accepted in another row")
	}
	if err := tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	verify(reopened)
	if row, err := reopened.GetPublicTlsDnsCredential(ctx, other.ID); err != nil || row.ApiToken != secret {
		t.Fatalf("reopen: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path + ".key"); err != nil {
		t.Fatal(err)
	}
	if bad, err := Open(path); err == nil {
		bad.Close()
		t.Fatal("opened encrypted database with missing key")
	}
	if _, err := os.Lstat(path + ".key"); !os.IsNotExist(err) {
		t.Fatal("generated a replacement key for an encrypted database")
	}
	if err := os.WriteFile(path+".key", make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	if bad, err := Open(path); err == nil {
		bad.Close()
		t.Fatal("opened encrypted database with wrong key")
	}
}
