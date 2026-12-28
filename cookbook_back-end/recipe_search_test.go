package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"
)

func TestRecipeSearchFindsIngredientsEverywhere(t *testing.T) {
	db := testDatabase(t)
	if _, err := db.Exec(`
		INSERT INTO users(id,email,display_name,created_at) VALUES('rose','rose@example.test','Rose','now'),('adam','adam@example.test','Adam','now');
		INSERT INTO cookbooks(id,owner_id,title,visibility,created_at,updated_at) VALUES('family','rose','Family','public','now','now');
		INSERT INTO recipes(id,owner_id,creator_name,title,description,ingredients_json,steps_json,tags_json,visibility,version,created_at,updated_at) VALUES
			('pie','rose','Rose','Sunday pie','Everyone asks for it','[{"name":"Chicken thighs","quantity":"500 g"},{"name":"Lemon","notes":"zest only"}]','[]','["comfort"]','public',1,'now','3'),
			('soup','rose','Rose','Quick soup','','[{"name":"Chicken stock"},{"name":"Salt & \"smoked\" pepper"}]','[]','[]','public',1,'now','2'),
			('cake','rose','Rose','Plain cake','','[]','[]','[]','public',1,'now','1'),
			('secret','adam','Adam','Adam''s secret','','[{"name":"Chicken"}]','[]','[]','private',1,'now','0');
		INSERT INTO recipe_publication_policy(recipe_id,publication_state,updated_at)
			SELECT id,'published','now' FROM recipes WHERE owner_id='rose';
		INSERT INTO cookbook_recipes(cookbook_id,recipe_id,added_by,created_at) SELECT 'family',id,'rose','now' FROM recipes WHERE owner_id='rose';
		UPDATE instance_settings SET public_instance=1 WHERE id=1;
	`); err != nil {
		t.Fatal(err)
	}
	token, _, err := issueSession(db, "rose")
	if err != nil {
		t.Fatal(err)
	}
	handler, cookie := handlerWithAuth(db, testAuth(db)), &http.Cookie{Name: sessionCookie, Value: token}
	search := func(path, query string) []string {
		t.Helper()
		response := callAPI(handler, http.MethodGet, path+"?q="+url.QueryEscape(query), nil, cookie)
		if response.Code != http.StatusOK {
			t.Fatalf("%s q=%q: %d %s", path, query, response.Code, response.Body)
		}
		ids := []string{}
		if path == "/api/library/recipes" {
			var page LibraryRecipePage
			if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
				t.Fatal(err)
			}
			for _, item := range page.Items {
				ids = append(ids, item.Recipe.ID)
			}
			return ids
		}
		var items []struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(response.Body.Bytes(), &items); err != nil {
			t.Fatal(err)
		}
		for _, item := range items {
			ids = append(ids, item.ID)
		}
		return ids
	}
	for _, path := range []string{"/api/recipes", "/api/public/recipes", "/api/public/cookbooks/family/recipes", "/api/library/recipes"} {
		for _, test := range []struct {
			query string
			want  []string
		}{
			{"", []string{"pie", "soup", "cake"}},
			{"chicken", []string{"pie", "soup"}},
			{"LEMON  chicken", []string{"pie"}}, // Any order, case or spacing.
			{"sunday lemon", []string{"pie"}},   // Title and ingredient together.
			{"chicken chocolate", []string{}},   // Every word must match.
			{`& "smoked"`, []string{"soup"}},    // Punctuation is plain text.
			{"name", []string{}},                // Stored field names don't match.
			{"zest", []string{}},                // Notes and amounts aren't searched.
			{"sunday pie", []string{"pie"}},
			{"comfort", []string{"pie"}},
			{`\ ] [ '`, []string{}},
		} {
			want := test.want
			// Members also find Adam's private recipe. The public lists and Rose's library leave it out.
			if path == "/api/recipes" && (test.query == "" || test.query == "chicken") {
				want = append(slices.Clone(want), "secret")
			}
			if got := search(path, test.query); !slices.Equal(got, want) {
				t.Errorf("%s q=%q found %v, want %v", path, test.query, got, want)
			}
		}
	}
}
