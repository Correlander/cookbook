package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestForkResponseMatchesOwnerDetailCapabilitiesAndLineage(t *testing.T) {
	db := testDatabase(t)
	if _, err := db.Exec(`INSERT INTO users(id,email,display_name,created_at) VALUES('owner','owner@example.test','Owner','now'),('forker','forker@example.test','Forker','now');
		UPDATE instance_settings SET public_instance=1 WHERE id=1;
		INSERT INTO recipes(id,owner_id,creator_name,title,description,ingredients_json,steps_json,servings,prep_time_minutes,cook_time_minutes,tags_json,visibility,edit_policy,version,created_at,updated_at,image_path)
		VALUES('source','owner','Original creator','Pie','Notes','[{"name":"flour"}]','[{"text":"Bake"}]',6,20,40,'["dessert"]','public','owner_only',3,'created','updated','source-image.png');
		INSERT INTO recipe_publication_policy(recipe_id,publication_state,updated_at) VALUES('source','published','now')`); err != nil {
		t.Fatal(err)
	}
	h := apiHandler{db: db}
	forkResponse := httptest.NewRecorder()
	h.ServeHTTP(forkResponse, requestForUser(http.MethodPost, "/api/recipes/source/fork", "forker"))
	if forkResponse.Code != http.StatusCreated {
		t.Fatalf("fork status=%d body=%s", forkResponse.Code, forkResponse.Body)
	}
	var forked recipe
	if err := json.Unmarshal(forkResponse.Body.Bytes(), &forked); err != nil {
		t.Fatal(err)
	}

	detailResponse := httptest.NewRecorder()
	h.ServeHTTP(detailResponse, requestForUser(http.MethodGet, "/api/recipes/"+forked.ID, "forker"))
	if detailResponse.Code != http.StatusOK {
		t.Fatalf("owner detail status=%d body=%s", detailResponse.Code, detailResponse.Body)
	}
	var detail recipe
	if err := json.Unmarshal(detailResponse.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if forked.ID == "" || forked.ID == "source" || forked.OwnerID != "forker" || detail.OwnerID != forked.OwnerID {
		t.Fatalf("fork/detail identity mismatch: fork=%+v detail=%+v", forked, detail)
	}
	if forked.CanEdit != detail.CanEdit || forked.CanDelete != detail.CanDelete || forked.CanManageSharing != detail.CanManageSharing || !forked.CanEdit || !forked.CanDelete || !forked.CanManageSharing {
		t.Fatalf("fork/detail capabilities mismatch: fork edit=%t delete=%t sharing=%t; detail edit=%t delete=%t sharing=%t", forked.CanEdit, forked.CanDelete, forked.CanManageSharing, detail.CanEdit, detail.CanDelete, detail.CanManageSharing)
	}
	if forked.SourceRecipeID != "source" || detail.SourceRecipeID != "source" || forked.CreatorName != "Original creator" || forked.Visibility != visibilityPrivate || forked.EditPolicy != "owner_only" || forked.Version != 1 {
		t.Fatalf("fork privacy/lineage changed: fork=%+v detail=%+v", forked, detail)
	}
	if forked.Image != "" || len(forked.CookbookIDs) != 0 {
		t.Fatalf("fork copied source image or cookbook links: image=%q cookbook_ids=%v", forked.Image, forked.CookbookIDs)
	}
}

func TestForkFollowsRecipeReadAccess(t *testing.T) {
	db := testDatabase(t)
	if _, err := db.Exec(`INSERT INTO users(id,email,display_name,is_admin,created_at) VALUES
		('owner','owner@example.test','Owner',0,'now'),('viewer','viewer@example.test','Viewer',0,'now'),
		('editor','editor@example.test','Editor',0,'now'),('outsider','outsider@example.test','Outsider',0,'now'),
		('admin','admin@example.test','Admin',1,'now');
		UPDATE instance_settings SET public_instance=1 WHERE id=1;
		INSERT INTO recipes(id,owner_id,creator_name,title,visibility,created_at,updated_at) VALUES('source','owner','Owner','Pie','public','now','now');
		INSERT INTO recipe_publication_policy(recipe_id,publication_state,updated_at) VALUES('source','unpublished','now');
		INSERT INTO cookbooks(id,owner_id,title,visibility,created_at,updated_at) VALUES('book','owner','Shared','private','now','now');
		INSERT INTO cookbook_memberships(cookbook_id,user_id,role,created_at) VALUES('book','viewer','viewer','now'),('book','editor','editor','now');
		INSERT INTO cookbook_recipes(cookbook_id,recipe_id,added_by,created_at) VALUES('book','source','owner','now')`); err != nil {
		t.Fatal(err)
	}
	h := apiHandler{db: db}
	for _, state := range []string{"unpublished", "withdrawn", "published"} {
		if _, err := db.Exec(`UPDATE recipe_publication_policy SET publication_state=? WHERE recipe_id='source'`, state); err != nil {
			t.Fatal(err)
		}
		for _, actor := range []string{"owner", "viewer", "editor", "outsider", "admin", ""} {
			want := http.StatusCreated
			if state != "published" && (actor == "outsider" || actor == "admin") {
				want = http.StatusNotFound
			}
			if actor == "" {
				want = http.StatusUnauthorized
			}
			response := httptest.NewRecorder()
			h.ServeHTTP(response, requestForUser(http.MethodPost, "/api/recipes/source/fork", actor))
			if response.Code != want {
				t.Errorf("%s recipe copied by %q: status=%d want=%d body=%s", state, actor, response.Code, want, response.Body)
			}
		}
	}
}
