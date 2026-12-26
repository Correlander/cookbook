package main

import (
	"database/sql"
	"net/http"
	"testing"
)

func TestRecipeUpdateTransactionRollsBackOnRevisionFailure(t *testing.T) {
	db, handler, cookie := recipeMutationHandlerFixture(t)
	if _, err := db.Exec(`CREATE TRIGGER reject_recipe_revision BEFORE INSERT ON recipe_revisions BEGIN SELECT RAISE(ABORT, 'revision rejected'); END`); err != nil {
		t.Fatal(err)
	}

	response := callAPI(handler, http.MethodPut, "/api/recipes/"+testRecipeID, map[string]any{
		"title": "Updated", "description": "Updated description",
		"ingredients": []map[string]string{{"name": "salt"}}, "steps": []map[string]string{{"text": "Stir"}},
		"servings": 3, "prep_time_minutes": 5, "cook_time_minutes": 8, "tags": []string{"quick"}, "version": 2,
	}, cookie)
	if response.Code != http.StatusInternalServerError || response.Body.String() != "{\"error\":\"storage_error\"}\n" {
		t.Fatalf("update failure response=%d %s", response.Code, response.Body)
	}
	assertRecipeMutationState(t, db, "Current", "private", "current.png", 2, 2, 1)
}

func TestRecipeUpdateTransactionCommitsRecipeRevisionAndCookbookRefs(t *testing.T) {
	db, handler, cookie := recipeMutationHandlerFixture(t)
	response := callAPI(handler, http.MethodPut, "/api/recipes/"+testRecipeID, map[string]any{
		"title": "Updated", "description": "Updated description",
		"ingredients": []map[string]string{{"name": " salt "}}, "steps": []map[string]string{{"text": " Stir "}},
		"servings": 3, "prep_time_minutes": 5, "cook_time_minutes": 8, "tags": []string{" Quick "}, "version": 2,
	}, cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("update response=%d %s", response.Code, response.Body)
	}
	assertRecipeMutationState(t, db, "Updated", "private", "current.png", 3, 3, 0)
	var ingredients, steps, tags string
	if err := db.QueryRow(`SELECT ingredients_json,steps_json,tags_json FROM recipe_revisions WHERE recipe_id=? AND version=3`, testRecipeID).Scan(&ingredients, &steps, &tags); err != nil {
		t.Fatal(err)
	}
	if ingredients != `[{"name":"salt"}]` || steps != `[{"text":"Stir"}]` || tags != `["quick"]` {
		t.Fatalf("revision did not preserve normalized snapshot: ingredients=%s steps=%s tags=%s", ingredients, steps, tags)
	}
}

func TestRecipeRevisionRestoreTransactionRollsBackOnAuditFailure(t *testing.T) {
	db, handler, cookie := recipeMutationHandlerFixture(t)
	if _, err := db.Exec(`CREATE TRIGGER reject_audit BEFORE INSERT ON audit_events WHEN NEW.action='recipe.visibility.change' BEGIN SELECT RAISE(ABORT, 'audit rejected'); END`); err != nil {
		t.Fatal(err)
	}

	response := callAPI(handler, http.MethodPost, "/api/recipes/"+testRecipeID+"/revisions/1/restore", map[string]any{"expected_version": 2, "confirm_public_access": true}, cookie)
	if response.Code != http.StatusInternalServerError || response.Body.String() != "{\"error\":\"storage_error\"}\n" {
		t.Fatalf("restore failure response=%d %s", response.Code, response.Body)
	}
	assertRecipeMutationState(t, db, "Current", "private", "current.png", 2, 2, 1)
}

func TestRecipeRevisionRestoreTransactionCommitsRevisionAndImage(t *testing.T) {
	db, handler, cookie := recipeMutationHandlerFixture(t)
	response := callAPI(handler, http.MethodPost, "/api/recipes/"+testRecipeID+"/revisions/1/restore", map[string]any{"expected_version": 2, "confirm_public_access": true}, cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("restore response=%d %s", response.Code, response.Body)
	}
	assertRecipeMutationState(t, db, "First revision", "public", "restored.png", 3, 3, 1)
	var editor, imagePath string
	if err := db.QueryRow(`SELECT editor_id,image_path FROM recipe_revisions WHERE recipe_id=? AND version=3`, testRecipeID).Scan(&editor, &imagePath); err != nil {
		t.Fatal(err)
	}
	if editor != "owner" || imagePath != "restored.png" {
		t.Fatalf("restore snapshot editor=%q image_path=%q", editor, imagePath)
	}
}

func recipeMutationHandlerFixture(t *testing.T) (*sql.DB, http.Handler, *http.Cookie) {
	t.Helper()
	db := testDatabase(t)
	_, err := db.Exec(`
		INSERT INTO users(id,email,display_name,created_at) VALUES('owner','owner@example.test','Owner','now');
		INSERT INTO cookbooks(id,owner_id,title,visibility,created_at,updated_at) VALUES('book','owner','Family','private','now','now');
		INSERT INTO recipes(id,owner_id,creator_name,title,description,ingredients_json,steps_json,servings,prep_time_minutes,cook_time_minutes,tags_json,image_path,visibility,edit_policy,version,created_at,updated_at)
		VALUES('0123456789abcdef0123456789abcdef','owner','Owner','Current','Current description','[{"name":"flour","quantity":"1 cup","notes":"sifted"}]','[{"text":"Mix"}]',2,10,20,'["old"]','current.png','private','owner_only',2,'now','now');
		INSERT INTO recipe_revisions(id,recipe_id,version,editor_id,title,description,ingredients_json,steps_json,servings,prep_time_minutes,cook_time_minutes,tags_json,image_path,visibility,created_at)
		VALUES('revision-1','0123456789abcdef0123456789abcdef',1,'owner','First revision','First description','[{"name":"flour","quantity":"1 cup","notes":"sifted"}]','[{"text":"Mix"}]',2,10,20,'["old"]','restored.png','public','now'),
		('revision-2','0123456789abcdef0123456789abcdef',2,'owner','Current','Current description','[{"name":"flour","quantity":"1 cup","notes":"sifted"}]','[{"text":"Mix"}]',2,10,20,'["old"]','current.png','private','now');
		INSERT INTO cookbook_recipes(cookbook_id,recipe_id,added_by,created_at) VALUES('book','0123456789abcdef0123456789abcdef','owner','now');`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE instance_settings SET public_instance=1 WHERE id=1;
		INSERT INTO recipe_publication_policy(recipe_id,publication_state,updated_at,published_at) VALUES('0123456789abcdef0123456789abcdef','published','now','now')`); err != nil {
		t.Fatal(err)
	}
	insertCompletedPublisherProfile(t, db, "owner", "Private publisher")
	token, _, err := issueSession(db, "owner")
	if err != nil {
		t.Fatal(err)
	}
	return db, handlerWithAuth(db, testAuth(db)), &http.Cookie{Name: sessionCookie, Value: token}
}

func assertRecipeMutationState(t *testing.T, db *sql.DB, title, visibilityValue, imagePath string, version, revisions, cookbookRefs int) {
	t.Helper()
	var storedTitle, storedVisibility, storedImage string
	var storedVersion, revisionCount, cookbookRefCount int
	if err := db.QueryRow(`SELECT title,visibility,image_path,version FROM recipes WHERE id=?`, testRecipeID).Scan(&storedTitle, &storedVisibility, &storedImage, &storedVersion); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM recipe_revisions WHERE recipe_id=?`, testRecipeID).Scan(&revisionCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM cookbook_recipes WHERE recipe_id=?`, testRecipeID).Scan(&cookbookRefCount); err != nil {
		t.Fatal(err)
	}
	if storedTitle != title || storedVisibility != visibilityValue || storedImage != imagePath || storedVersion != version || revisionCount != revisions || cookbookRefCount != cookbookRefs {
		t.Fatalf("recipe mutation state title=%q visibility=%q image=%q version=%d revisions=%d cookbook_refs=%d", storedTitle, storedVisibility, storedImage, storedVersion, revisionCount, cookbookRefCount)
	}
}
