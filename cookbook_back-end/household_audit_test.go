package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func (home *testHousehold) exec(query string) {
	home.t.Helper()
	if _, err := home.db.Exec(query); err != nil {
		home.t.Fatal(err)
	}
}

// Whatever a form accepts has to survive a personal export and import, because
// one refused item refuses the whole file.
func TestEveryCookbookTheSiteAcceptsCanBeExportedAndImported(t *testing.T) {
	home := newTestHousehold(t)
	owner := home.join("owner")
	tooLong := map[string]string{"title": strings.Repeat("щ", 201), "description": ""}
	owner.call(http.StatusBadRequest, http.MethodPost, "/api/cookbooks", tooLong, nil)
	owner.call(http.StatusBadRequest, http.MethodPost, "/api/cookbooks", map[string]string{"title": "Soups", "description": strings.Repeat("щ", 5001)}, nil)

	longest := map[string]string{"title": strings.Repeat("щ", 200), "description": strings.Repeat("щ", 5000)}
	var book struct {
		ID string `json:"id"`
	}
	owner.call(http.StatusCreated, http.MethodPost, "/api/cookbooks", longest, &book)
	tooLong["visibility"] = "private"
	owner.call(http.StatusBadRequest, http.MethodPatch, "/api/cookbooks/"+book.ID, tooLong, nil)
	owner.call(http.StatusOK, http.MethodPost, "/api/recipes", map[string]any{
		"title": strings.Repeat("щ", 200), "description": strings.Repeat("щ", 5000),
		"ingredients": []map[string]string{{"name": strings.Repeat("щ", 300)}}, "steps": []map[string]string{{"text": strings.Repeat("щ", 5000)}},
		"creator_attribution": map[string]string{"kind": "name_claim", "name": strings.Repeat("家", 80)},
	}, nil)

	exported := callAPI(home.handler, http.MethodGet, "/api/export", nil, owner.cookie)
	if exported.Code != http.StatusOK {
		t.Fatalf("export: %d", exported.Code)
	}
	if _, err := zip.NewReader(bytes.NewReader(exported.Body.Bytes()), int64(exported.Body.Len())); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/import", bytes.NewReader(exported.Body.Bytes()))
	request.Header.Set("Origin", "http://localhost:5173")
	request.Host = "localhost:5173"
	request.AddCookie(home.join("other").cookie)
	imported := httptest.NewRecorder()
	home.handler.ServeHTTP(imported, request)
	if imported.Code != http.StatusCreated && imported.Code != http.StatusOK {
		t.Fatalf("import refused the site's own export: %d %s", imported.Code, imported.Body)
	}
	var counts map[string]int
	if err := json.Unmarshal(imported.Body.Bytes(), &counts); err != nil || counts["recipes"] != 1 || counts["cookbooks"] != 1 {
		t.Fatalf("imported %v, err=%v", counts, err)
	}
}

func TestPublicItemsCanStillBeEditedAfterPublicBrowsingIsTurnedOff(t *testing.T) {
	home := newTestHousehold(t)
	owner := home.join("owner")
	home.exec(`UPDATE instance_settings SET public_instance=0;
		INSERT INTO recipes(id,owner_id,creator_name,title,visibility,created_at,updated_at) VALUES('soup','owner','','Soup','public','now','now'),('stew','owner','','Stew','private','now','now');
		INSERT INTO creator_profiles(creator_id,user_id,public_name,bio,visibility,created_at,updated_at) VALUES('11111111111111111111111111111111','owner','Owner','','private','now','now');
		INSERT INTO cookbooks(id,owner_id,title,visibility,created_at,updated_at) VALUES('book','owner','Family','public','now','now'),('other','owner','Other','private','now','now')`)
	recipe := func(visibility string) map[string]any {
		return map[string]any{"title": "Better soup", "ingredients": []map[string]string{{"name": "Leeks"}}, "steps": []map[string]string{{"text": "Cook."}}, "visibility": visibility, "version": 1, "confirm_public_access": true}
	}
	owner.call(http.StatusForbidden, http.MethodPut, "/api/recipes/stew", recipe("public"), nil)
	owner.call(http.StatusOK, http.MethodPut, "/api/recipes/soup", recipe("public"), nil)
	owner.call(http.StatusForbidden, http.MethodPatch, "/api/cookbooks/other", map[string]string{"title": "Other", "visibility": "public"}, nil)
	owner.call(http.StatusOK, http.MethodPatch, "/api/cookbooks/book", map[string]string{"title": "Family food", "visibility": "public"}, nil)
	if status := callAPI(home.handler, http.MethodGet, "/api/public/recipes/soup", nil, nil).Code; status != http.StatusNotFound {
		t.Fatalf("a visitor read a recipe on a private site: %d", status)
	}
}

func TestPublicRecipeWithoutACooksNameLeavesTheNameOut(t *testing.T) {
	item := publicRecipeDetail{ID: "soup", Title: "Soup", PrepTime: 20, Servings: 4}
	if got := aboutRecipe(item); got != "20 min, serves 4" {
		t.Errorf("embed says %q", got)
	}
	data, err := json.Marshal(catalogueItemFrom(item, []string{}, "https://cook.example"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "author") {
		t.Errorf("the site's list names a cook without a name: %s", data)
	}
	item.CreatorName = "Rose"
	if got := aboutRecipe(item); got != "By Rose, 20 min, serves 4" {
		t.Errorf("embed says %q", got)
	}
}

// A cook's own recipe names them to visitors once it is public, and not before.
func TestVisitorsSeeTheCooksNameOnlyOnTheirOwnPublicRecipes(t *testing.T) {
	home := newTestHousehold(t)
	cook, other := home.join("cook"), home.join("other")
	home.exec(`UPDATE instance_settings SET public_instance=1;
		INSERT INTO creator_profiles(creator_id,user_id,public_name,bio,visibility,created_at,updated_at) VALUES('11111111111111111111111111111111','cook','Rose','','private','now','now'),('22222222222222222222222222222222','other','Sam','','private','now','now');
		INSERT INTO cookbooks(id,owner_id,title,visibility,created_at,updated_at) VALUES('book','cook','Family','public','now','now')`)
	type named struct {
		ID          string `json:"id"`
		CreatorName string `json:"creator_name"`
	}
	add := func(title, visibility, state string) string {
		var made named
		cook.call(http.StatusOK, http.MethodPost, "/api/recipes", map[string]any{
			"title": title, "ingredients": []map[string]string{{"name": "Leeks"}}, "steps": []map[string]string{{"text": "Cook."}},
			"visibility": visibility, "cookbook_ids": []string{"book"}, "confirm_public_access": true,
			"creator_attribution": map[string]string{"kind": "local_profile"}, "initial_publication": map[string]string{"publication_state": state},
		}, &made)
		return made.ID
	}
	soup := add("Soup", "public", "published")
	draft := add("Draft", "public", "unpublished")
	secret := add("Secret", "private", "unpublished")

	visitor := func(address string) string {
		return callAPI(home.handler, http.MethodGet, address, nil, nil).Body.String()
	}
	for _, address := range []string{"/api/public/recipes", "/api/public/recipes/" + soup, "/api/public/catalogue", "/api/public/cookbooks/book/recipes"} {
		if body := visitor(address); !strings.Contains(body, "Rose") {
			t.Errorf("%s doesn't name the cook: %s", address, body)
		}
	}
	name := func(who *testMember, id string) string {
		var got named
		who.call(http.StatusOK, http.MethodGet, "/api/recipes/"+id, nil, &got)
		return got.CreatorName
	}
	if got := name(other, soup); got != "Rose" {
		t.Errorf("a signed-in person sees %q where a visitor sees Rose", got)
	}
	var copied named
	other.call(http.StatusCreated, http.MethodPost, "/api/recipes/"+soup+"/fork", nil, &copied)
	if copied.CreatorName != "Rose" {
		t.Errorf("a saved copy names %q", copied.CreatorName)
	}

	// A cookbook member reads the rest, but the private name stays private.
	home.exec(`INSERT INTO cookbook_memberships(cookbook_id,user_id,role,created_at) VALUES('book','other','viewer','now')`)
	for _, id := range []string{draft, secret} {
		if got := name(other, id); got != "" {
			t.Errorf("a recipe that isn't public names %q", got)
		}
	}

	// A new owner's choice to publish doesn't name the person who made it.
	home.exec(`UPDATE recipes SET owner_id='other' WHERE title='Soup'`)
	if body := visitor("/api/public/recipes/" + soup); strings.Contains(body, "Rose") || strings.Contains(body, "Sam") {
		t.Errorf("a transferred recipe names someone: %s", body)
	}
}
