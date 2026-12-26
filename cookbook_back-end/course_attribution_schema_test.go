package main

import (
	"database/sql"
	"reflect"
	"sort"
	"testing"
)

func TestAttributionConstraintsAndCascades(t *testing.T) {
	db := testDatabase(t)
	if _, err := db.Exec(`
		INSERT INTO users(id,email,display_name,created_at) VALUES('owner','owner@example.test','Owner','now');
		INSERT INTO recipes(id,owner_id,creator_name,title,created_at,updated_at) VALUES
		 ('recipe-local','owner','','Recipe','now','now'),
		 ('recipe-claim','owner','','Claim recipe','now','now');
		INSERT INTO cookbooks(id,owner_id,title,created_at,updated_at) VALUES('book','owner','Book','now','now');
		INSERT INTO courses(id,owner_id,title,created_at,updated_at) VALUES('course','owner','Course','now','now');
		INSERT INTO creator_profiles(creator_id,user_id,public_name,visibility,created_at,updated_at)
		 VALUES('aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','owner','Private name','private','now','now');
		INSERT INTO content_attributions(id,recipe_id,subject_kind,creator_id,role,provenance,created_at)
		 VALUES('11111111111111111111111111111111','recipe-local','local','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','creator','self_asserted_at_creation','local-time');
		INSERT INTO content_attributions(id,recipe_id,subject_kind,claim_source_instance_id,claim_creator_id,claim_name,role,provenance,created_at)
		 VALUES('22222222222222222222222222222222','recipe-claim','external_claim','bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb','cccccccccccccccccccccccccccccccc','Claimed name','contributor','portable_claim','claim-time');
		INSERT INTO content_attributions(id,cookbook_id,subject_kind,creator_id,role,provenance,created_at)
		 VALUES('33333333333333333333333333333333','book','local','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','creator','local_record_creation','book-time');
		INSERT INTO content_attributions(id,cookbook_id,subject_kind,claim_source_instance_id,claim_creator_id,claim_name,role,provenance,created_at)
		 VALUES('66666666666666666666666666666666','book','external_claim','bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb','dddddddddddddddddddddddddddddddd','Book claim','contributor','portable_claim','book-claim-time');
	`); err != nil {
		t.Fatalf("seed rows: %v", err)
	}
	for _, index := range []string{
		"content_attributions_local_recipe_uq", "content_attributions_local_cookbook_uq", "content_attributions_claim_recipe_uq", "content_attributions_claim_cookbook_uq",
		"content_attributions_local_course_uq", "content_attributions_claim_course_uq",
	} {
		if !databaseObjectExists(t, db, "index", index) {
			t.Errorf("partial unique index %q is missing", index)
		}
	}
	assertCourseAttributionSchemaForeignKeys(t, db)

	if _, err := db.Exec(`INSERT INTO content_attributions(id,course_id,subject_kind,creator_id,role,provenance,created_at)
		VALUES('44444444444444444444444444444444','course','local','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','creator','self_asserted_at_creation','new-local')`); err != nil {
		t.Fatalf("insert local course credit: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO content_attributions(id,course_id,subject_kind,claim_source_instance_id,claim_creator_id,role,provenance,created_at)
		VALUES('55555555555555555555555555555555','course','external_claim','bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb','dddddddddddddddddddddddddddddddd','creator','portable_claim','new-external')`); err != nil {
		t.Fatalf("insert external course credit: %v", err)
	}
	for _, statement := range []string{
		`INSERT INTO content_attributions(id,course_id,recipe_id,subject_kind,claim_source_instance_id,claim_creator_id,role,provenance,created_at) VALUES('66666666666666666666666666666666','course','recipe-local','external_claim','bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb','eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee','creator','portable_claim','bad-two-targets')`,
		`INSERT INTO content_attributions(id,course_id,subject_kind,creator_id,role,provenance,created_at) VALUES('77777777777777777777777777777777','course','local','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','adapter','adapter_source','bad-course-adapter')`,
		`INSERT INTO content_attributions(id,course_id,subject_kind,claim_source_instance_id,claim_creator_id,role,provenance,created_at) VALUES('88888888888888888888888888888888','course','external_claim','bad','ffffffffffffffffffffffffffffffff','creator','portable_claim','bad-claim-id')`,
		`INSERT INTO content_attributions(id,recipe_id,subject_kind,creator_id,role,provenance,created_at) VALUES('aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','recipe-local','local','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','contributor','self_asserted_at_creation','bad-old-provenance')`,
		`INSERT INTO content_attributions(id,course_id,subject_kind,claim_source_instance_id,claim_creator_id,role,provenance,created_at) VALUES('bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb','course','external_claim','bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb','dddddddddddddddddddddddddddddddd','invalid-role','portable_claim','bad-old-role')`,
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Errorf("new attribution constraints accepted invalid row: %s", statement)
		}
	}
	for _, statement := range []string{
		`INSERT INTO content_attributions(id,course_id,subject_kind,creator_id,role,provenance,created_at) VALUES('cccccccccccccccccccccccccccccccc','course','local','aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa','creator','self_asserted_at_creation','duplicate-local')`,
		`INSERT INTO content_attributions(id,course_id,subject_kind,claim_source_instance_id,claim_creator_id,role,provenance,created_at) VALUES('dddddddddddddddddddddddddddddddd','course','external_claim','bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb','dddddddddddddddddddddddddddddddd','creator','portable_claim','duplicate-external')`,
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Errorf("course attribution uniqueness constraint accepted duplicate: %s", statement)
		}
	}
	if _, err := db.Exec(`
		INSERT INTO users(id,email,display_name,created_at) VALUES('course-credit-owner','credit@example.test','Credit Owner','now');
		INSERT INTO courses(id,owner_id,title,created_at,updated_at) VALUES('course-restrict','course-credit-owner','Restricted credit','now','now');
		INSERT INTO creator_profiles(creator_id,user_id,public_name,visibility,created_at,updated_at)
		 VALUES('eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee','course-credit-owner','Credit profile','private','now','now');
		INSERT INTO content_attributions(id,course_id,subject_kind,creator_id,role,provenance,created_at)
		 VALUES('ffffffffffffffffffffffffffffffff','course-restrict','local','eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee','creator','self_asserted_at_creation','restricted-local');
	`); err != nil {
		t.Fatalf("seed isolated local course attribution: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM creator_profiles WHERE creator_id='eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee'`); err == nil {
		t.Fatal("course attribution did not restrict creator profile deletion")
	}
	if _, err := db.Exec(`DELETE FROM courses WHERE id='course-restrict'`); err != nil {
		t.Fatalf("delete course for creator profile restriction check: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM creator_profiles WHERE creator_id='eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee'`); err != nil {
		t.Fatalf("delete unreferenced creator profile after course cascade: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM courses WHERE id='course'`); err != nil {
		t.Fatalf("delete course with attributions: %v", err)
	}
	var courseAttributions int
	if err := db.QueryRow(`SELECT COUNT(*) FROM content_attributions WHERE course_id='course'`).Scan(&courseAttributions); err != nil || courseAttributions != 0 {
		t.Fatalf("course cascade left %d attributions err=%v", courseAttributions, err)
	}
	if _, err := db.Exec(`DELETE FROM creator_profiles WHERE creator_id='aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'`); err == nil {
		t.Fatal("creator profile deletion bypassed retained RESTRICT foreign key")
	}
}

func assertCourseAttributionSchemaForeignKeys(t *testing.T, db *sql.DB) {
	t.Helper()
	want := []courseAttributionForeignKey{
		{table: "cookbooks", from: "cookbook_id", to: "id", onUpdate: "NO ACTION", onDelete: "CASCADE", match: "NONE"},
		{table: "courses", from: "course_id", to: "id", onUpdate: "NO ACTION", onDelete: "CASCADE", match: "NONE"},
		{table: "creator_profiles", from: "creator_id", to: "creator_id", onUpdate: "NO ACTION", onDelete: "RESTRICT", match: "NONE"},
		{table: "meal_menus", from: "menu_id", to: "id", onUpdate: "NO ACTION", onDelete: "CASCADE", match: "NONE"},
		{table: "recipes", from: "recipe_id", to: "id", onUpdate: "NO ACTION", onDelete: "CASCADE", match: "NONE"},
	}
	if got := readCourseAttributionForeignKeys(t, db); !reflect.DeepEqual(got, want) {
		t.Fatalf("content_attributions foreign keys=%#v, want %#v", got, want)
	}
	check, err := db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close()
	if check.Next() {
		t.Fatal("foreign_key_check found a violation")
	}
	if err := check.Err(); err != nil {
		t.Fatal(err)
	}
}

type courseAttributionForeignKey struct {
	table, from, to, onUpdate, onDelete, match string
}

func readCourseAttributionForeignKeys(t *testing.T, db *sql.DB) []courseAttributionForeignKey {
	t.Helper()
	rows, err := db.Query(`PRAGMA foreign_key_list(content_attributions)`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []courseAttributionForeignKey
	for rows.Next() {
		var id, seq int
		var table, from, to, onUpdate, onDelete, match string
		if err := rows.Scan(&id, &seq, &table, &from, &to, &onUpdate, &onDelete, &match); err != nil {
			t.Fatal(err)
		}
		got = append(got, courseAttributionForeignKey{table: table, from: from, to: to, onUpdate: onUpdate, onDelete: onDelete, match: match})
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	sort.Slice(got, func(i, j int) bool { return got[i].from < got[j].from })
	return got
}
