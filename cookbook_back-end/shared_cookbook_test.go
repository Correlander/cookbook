package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

type sharedCookbookAccounts struct {
	t       *testing.T
	db      *sql.DB
	handler http.Handler
	cookies map[string]*http.Cookie
}

// newSharedCookbookAccounts sets up one private cookbook, "family", owned by
// rose, with adam as an editor and vera as a viewer. "admin" and "stranger"
// have no connection to it.
func newSharedCookbookAccounts(t *testing.T) sharedCookbookAccounts {
	t.Helper()
	db := testDatabase(t)
	if _, err := db.Exec(`
		INSERT INTO users(id,email,display_name,is_admin,created_at) VALUES
			('rose','rose@example.test','Rose',0,'now'),
			('adam','adam@example.test','Adam',0,'now'),
			('vera','vera@example.test','Vera',0,'now'),
			('stranger','stranger@example.test','Stranger',0,'now'),
			('admin','admin@example.test','Admin',1,'now');
		INSERT INTO cookbooks(id,owner_id,title,visibility,created_at,updated_at) VALUES('family','rose','Family favourites','private','now','now');
		INSERT INTO cookbook_memberships(cookbook_id,user_id,role,created_at) VALUES('family','adam','editor','now'),('family','vera','viewer','now');
	`); err != nil {
		t.Fatal(err)
	}
	accounts := sharedCookbookAccounts{t: t, db: db, handler: handlerWithAuth(db, testAuth(db)), cookies: map[string]*http.Cookie{}}
	for _, id := range []string{"rose", "adam", "vera", "stranger", "admin"} {
		token, _, err := issueSession(db, id)
		if err != nil {
			t.Fatal(err)
		}
		accounts.cookies[id] = &http.Cookie{Name: sessionCookie, Value: token}
	}
	return accounts
}

func (a sharedCookbookAccounts) expect(actor, method, path string, body any, status int) *httptest.ResponseRecorder {
	a.t.Helper()
	response := callAPI(a.handler, method, path, body, a.cookies[actor])
	if response.Code != status {
		a.t.Fatalf("%s %s %s = %d %s, want %d", actor, method, path, response.Code, response.Body, status)
	}
	return response
}

func sharedCookbookRecipe(title string, cookbookIDs ...string) map[string]any {
	return map[string]any{
		"title": title, "ingredients": []map[string]string{{"name": "flour"}}, "steps": []map[string]string{{"text": "Mix"}},
		"visibility": "private", "cookbook_ids": cookbookIDs,
	}
}

func (a sharedCookbookAccounts) add(actor, title string) recipe {
	a.t.Helper()
	var item recipe
	response := a.expect(actor, http.MethodPost, "/api/recipes", sharedCookbookRecipe(title, "family"), http.StatusOK)
	if err := json.Unmarshal(response.Body.Bytes(), &item); err != nil {
		a.t.Fatal(err)
	}
	return item
}

func (a sharedCookbookAccounts) linked(recipeID string) bool {
	a.t.Helper()
	var count int
	if err := a.db.QueryRow(`SELECT COUNT(*) FROM cookbook_recipes WHERE cookbook_id='family' AND recipe_id=?`, recipeID).Scan(&count); err != nil {
		a.t.Fatal(err)
	}
	return count == 1
}

func TestCookbookOwnerAndEditorsCanAddTheirOwnRecipes(t *testing.T) {
	a := newSharedCookbookAccounts(t)
	for _, actor := range []string{"rose", "adam"} {
		added := a.add(actor, actor+"'s bread")
		// Everyone in the cookbook can read it, whoever added it. No one else can.
		for _, reader := range []string{"rose", "adam", "vera"} {
			a.expect(reader, http.MethodGet, "/api/recipes/"+added.ID, nil, http.StatusOK)
		}
		for _, outsider := range []string{"stranger", "admin"} {
			a.expect(outsider, http.MethodGet, "/api/recipes/"+added.ID, nil, http.StatusNotFound)
		}
		a.expect("", http.MethodGet, "/api/recipes/"+added.ID, nil, http.StatusUnauthorized)
	}
	for _, actor := range []string{"vera", "stranger", "admin"} {
		a.expect(actor, http.MethodPost, "/api/recipes", sharedCookbookRecipe("Not allowed", "family"), http.StatusForbidden)
		var own recipe
		response := a.expect(actor, http.MethodPost, "/api/recipes", sharedCookbookRecipe("Own"), http.StatusOK)
		if err := json.Unmarshal(response.Body.Bytes(), &own); err != nil {
			t.Fatal(err)
		}
		update := sharedCookbookRecipe("Own", "family")
		update["version"] = 1
		a.expect(actor, http.MethodPut, "/api/recipes/"+own.ID, update, http.StatusForbidden)
		a.expect(actor, http.MethodPost, "/api/recipes/"+own.ID+"/fork", map[string]any{"cookbook_ids": []string{"family"}}, http.StatusForbidden)
	}
	var recipes []recipe
	response := a.expect("rose", http.MethodGet, "/api/recipes?cookbook_id=family", nil, http.StatusOK)
	if err := json.Unmarshal(response.Body.Bytes(), &recipes); err != nil || len(recipes) != 2 {
		t.Fatalf("cookbook owner sees %d recipes, want 2 (err=%v)", len(recipes), err)
	}
}

func TestCookbookSaysWhoCanAddRecipes(t *testing.T) {
	a := newSharedCookbookAccounts(t)
	for actor, want := range map[string]bool{"rose": true, "adam": true, "vera": false} {
		var book cookbook
		if err := json.Unmarshal(a.expect(actor, http.MethodGet, "/api/cookbooks/family", nil, http.StatusOK).Body.Bytes(), &book); err != nil || book.CanAddRecipes != want {
			t.Fatalf("%s cookbook can_add_recipes=%v err=%v", actor, book.CanAddRecipes, err)
		}
		var books []cookbook
		if err := json.Unmarshal(a.expect(actor, http.MethodGet, "/api/cookbooks", nil, http.StatusOK).Body.Bytes(), &books); err != nil || len(books) != 1 || books[0].CanAddRecipes != want {
			t.Fatalf("%s cookbook list=%+v err=%v", actor, books, err)
		}
	}
}

func TestCookbookOwnerCannotChangeAnotherPersonsRecipeUntilTheyAllowIt(t *testing.T) {
	a := newSharedCookbookAccounts(t)
	added := a.add("adam", "Adam's bread")
	update := sharedCookbookRecipe("Rose's version", "family")
	update["version"] = 1
	a.expect("rose", http.MethodPut, "/api/recipes/"+added.ID, update, http.StatusForbidden)
	a.expect("rose", http.MethodDelete, "/api/recipes/"+added.ID, nil, http.StatusNotFound)

	allow := sharedCookbookRecipe("Adam's bread", "family")
	allow["version"], allow["edit_policy"] = 1, "cookbook_editors"
	a.expect("adam", http.MethodPut, "/api/recipes/"+added.ID, allow, http.StatusOK)
	update["version"] = 2
	a.expect("vera", http.MethodPut, "/api/recipes/"+added.ID, update, http.StatusForbidden)
	a.expect("rose", http.MethodPut, "/api/recipes/"+added.ID, update, http.StatusOK)
	a.expect("rose", http.MethodDelete, "/api/recipes/"+added.ID, nil, http.StatusNotFound)
}

func TestRecipeOwnerCanWithdrawFromSharedCookbook(t *testing.T) {
	a := newSharedCookbookAccounts(t)
	added := a.add("adam", "Adam's bread")
	// Losing the editor role keeps the recipe there but still lets Adam withdraw it.
	a.expect("rose", http.MethodPatch, "/api/cookbooks/family/members", map[string]any{"user_id": "adam", "role": "viewer"}, http.StatusOK)
	keep := sharedCookbookRecipe("Adam's better bread", "family")
	keep["version"] = 1
	a.expect("adam", http.MethodPut, "/api/recipes/"+added.ID, keep, http.StatusOK)
	if !a.linked(added.ID) {
		t.Fatal("saving the recipe removed it from the cookbook")
	}
	withdraw := sharedCookbookRecipe("Adam's better bread")
	withdraw["version"] = 2
	withdraw["cookbook_ids"] = []string{}
	a.expect("adam", http.MethodPut, "/api/recipes/"+added.ID, withdraw, http.StatusOK)
	if a.linked(added.ID) {
		t.Fatal("recipe is still in the cookbook")
	}
	a.expect("rose", http.MethodGet, "/api/recipes/"+added.ID, nil, http.StatusNotFound)
}

func TestOnlyCookbookOwnerCanTakeOutAnyRecipe(t *testing.T) {
	a := newSharedCookbookAccounts(t)
	added := a.add("adam", "Adam's bread")
	path := "/api/cookbooks/family/recipes/" + added.ID
	for _, actor := range []string{"adam", "vera", "stranger", "admin"} {
		a.expect(actor, http.MethodDelete, path, nil, http.StatusNotFound)
	}
	a.expect("", http.MethodDelete, path, nil, http.StatusUnauthorized)
	if !a.linked(added.ID) {
		t.Fatal("recipe was removed by someone who does not own the cookbook")
	}
	a.expect("rose", http.MethodDelete, path, nil, http.StatusOK)
	a.expect("rose", http.MethodGet, "/api/recipes/"+added.ID, nil, http.StatusNotFound)
	a.expect("adam", http.MethodGet, "/api/recipes/"+added.ID, nil, http.StatusOK)
	a.expect("rose", http.MethodDelete, path, nil, http.StatusNotFound)
}

func TestRemovedMemberTakesTheirRecipesWithThem(t *testing.T) {
	a := newSharedCookbookAccounts(t)
	adams, roses := a.add("adam", "Adam's bread"), a.add("rose", "Rose's soup")
	a.expect("rose", http.MethodDelete, "/api/cookbooks/family/members?user_id=adam", nil, http.StatusOK)
	if a.linked(adams.ID) || !a.linked(roses.ID) {
		t.Fatalf("after removal: adam's linked=%v rose's linked=%v", a.linked(adams.ID), a.linked(roses.ID))
	}
	a.expect("vera", http.MethodGet, "/api/recipes/"+adams.ID, nil, http.StatusNotFound)
	a.expect("adam", http.MethodGet, "/api/recipes/"+roses.ID, nil, http.StatusNotFound)
	a.expect("adam", http.MethodGet, "/api/recipes/"+adams.ID, nil, http.StatusOK)
}
