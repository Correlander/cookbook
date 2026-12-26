package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

const pageDataOpen, pageDataClose = `<script type="application/ld+json">`, `</script>`

func recipePageData(t *testing.T, handler http.Handler, id string, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	response := publicRecipeDetailRequest(handler, http.MethodGet, "/api/public/recipe-page-data?id="+id, cookie)
	if response.Code != http.StatusOK || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s: status=%d cache=%q", id, response.Code, response.Header().Get("Cache-Control"))
	}
	return response
}

func TestRecipePageDataDescribesAPublicRecipeForOtherApps(t *testing.T) {
	db := publicRecipeDetailTestDB(t)
	if _, err := db.Exec(`UPDATE recipes SET image_path='photo.png',
		ingredients_json='[{"name":"tomatoes","quantity":"3","notes":"chopped"},{"name":"salt"}]',
		steps_json='[{"text":"Chop","minutes":5},{"text":"Simmer","hands_off":true}]' WHERE id='public'`); err != nil {
		t.Fatal(err)
	}
	auth := testAuth(db)
	body := recipePageData(t, handlerWithAuthConfig(db, auth, config{}), "public", nil).Body.String()
	raw, opened := strings.CutPrefix(body, pageDataOpen)
	raw, closed := strings.CutSuffix(raw, pageDataClose)
	if !opened || !closed {
		t.Fatalf("not one script element: %s", body)
	}
	var got, want any
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal([]byte(`{
		"@context":"https://schema.org","@type":"Recipe","name":"Public recipe","description":"Public description",
		"url":"`+auth.origin+`/recipe?id=public","image":"`+auth.origin+`/api/recipes/public/image",
		"author":{"@type":"Person","name":"Public Chef"},
		"datePublished":"2026-11-01T00:00:00Z","dateModified":"2026-11-02T00:00:00Z",
		"recipeYield":"2","prepTime":"PT5M","cookTime":"PT10M","totalTime":"PT15M","keywords":"soup",
		"recipeIngredient":["3 tomatoes, chopped","salt"],
		"recipeInstructions":[{"@type":"HowToStep","text":"Chop","cookbookMinutes":5},{"@type":"HowToStep","text":"Simmer","cookbookHandsOff":true}],
		"cookbookIngredients":[{"name":"tomatoes","quantity":"3","notes":"chopped"},{"name":"salt"}]}`), &want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v\nwant %v", got, want)
	}
}

func TestRecipePageDataIsEmptyForAnythingAVisitorCannotRead(t *testing.T) {
	db := publicRecipeDetailTestDB(t)
	handler := handlerWithAuthConfig(db, testAuth(db), config{})
	for _, account := range []string{"", "owner", "admin"} {
		var cookie *http.Cookie
		if account != "" {
			token, _, err := issueSession(db, account)
			if err != nil {
				t.Fatal(err)
			}
			cookie = &http.Cookie{Name: sessionCookie, Value: token}
		}
		for _, id := range []string{"private", "unlisted", "unpublished", "withdrawn", "deleted", "missing", "", "a%2Fb"} {
			if body := recipePageData(t, handler, id, cookie).Body.String(); body != "" {
				t.Errorf("%q told account %q: %s", id, account, body)
			}
		}
	}
	if _, err := db.Exec(`UPDATE instance_settings SET public_instance=0 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	if body := recipePageData(t, handler, "public", nil).Body.String(); body != "" {
		t.Errorf("a site that is not public described a recipe: %s", body)
	}
}

func TestRecipePageDataKeepsRecipeTextFromBecomingMarkup(t *testing.T) {
	db := publicRecipeDetailTestDB(t)
	if _, err := db.Exec(`UPDATE recipes SET title=? WHERE id='public'`, `</script><!--{env "HOME"}-->`); err != nil {
		t.Fatal(err)
	}
	body := recipePageData(t, handlerWithAuthConfig(db, testAuth(db), config{}), "public", nil).Body.String()
	if strings.Count(body, "<") != 2 {
		t.Fatalf("recipe text reached the page as markup: %s", body)
	}
}
