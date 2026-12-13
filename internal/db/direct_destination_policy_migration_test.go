package db

import (
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"

	"p2pstream/internal/db/migrations"
)

func TestDirectDestinationPolicyMigrationDownAndUp(t *testing.T) {
	database, err := Open(filepath.Join(t.TempDir(), "destinations.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	ctx := t.Context()
	if _, err := database.ExecContext(ctx, `
		INSERT INTO public_listeners (id, name, port, protocol) VALUES (1, 'http', 8080, 'http');
		INSERT INTO public_routes (id, listener_id, priority, path_prefix) VALUES (2, 1, 1, '/');
		INSERT INTO public_route_targets (route_id, position, url, destination_policy_json)
			VALUES (2, 0, 'https://origin.example.test', '{"mode":"MODE_PUBLIC_ONLY"}');
		INSERT INTO public_access_providers (name, forward_auth_url, destination_policy_json)
			VALUES ('auth', 'http://127.0.0.1/auth', '{"mode":"MODE_ALLOWLIST","allowedNetworks":["127.0.0.1/32"]}');
	`); err != nil {
		t.Fatal(err)
	}
	provider, err := goose.NewProvider(goose.DialectSQLite3, database.DB, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.DownTo(ctx, 21); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"public_route_targets", "public_access_providers"} {
		if containsString(tableColumns(t, database, table), "destination_policy_json") {
			t.Fatalf("downgrade left destination policy on %s", table)
		}
	}
	assertForeignKeyCheck(t, database)

	// A downgrade discards the policies. Reapplying must retain both
	// destinations and give them the same defaults as other schema-21 rows.
	if _, err := provider.UpTo(ctx, 22); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := database.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM public_route_targets t, public_access_providers p
		WHERE t.route_id = 2 AND t.url = 'https://origin.example.test' AND t.destination_policy_json = ''
			AND p.name = 'auth' AND p.forward_auth_url = 'http://127.0.0.1/auth' AND p.destination_policy_json = ''
	`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("restored destinations = %d, err = %v", count, err)
	}
	assertForeignKeyCheck(t, database)
}
