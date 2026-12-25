package main

import (
	"strings"
	"testing"
)

func TestMealMenuSchemaBoundsTargetsAndCascades(t *testing.T) {
	db, err := openDatabase(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO users(id,email,display_name,created_at) VALUES('owner','owner@example.test','Owner','now')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO creator_profiles(creator_id,user_id,public_name,visibility,created_at,updated_at)
		VALUES('aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','owner','Private name','private','now','now')`); err != nil {
		t.Fatal(err)
	}
	if got := readCourseAttributionForeignKeys(t, db); !containsForeignKey(got, courseAttributionForeignKey{table: "meal_menus", from: "menu_id", to: "id", onUpdate: "NO ACTION", onDelete: "CASCADE", match: "NONE"}) {
		t.Fatalf("menu attribution FK missing: %#v", got)
	}
	var recipeForeignKeys int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_list('meal_menu_entries') WHERE "table"='recipes'`).Scan(&recipeForeignKeys); err != nil || recipeForeignKeys != 0 {
		t.Fatalf("menu entries have %d recipe foreign keys, err=%v; recipe references must remain referential", recipeForeignKeys, err)
	}
	maxTitle := strings.Repeat("🥣", 160)
	if _, err := db.Exec(`INSERT INTO meal_menus(id,owner_id,title,created_at,updated_at)
		VALUES('11111111111111111111111111111111','owner',?,'now','now')`, maxTitle); err != nil {
		t.Fatalf("title at 160 Unicode characters and 640 bytes rejected: %v", err)
	}
	if _, err := db.Exec(`UPDATE meal_menus SET version=1.5 WHERE id='11111111111111111111111111111111'`); err == nil {
		t.Fatal("menu accepted a non-integer version")
	}
	if _, err := db.Exec(`UPDATE meal_menus SET note=?,creator_name=? WHERE id='11111111111111111111111111111111'`, strings.Repeat("🥣", 4000), strings.Repeat("🥣", 80)); err != nil {
		t.Fatalf("maximum menu note and creator name rejected: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO meal_menus(id,owner_id,title,created_at,updated_at)
		VALUES('22222222222222222222222222222222','owner',?,'now','now')`, strings.Repeat("🥣", 161)); err == nil {
		t.Fatal("title over character and byte bound was accepted")
	}
	if _, err := db.Exec(`INSERT INTO meal_menus(id,owner_id,title,created_at,updated_at)
		VALUES('22222222222222222222222222222222','owner',?,'now','now')`, strings.Repeat("t", 161)); err == nil {
		t.Fatal("title over character bound but under byte bound was accepted")
	}
	for _, statement := range []struct {
		name string
		sql  string
		arg  any
	}{
		{name: "blank title", sql: `INSERT INTO meal_menus(id,owner_id,title,created_at,updated_at) VALUES('22222222222222222222222222222222','owner',?,'now','now')`, arg: "  "},
		{name: "menu note", sql: `INSERT INTO meal_menus(id,owner_id,title,note,created_at,updated_at) VALUES('22222222222222222222222222222222','owner','Title',?,'now','now')`, arg: strings.Repeat("n", 16001)},
		{name: "menu note character limit", sql: `INSERT INTO meal_menus(id,owner_id,title,note,created_at,updated_at) VALUES('22222222222222222222222222222222','owner','Title',?,'now','now')`, arg: strings.Repeat("n", 4001)},
		{name: "creator name", sql: `INSERT INTO meal_menus(id,owner_id,title,creator_name,created_at,updated_at) VALUES('22222222222222222222222222222222','owner','Title',?,'now','now')`, arg: strings.Repeat("n", 321)},
		{name: "creator name character limit", sql: `INSERT INTO meal_menus(id,owner_id,title,creator_name,created_at,updated_at) VALUES('22222222222222222222222222222222','owner','Title',?,'now','now')`, arg: strings.Repeat("n", 81)},
	} {
		if _, err := db.Exec(statement.sql, statement.arg); err == nil {
			t.Errorf("invalid %s was accepted", statement.name)
		}
	}
	menuID := "11111111111111111111111111111111"
	if _, err := db.Exec(`INSERT INTO meal_menu_entries(id,menu_id,position,local_instance_id,local_recipe_id,label,note,serving_note)
		VALUES('aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',?,0,NULL,NULL,?,?,?)`, menuID, strings.Repeat("🥣", 80), strings.Repeat("🥣", 2000), strings.Repeat("🥣", 160)); err != nil {
		t.Fatalf("valid unresolved entry at field bounds rejected: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO meal_menu_entries(id,menu_id,position,local_instance_id,local_recipe_id)
		VALUES('bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',?,1,'cccccccccccccccccccccccccccccccc','dddddddddddddddddddddddddddddddd')`, menuID); err != nil {
		t.Fatalf("nonexistent recipe target was blocked by a recipe FK: %v", err)
	}
	for _, statement := range []struct {
		name string
		sql  string
		arg  any
	}{
		{name: "entry label", sql: `INSERT INTO meal_menu_entries(id,menu_id,position,label) VALUES('bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',?,1,?)`, arg: strings.Repeat("n", 321)},
		{name: "entry label character limit", sql: `INSERT INTO meal_menu_entries(id,menu_id,position,label) VALUES('bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',?,1,?)`, arg: strings.Repeat("n", 81)},
		{name: "entry note", sql: `INSERT INTO meal_menu_entries(id,menu_id,position,note) VALUES('bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',?,1,?)`, arg: strings.Repeat("n", 8001)},
		{name: "entry note character limit", sql: `INSERT INTO meal_menu_entries(id,menu_id,position,note) VALUES('bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',?,1,?)`, arg: strings.Repeat("n", 2001)},
		{name: "serving note", sql: `INSERT INTO meal_menu_entries(id,menu_id,position,serving_note) VALUES('bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',?,1,?)`, arg: strings.Repeat("n", 641)},
		{name: "serving note character limit", sql: `INSERT INTO meal_menu_entries(id,menu_id,position,serving_note) VALUES('bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',?,1,?)`, arg: strings.Repeat("n", 161)},
	} {
		if _, err := db.Exec(statement.sql, menuID, statement.arg); err == nil {
			t.Errorf("overlong %s was accepted", statement.name)
		}
	}
	for _, statement := range []string{
		`INSERT INTO meal_menu_entries(id,menu_id,position,local_instance_id,local_recipe_id) VALUES('eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee','11111111111111111111111111111111',2,'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',NULL)`,
		`INSERT INTO meal_menu_entries(id,menu_id,position,local_instance_id,local_recipe_id) VALUES('eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee','11111111111111111111111111111111',2,NULL,'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa')`,
		`INSERT INTO meal_menu_entries(id,menu_id,position,local_instance_id,local_recipe_id) VALUES('eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee','11111111111111111111111111111111',2,'bad','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa')`,
		`INSERT INTO meal_menu_entries(id,menu_id,position,local_instance_id,local_recipe_id) VALUES('eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee','11111111111111111111111111111111',64,NULL,NULL)`,
		`INSERT INTO meal_menu_entries(id,menu_id,position,local_instance_id,local_recipe_id) VALUES('eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee','11111111111111111111111111111111',2.5,NULL,NULL)`,
		`INSERT INTO meal_menu_entries(id,menu_id,position) VALUES('eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee','11111111111111111111111111111111',0)`,
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Errorf("invalid entry accepted: %s", statement)
		}
	}
	for position := 2; position < 64; position++ {
		id := fmtMenuID(position)
		if _, err := db.Exec(`INSERT INTO meal_menu_entries(id,menu_id,position,local_instance_id,local_recipe_id)
			VALUES(?,?,?,NULL,NULL)`, id, menuID, position); err != nil {
			t.Fatalf("insert entry at position %d: %v", position, err)
		}
	}
	if _, err := db.Exec(`INSERT INTO meal_menu_entries(id,menu_id,position) VALUES('ffffffffffffffffffffffffffffffff',?,0)`, menuID); err == nil {
		t.Fatal("menu accepted a 65th entry")
	}
	if _, err := db.Exec(`INSERT INTO content_attributions(id,menu_id,subject_kind,creator_id,role,provenance,created_at)
		VALUES('77777777777777777777777777777777',?,'local','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','creator','self_asserted_at_creation','now')`, menuID); err != nil {
		t.Fatalf("valid menu-local attribution rejected: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO content_attributions(id,menu_id,subject_kind,claim_source_instance_id,claim_creator_id,claim_name,role,provenance,created_at)
		VALUES('88888888888888888888888888888888',?,'external_claim','bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb','cccccccccccccccccccccccccccccccc','Creator name','creator','portable_claim','now')`, menuID); err != nil {
		t.Fatalf("valid menu external claim rejected: %v", err)
	}
	if !databaseObjectExists(t, db, "index", "content_attributions_local_menu_uq") || !databaseObjectExists(t, db, "index", "content_attributions_claim_menu_uq") {
		t.Fatal("menu attribution indexes are missing")
	}
	for _, statement := range []string{
		`INSERT INTO content_attributions(id,menu_id,subject_kind,creator_id,role,provenance,created_at) VALUES('88888888888888888888888888888887','11111111111111111111111111111111','local','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','creator','self_asserted_at_creation','duplicate-local')`,
		`INSERT INTO content_attributions(id,menu_id,subject_kind,claim_source_instance_id,claim_creator_id,role,provenance,created_at) VALUES('88888888888888888888888888888886','11111111111111111111111111111111','external_claim','bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb','cccccccccccccccccccccccccccccccc','creator','portable_claim','duplicate-claim')`,
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Errorf("duplicate menu attribution accepted: %s", statement)
		}
	}
	for _, statement := range []string{
		`INSERT INTO content_attributions(id,menu_id,recipe_id,subject_kind,creator_id,role,provenance,created_at) VALUES('99999999999999999999999999999999','11111111111111111111111111111111','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','local','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','creator','self_asserted_at_creation','bad-two-targets')`,
		`INSERT INTO content_attributions(id,menu_id,subject_kind,creator_id,role,provenance,created_at) VALUES('99999999999999999999999999999998','11111111111111111111111111111111','local','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','contributor','self_asserted_at_creation','bad-menu-role')`,
		`INSERT INTO content_attributions(id,menu_id,subject_kind,creator_id,role,provenance,created_at) VALUES('99999999999999999999999999999997','11111111111111111111111111111111','local','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','creator','local_record_creation','bad-menu-provenance')`,
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Errorf("invalid menu attribution accepted: %s", statement)
		}
	}
	if _, err := db.Exec(`DELETE FROM creator_profiles WHERE creator_id='aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'`); err == nil {
		t.Fatal("menu attribution did not preserve creator profile RESTRICT action")
	}
	if _, err := db.Exec(`DELETE FROM meal_menus WHERE id=?`, menuID); err != nil {
		t.Fatalf("delete menu: %v", err)
	}
	var remaining int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM meal_menu_entries WHERE menu_id=?) + (SELECT COUNT(*) FROM content_attributions WHERE menu_id=?)`, menuID, menuID).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("menu cascade left %d entries or attributions, err=%v", remaining, err)
	}
	for i := 0; i < 1000; i++ {
		id := fmtMenuID(1000 + i)
		if _, err := db.Exec(`INSERT INTO meal_menus(id,owner_id,title,created_at,updated_at) VALUES(?,'owner','Menu','now','now')`, id); err != nil {
			t.Fatalf("insert account menu %d: %v", i+1, err)
		}
	}
	if _, err := db.Exec(`INSERT INTO meal_menus(id,owner_id,title,created_at,updated_at) VALUES('99999999999999999999999999999996','owner','Over quota','now','now')`); err == nil {
		t.Fatal("account accepted a 1001st menu")
	}
	if _, err := db.Exec(`DELETE FROM users WHERE id='owner'`); err != nil {
		t.Fatalf("delete menu owner: %v", err)
	}
	var ownedMenus int
	if err := db.QueryRow(`SELECT COUNT(*) FROM meal_menus WHERE owner_id='owner'`).Scan(&ownedMenus); err != nil || ownedMenus != 0 {
		t.Fatalf("owner cascade left %d menus, err=%v", ownedMenus, err)
	}
}

func containsForeignKey(got []courseAttributionForeignKey, want courseAttributionForeignKey) bool {
	for _, key := range got {
		if key == want {
			return true
		}
	}
	return false
}

func fmtMenuID(n int) string {
	const digits = "0123456789abcdef"
	var result [32]byte
	for i := len(result) - 1; i >= 0; i-- {
		result[i] = digits[n&15]
		n >>= 4
	}
	return string(result[:])
}
