package main

import (
	"context"
	"database/sql"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDatabaseCreatesPrivateInstanceAndConstraints(t *testing.T) {
	db, err := openDatabase(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	var public, courses int
	var registration string
	if err := db.QueryRowContext(context.Background(), `SELECT public_instance, courses_enabled, registration_policy FROM instance_settings WHERE id = 1`).Scan(&public, &courses, &registration); err != nil {
		t.Fatal(err)
	}
	if public != 0 || courses != 0 {
		t.Fatalf("unsafe defaults: public=%d courses=%d", public, courses)
	}
	if registration != "invite_only" {
		t.Fatalf("registration default = %q, want invite_only", registration)
	}
	var preset, siteName, palette string
	var revisions, audit int
	if err := db.QueryRow(`SELECT anonymous_home_preset,site_name,palette,revision_retention_days,audit_retention_days FROM instance_settings WHERE id=1`).Scan(&preset, &siteName, &palette, &revisions, &audit); err != nil || preset != defaultAnonymousHomePreset || siteName != defaultSiteName || palette != defaultPalette || revisions != 365 || audit != 365 {
		t.Fatalf("defaults preset=%q name=%q palette=%q revisions=%d audit=%d err=%v", preset, siteName, palette, revisions, audit, err)
	}
	for _, update := range []string{`palette='unknown'`, `anonymous_home_preset='publication_first'`} {
		if _, err := db.Exec(`UPDATE instance_settings SET ` + update + ` WHERE id=1`); err == nil {
			t.Errorf("database accepted an unsupported setting: %s", update)
		}
	}
	if _, err := db.Exec(`INSERT INTO cookbooks (id, owner_id, title, visibility, created_at, updated_at) VALUES ('book', 'missing-user', 'title', 'private', 'now', 'now')`); err == nil {
		t.Fatal("expected foreign key constraint to reject unknown owner")
	}
}

const testRecipeID = "0123456789abcdef0123456789abcdef"

func databaseObjectExists(t *testing.T, db *sql.DB, objectType, name string) bool {
	t.Helper()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type=? AND name=?`, objectType, name).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count == 1
}

func TestDatabaseKeepsItsContentsWhenReopened(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cookbook.db")
	db, err := openDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE instance_settings SET site_name='Crème Kitchen' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	var identity, reopenedIdentity, siteName string
	if err := db.QueryRow(`SELECT instance_id FROM library_instance_identity`).Scan(&identity); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = openDatabase(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.QueryRow(`SELECT site_name FROM instance_settings`).Scan(&siteName); err != nil || siteName != "Crème Kitchen" {
		t.Fatalf("site name after reopening=%q err=%v", siteName, err)
	}
	if err := db.QueryRow(`SELECT instance_id FROM library_instance_identity`).Scan(&reopenedIdentity); err != nil || reopenedIdentity != identity {
		t.Fatalf("site identity changed from %q to %q, err=%v", identity, reopenedIdentity, err)
	}
}

func TestDatabaseMadeByAnotherVersionIsRefusedAndLeftAlone(t *testing.T) {
	for name, change := range map[string]string{
		"missing table":    `DROP TABLE meal_menu_entries`,
		"extra column":     `ALTER TABLE recipes ADD COLUMN from_another_version TEXT`,
		"missing index":    `DROP INDEX recipe_bookmarks_identity_uq`,
		"unexpected table": `CREATE TABLE schema_migrations(version INTEGER)`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "cookbook.db")
			db, err := openDatabase(path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(change); err != nil {
				t.Fatal(err)
			}
			before, err := readSchema(context.Background(), db)
			if err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if reopened, err := openDatabase(path); err == nil {
				_ = reopened.Close()
				t.Fatal("opened a database with a different schema")
			} else if !strings.Contains(err.Error(), "made by a different version of Cookbook") {
				t.Fatalf("refusal=%v", err)
			}
			raw, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			after, err := readSchema(context.Background(), raw)
			if err != nil || !reflect.DeepEqual(before, after) {
				t.Fatalf("the refused database was changed, err=%v", err)
			}
		})
	}
}

func TestSiteOriginCanonicalization(t *testing.T) {
	tests := []struct {
		input string
		want  string
		valid bool
	}{
		{input: "https://Cookbook.Example.org:443/", want: "https://cookbook.example.org", valid: true},
		{input: "https://cookbook.example/path", valid: false},
		{input: "https://cookbook.example.org?", valid: false},
		{input: "https://cookbook.example.org#", valid: false},
		{input: "https://user@cookbook.example", valid: false},
		{input: "http://cookbook.example", valid: false},
		{input: "https://localhost", valid: false},
		{input: "https://host.local", valid: false},
		{input: "https://127.0.0.1", valid: false},
		{input: "https://cookbook.example:8443", valid: false},
		{input: "https://-invalid.example", valid: false},
	}
	for _, test := range tests {
		got, err := canonicalSiteOrigin(test.input)
		if (err == nil) != test.valid || got != test.want {
			t.Errorf("canonicalSiteOrigin(%q) = %q, %v; want %q valid=%v", test.input, got, err, test.want, test.valid)
		}
	}
}

func TestAccessPolicyDefaults(t *testing.T) {
	publicBook := access{instancePublic: true, visibility: visibilityPublic, ownerID: "owner"}
	privateBook := access{instancePublic: true, visibility: visibilityPrivate, ownerID: "owner"}
	if !canReadResource("", publicBook) || canReadResource("", privateBook) {
		t.Fatal("anonymous visibility policy is incorrect")
	}
	if canEditResource("", publicBook) || !canEditResource("editor", access{ownerID: "owner", memberRole: roleEditor}) {
		t.Fatal("edit authorization policy is incorrect")
	}
	if canReadResource("", access{instancePublic: true, visibility: visibilityPublic}) == false {
		t.Fatal("public anonymous read should be allowed when explicitly published")
	}
}

func TestTrashRetentionPurgesExpiredRecipesAndCanBeDisabled(t *testing.T) {
	db := testDatabase(t)
	if _, err := db.Exec(`INSERT INTO users(id,email,display_name,created_at) VALUES('owner','owner@example.test','Owner','now'); INSERT INTO recipes(id,owner_id,creator_name,title,deleted_at,created_at,updated_at) VALUES('expired','owner','Owner','Expired',?,'now','now'),('recent','owner','Owner','Recent',?,'now','now'),('active','owner','Owner','Active',NULL,'now','now')`, time.Now().UTC().AddDate(0, 0, -60).Format(time.RFC3339Nano), time.Now().UTC().AddDate(0, 0, -10).Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO cookbooks(id,owner_id,title,created_at,updated_at) VALUES('book','owner','Collection','now','now'); INSERT INTO cookbook_recipes(cookbook_id,recipe_id,added_by,created_at) VALUES('book','expired','owner','now'); INSERT INTO recipe_revisions(id,recipe_id,version,editor_id,title,description,ingredients_json,steps_json,visibility,created_at) VALUES('revision','expired',1,'owner','Expired','','[]','[]','private','now')`); err != nil {
		t.Fatal(err)
	}
	if err := purgeExpiredTrash(db, 30); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM recipes`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("recipes after retention cleanup=%d err=%v", count, err)
	}
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM recipe_revisions WHERE recipe_id='expired')+(SELECT COUNT(*) FROM cookbook_recipes WHERE recipe_id='expired')`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("retention left expired recipe references count=%d err=%v", count, err)
	}
	if _, err := db.Exec(`INSERT INTO recipes(id,owner_id,creator_name,title,deleted_at,created_at,updated_at) VALUES('retained','owner','Owner','Retained',?,'now','now')`, time.Now().UTC().AddDate(0, 0, -100).Format(time.RFC3339Nano)); err != nil {
		t.Fatal(err)
	}
	if err := purgeExpiredTrash(db, 0); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM recipes WHERE id='retained'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("disabled retention removed recipe count=%d err=%v", count, err)
	}
}
