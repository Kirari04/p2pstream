package cmd

import (
	"os"
	"path/filepath"
	"testing"

	"p2pstream/internal/agentupdateauthority"
	"p2pstream/internal/db"
)

func TestCheckServerData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p2pstream.db")
	if _, err := checkServerData(path); err == nil {
		t.Fatal("accepted missing database")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("checker created database")
	}
	database, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	before, err := checkServerData(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = database.Exec("INSERT INTO users(username,password_hash,role) VALUES('admin','hash','admin')"); err != nil {
		t.Fatal(err)
	}
	live, err := checkServerData(path)
	if err != nil || len(live) != 64 || live == before {
		t.Fatal("missing WAL change", live, err)
	}
	if err = database.Close(); err != nil {
		t.Fatal(err)
	}
	if closed, err := checkServerData(path); err != nil || closed != live {
		t.Fatal("identity changed after checkpoint", closed, err)
	}
	for _, data := range []string{"", "corrupt"} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := checkServerData(path); err == nil {
			t.Fatal("accepted invalid database")
		}
	}
}

func TestCheckServerDataRequiresPinnedKey(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "p2pstream.db")
	key := filepath.Join(dir, "agent-update-management-authority.json")
	db, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	authority, err := agentupdateauthority.Generate(key, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := checkServerData(path); err == nil {
		t.Fatal("accepted unpinned key")
	}
	id := authority.Identity()
	if _, err = db.Exec("INSERT INTO agent_update_management_authority(id,key_id,public_key,epoch) VALUES(1,?,?,?)", id.KeyID, []byte(id.PublicKey), id.Epoch); err != nil {
		t.Fatal(err)
	}
	if _, err = checkServerData(path); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(key); err != nil {
		t.Fatal(err)
	}
	if _, err = checkServerData(path); err == nil {
		t.Fatal("accepted missing key")
	}
	if _, err = agentupdateauthority.Generate(key, 1); err != nil {
		t.Fatal(err)
	}
	if _, err = checkServerData(path); err == nil {
		t.Fatal("accepted replacement key")
	}
}

func TestCheckServerDataVerifiesDatabaseKeyReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p2pstream.db")
	database, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`INSERT INTO environments(id,name,management_url,access_token)
		VALUES(1,'remote','https://remote.test',secret_seal('environments.access_token',1,'fixture'))`); err != nil {
		t.Fatal(err)
	}
	if _, err := checkServerData(path); err != nil {
		t.Fatal(err)
	}
	key := path + ".key"
	if err := os.Rename(key, key+".saved"); err != nil {
		t.Fatal(err)
	}
	if _, err := checkServerData(path); err == nil {
		t.Fatal("accepted encrypted credentials without a key")
	}
	if _, err := os.Stat(key); !os.IsNotExist(err) {
		t.Fatal("verification generated a replacement key")
	}
	if err := os.WriteFile(key, make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := checkServerData(path); err == nil {
		t.Fatal("accepted a different key")
	}
	if err := os.Rename(key+".saved", key); err != nil {
		t.Fatal(err)
	}
	if _, err := checkServerData(path); err != nil {
		t.Fatal(err)
	}
}

func TestCheckServerDataAcceptsLegacyDatabaseWithoutKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p2pstream.db")
	database, err := db.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec("PRAGMA application_id=0"); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path + ".key"); err != nil {
		t.Fatal(err)
	}
	if _, err := checkServerData(path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path + ".key"); !os.IsNotExist(err) {
		t.Fatal("preflight modified the legacy database directory")
	}
	if err := os.WriteFile(path+".key", nil, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := checkServerData(path); err == nil {
		t.Fatal("accepted unusable legacy database key")
	}
	if err := os.WriteFile(path+".key", make([]byte, 32), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := checkServerData(path); err != nil {
		t.Fatal(err)
	}
}
