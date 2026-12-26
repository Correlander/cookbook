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
