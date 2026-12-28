package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// shareTestSite is a private site that allows private links. Its recipe
// "stew" belongs to the owner and sits in a cookbook with a viewer and an
// editor. "other-stew" belongs to the owner too and has no link.
type shareTestSite struct {
	t       *testing.T
	db      *sql.DB
	handler http.Handler
	cookies map[string]*http.Cookie
}

func newShareTestSite(t *testing.T) *shareTestSite {
	t.Helper()
	db := testDatabase(t)
	mediaDir := t.TempDir()
	photo := newID() + ".webp"
	if err := os.WriteFile(filepath.Join(mediaDir, photo), fromBase64(t, smallWebP), 0600); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `UPDATE instance_settings SET share_links_enabled=1 WHERE id=1;
		INSERT INTO users(id,email,display_name,is_admin,created_at) VALUES
			('owner','owner@example.test','Owner Account',0,'now'),('editor','editor@example.test','Editor',0,'now'),
			('viewer','viewer@example.test','Viewer',0,'now'),('stranger','stranger@example.test','Stranger',0,'now'),
			('admin','admin@example.test','Admin',1,'now');
		INSERT INTO cookbooks(id,owner_id,title,visibility,created_at,updated_at) VALUES('book','owner','Family secrets','private','now','now');
		INSERT INTO cookbook_memberships(cookbook_id,user_id,role,created_at) VALUES('book','editor','editor','now'),('book','viewer','viewer','now');
		INSERT INTO recipes(id,owner_id,creator_name,source_recipe_id,title,ingredients_json,steps_json,edit_policy,created_at,updated_at) VALUES
			('stew','owner','Grandma','hidden-source','Private stew','[{"name":"beans"}]','[{"text":"Simmer"}]','cookbook_editors','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z'),
			('other-stew','owner','Grandma','','Other stew','[]','[]','owner_only','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z');
		INSERT INTO recipe_publication_policy(recipe_id,publication_state,updated_at) VALUES
			('stew','unpublished','2026-01-01T00:00:00Z'),('other-stew','unpublished','2026-01-01T00:00:00Z');
		INSERT INTO cookbook_recipes(cookbook_id,recipe_id,added_by,created_at) VALUES('book','stew','owner','now')`)
	mustExec(t, db, `UPDATE recipes SET image_path=? WHERE id='stew'`, photo)
	site := &shareTestSite{t: t, db: db, handler: handlerWithAuthConfig(db, testAuth(db), config{mediaDir: mediaDir}), cookies: map[string]*http.Cookie{}}
	for _, account := range []string{"owner", "editor", "viewer", "stranger", "admin"} {
		token, _, err := issueSession(db, account)
		if err != nil {
			t.Fatal(err)
		}
		site.cookies[account] = &http.Cookie{Name: sessionCookie, Value: token}
	}
	return site
}

func (s *shareTestSite) call(account, method, path string, body any) *httptest.ResponseRecorder {
	return callAPI(s.handler, method, path, body, s.cookies[account])
}

func (s *shareTestSite) makeLink() string {
	s.t.Helper()
	response := s.call("owner", http.MethodPost, "/api/recipes/stew/share-link", nil)
	var link recipeShareLink
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &link) != nil || len(link.Token) < 26 || link.CreatedAt == "" {
		s.t.Fatalf("making a link = %d %s", response.Code, response.Body)
	}
	return link.Token
}

func (s *shareTestSite) open(address, token, account string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, address, nil)
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if cookie := s.cookies[account]; cookie != nil {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	s.handler.ServeHTTP(response, request)
	return response
}

// expectLink checks the recipe and its photo together, so neither outlives the other.
func (s *shareTestSite) expectLink(when, token string, want int) {
	s.t.Helper()
	for _, address := range []string{sharedRecipeAddress, sharedPhotoAddress} {
		response := s.open(address, token, "")
		if response.Code != want {
			s.t.Errorf("%s: %s = %d, want %d", when, address, response.Code, want)
		}
		if want == http.StatusNotFound && response.Body.String() != "{\"error\":\"not_found\"}\n" {
			s.t.Errorf("%s: refusal says why: %s", when, response.Body)
		}
		if !strings.Contains(response.Header().Get("Cache-Control"), "no-store") {
			s.t.Errorf("%s: %s may be cached: %q", when, address, response.Header().Get("Cache-Control"))
		}
	}
}

func TestPrivateLinkShowsOnlyThatRecipe(t *testing.T) {
	site := newShareTestSite(t)
	token := site.makeLink()
	site.expectLink("new link", token, http.StatusOK)
	site.expectLink("no link", "", http.StatusNotFound)
	site.expectLink("wrong link", token+"A", http.StatusNotFound)

	response := site.open(sharedRecipeAddress, token, "")
	var item publicRecipeDetail
	if err := json.Unmarshal(response.Body.Bytes(), &item); err != nil {
		t.Fatal(err)
	}
	if item.Title != "Private stew" || item.CreatorName != "Grandma" || len(item.Ingredients) != 1 || len(item.Steps) != 1 || item.Image != sharedPhotoAddress {
		t.Errorf("shared recipe = %+v", item)
	}
	for _, hidden := range []string{"owner_id", "Owner Account", "hidden-source", "book", "visibility", "can_edit", token} {
		if strings.Contains(response.Body.String(), hidden) {
			t.Errorf("shared recipe reveals %q: %s", hidden, response.Body)
		}
	}

	// The link opens nothing else, even when it is sent along.
	for _, path := range []string{
		"/api/recipes/stew", "/api/public/recipes/stew", "/api/recipes/stew/image", "/api/recipes/stew/revisions", "/api/public/recipes/other-stew",
		"/api/recipes", "/api/cookbooks/book", "/api/public/cookbooks/book", "/api/recipes/stew/share-link",
	} {
		for _, account := range []string{"", "stranger"} {
			body := site.open(path, token, account).Body.String()
			if strings.Contains(body, "stew") || strings.Contains(body, "Family secrets") || strings.Contains(body, "WEBP") {
				t.Errorf("%s as %q reveals a recipe: %s", path, account, body)
			}
		}
	}
	for _, change := range []struct{ method, path string }{
		{http.MethodPost, "/api/recipes/stew/fork"}, {http.MethodDelete, "/api/recipes/stew"}, {http.MethodPost, "/api/library/bookmarks"},
	} {
		request := httptest.NewRequest(change.method, change.path, strings.NewReader(`{"local_recipe_id":"stew"}`))
		request.Host = "localhost:5173"
		request.Header.Set("Origin", "http://localhost:5173")
		request.Header.Set("Authorization", "Bearer "+token)
		request.AddCookie(site.cookies["stranger"])
		response := httptest.NewRecorder()
		site.handler.ServeHTTP(response, request)
		if response.Code < 400 {
			t.Errorf("%s %s with a link = %d %s", change.method, change.path, response.Code, response.Body)
		}
	}
}

func TestSharedRecipeStaysOutOfEveryPublicList(t *testing.T) {
	site := newShareTestSite(t)
	site.makeLink()
	mustExec(t, site.db, `UPDATE instance_settings SET public_instance=1,embeds_enabled=1; UPDATE cookbooks SET visibility='public'`)
	for _, path := range []string{
		"/api/public/recipes", catalogueAddress, "/api/public/cookbooks", "/api/public/cookbooks/book/recipes",
		"/api/public/recipe-page-data?id=stew", embedAddress + "?id=stew", "/api/public/recipes/stew",
	} {
		if body := site.open(path, "", "").Body.String(); strings.Contains(body, "Private stew") {
			t.Errorf("%s lists the shared recipe: %s", path, body)
		}
	}
	if body := site.call("stranger", http.MethodGet, "/api/library/recipes", nil).Body.String(); strings.Contains(body, "Private stew") {
		t.Errorf("another account's library lists it: %s", body)
	}
}

func TestOnlyTheRecipeOwnerManagesItsLink(t *testing.T) {
	site := newShareTestSite(t)
	token := site.makeLink()
	for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodDelete} {
		for account, want := range map[string]int{
			"editor": http.StatusNotFound, "viewer": http.StatusNotFound, "stranger": http.StatusNotFound,
			"admin": http.StatusNotFound, "": http.StatusUnauthorized,
		} {
			if got := site.call(account, method, "/api/recipes/stew/share-link", nil).Code; got != want {
				t.Errorf("%s as %q = %d, want %d", method, account, got, want)
			}
		}
	}
	site.expectLink("after others tried", token, http.StatusOK)

	shown := site.call("owner", http.MethodGet, "/api/recipes/stew/share-link", nil).Body.String()
	if !strings.Contains(shown, `"created_at"`) || strings.Contains(shown, "token") {
		t.Errorf("the owner sees %s", shown)
	}
	var stored string
	if err := site.db.QueryRow(`SELECT token_hash FROM recipe_share_links`).Scan(&stored); err != nil || strings.Contains(stored, token) {
		t.Errorf("stored link = %q, %v", stored, err)
	}
	var logged int
	if err := site.db.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE instr(action||resource_id,?)>0`, token).Scan(&logged); err != nil || logged != 0 {
		t.Errorf("the audit log holds the link: %d, %v", logged, err)
	}
}

func TestPrivateLinkStopsWhenItShould(t *testing.T) {
	stops := map[string]func(*shareTestSite) *httptest.ResponseRecorder{
		"stopped": func(s *shareTestSite) *httptest.ResponseRecorder {
			return s.call("owner", http.MethodDelete, "/api/recipes/stew/share-link", nil)
		},
		"replaced": func(s *shareTestSite) *httptest.ResponseRecorder {
			return s.call("owner", http.MethodPost, "/api/recipes/stew/share-link", nil)
		},
		"given to someone else": func(s *shareTestSite) *httptest.ResponseRecorder {
			return s.call("owner", http.MethodPost, "/api/recipes/stew/transfer", map[string]string{"email": "viewer@example.test"})
		},
		"given away in bulk": func(s *shareTestSite) *httptest.ResponseRecorder {
			mustExec(s.t, s.db, `UPDATE recipes SET owner_id='viewer' WHERE owner_id='owner'`)
			return httptest.NewRecorder()
		},
		"moved to the trash": func(s *shareTestSite) *httptest.ResponseRecorder {
			return s.call("owner", http.MethodDelete, "/api/recipes/stew", nil)
		},
		"back from the trash": func(s *shareTestSite) *httptest.ResponseRecorder {
			s.call("owner", http.MethodDelete, "/api/recipes/stew", nil)
			return s.call("owner", http.MethodPost, "/api/recipes/stew/restore", nil)
		},
		"turned off for the site": func(s *shareTestSite) *httptest.ResponseRecorder {
			return s.call("admin", http.MethodPatch, "/api/admin/settings", map[string]bool{"share_links_enabled": false})
		},
	}
	for name, stop := range stops {
		t.Run(name, func(t *testing.T) {
			site := newShareTestSite(t)
			token := site.makeLink()
			if response := stop(site); response.Code >= 300 {
				t.Fatalf("%d %s", response.Code, response.Body)
			}
			site.expectLink(name, token, http.StatusNotFound)
		})
	}
}

func TestPrivateLinkIsSeparateFromVisibilityAndEdits(t *testing.T) {
	site := newShareTestSite(t)
	token := site.makeLink()
	mustExec(t, site.db, `UPDATE instance_settings SET public_instance=1`)
	edit := map[string]any{
		"title": "Better stew", "ingredients": []map[string]string{{"name": "beans"}}, "steps": []map[string]string{{"text": "Simmer"}},
		"version": 1, "visibility": "public", "confirm_public_access": true, "cookbook_ids": []string{"book"},
	}
	if response := site.call("owner", http.MethodPut, "/api/recipes/stew", edit); response.Code != http.StatusOK {
		t.Fatalf("edit = %d %s", response.Code, response.Body)
	}
	site.expectLink("made public but unpublished", token, http.StatusOK)
	if got := site.open("/api/public/recipes/stew", "", "").Code; got != http.StatusNotFound {
		t.Errorf("the link published the recipe: %d", got)
	}
	if body := site.open(sharedRecipeAddress, token, "").Body.String(); !strings.Contains(body, "Better stew") {
		t.Errorf("the link shows an old version: %s", body)
	}
}

func TestPrivateLinksAreOffUntilASiteManagerAllowsThem(t *testing.T) {
	site := newShareTestSite(t)
	if settings, err := readInstanceSettings(testDatabase(t)); err != nil || settings.ShareLinksEnabled {
		t.Fatalf("a new site allows private links: %v", err)
	}
	mustExec(t, site.db, `UPDATE instance_settings SET share_links_enabled=0`)
	if response := site.call("owner", http.MethodPost, "/api/recipes/stew/share-link", nil); response.Code != http.StatusConflict || !strings.Contains(response.Body.String(), "share_links_disabled") {
		t.Errorf("making a link = %d %s", response.Code, response.Body)
	}
	for account, want := range map[string]int{"owner": http.StatusForbidden, "admin": http.StatusOK} {
		if got := site.call(account, http.MethodPatch, "/api/admin/settings", map[string]bool{"share_links_enabled": true}).Code; got != want {
			t.Errorf("%s allowing links = %d, want %d", account, got, want)
		}
	}
	site.makeLink()
}

func TestCopiesAndImportsStartWithoutAPrivateLink(t *testing.T) {
	site := newShareTestSite(t)
	site.makeLink()
	if response := site.call("viewer", http.MethodPost, "/api/recipes/stew/fork", nil); response.Code != http.StatusCreated {
		t.Fatalf("copy = %d %s", response.Code, response.Body)
	}
	exported := site.call("owner", http.MethodGet, "/api/export", nil)
	if exported.Code != http.StatusOK || strings.Contains(exported.Body.String(), "share_link") {
		t.Fatalf("export = %d, or it holds the link", exported.Code)
	}
	var links int
	if err := site.db.QueryRow(`SELECT COUNT(*) FROM recipe_share_links WHERE recipe_id<>'stew'`).Scan(&links); err != nil || links != 0 {
		t.Errorf("%d other recipes got a link, %v", links, err)
	}
	unlisted := recipeInput{Title: "Stew", Visibility: "unlisted"}
	if err := unlisted.validate(); err == nil {
		t.Error("a recipe can still be unlisted")
	}
}
