package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	chefSite        = "https://chef.cookbook-fixture.com"
	chefBookAddress = chefSite + "/cookbook?id=chef-book"
	followerMember  = "member"
	followerAdmin   = "admin"
	followerNobody  = ""
)

// siteTransport carries requests from the following site straight to another
// site's real handler. Setting broken makes the other site misbehave.
type siteTransport struct {
	site     http.Handler
	broken   func(*http.Request) (*http.Response, error)
	statuses []int
}

func (s *siteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if s.broken != nil {
		return s.broken(r)
	}
	if "https://"+r.URL.Host != chefSite {
		return nil, errors.New("unexpected host " + r.URL.Host)
	}
	if r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
		return nil, errors.New("credentials left this site")
	}
	response := httptest.NewRecorder()
	s.site.ServeHTTP(response, r)
	s.statuses = append(s.statuses, response.Code)
	return response.Result(), nil
}

type followSites struct {
	t             *testing.T
	chef, family  *sql.DB
	network       *siteTransport
	familyHandler http.Handler
	cookies       map[string]*http.Cookie
}

func newFollowSites(t *testing.T) *followSites {
	t.Helper()
	chef, family := testDatabase(t), testDatabase(t)
	chefMedia := t.TempDir()
	photo := newID() + ".png"
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chefMedia, photo), encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	mustExec(t, chef, `UPDATE instance_settings SET public_instance=1,site_name='Chef Ana' WHERE id=1;
		INSERT INTO users(id,email,display_name,created_at) VALUES('ana','ana@chef-fixture.com','Ana Account','now');
		INSERT INTO cookbooks(id,owner_id,title,description,visibility,created_at,updated_at) VALUES
			('chef-book','ana','Weeknight pasta','Quick ones','public','now','now'),
			('secret-book','ana','Restaurant secrets','','private','now','now'),
			('unlisted-book','ana','Drafts','','unlisted','now','now')`)
	addChefRecipe(t, chef, "carbonara", "Carbonara", visibilityPublic, "published", "2026-01-03")
	addChefRecipe(t, chef, "pesto", "Pesto", visibilityPublic, "published", "2026-01-02")
	addChefRecipe(t, chef, "private-sauce", "Private sauce", visibilityPrivate, "unpublished", "2026-01-04")
	addChefRecipe(t, chef, "unlisted-sauce", "Unlisted sauce", visibilityUnlisted, "unpublished", "2026-01-04")
	addChefRecipe(t, chef, "draft-sauce", "Draft sauce", visibilityPublic, "unpublished", "2026-01-04")
	addChefRecipe(t, chef, "withdrawn-sauce", "Withdrawn sauce", visibilityPublic, "withdrawn", "2026-01-04")
	addChefRecipe(t, chef, "trashed-sauce", "Trashed sauce", visibilityPublic, "published", "2026-01-04")
	mustExec(t, chef, `UPDATE recipes SET deleted_at='now' WHERE id='trashed-sauce'`)
	mustExec(t, chef, `UPDATE recipes SET image_path=? WHERE id='carbonara'`, photo)

	mustExec(t, family, `INSERT INTO users(id,email,display_name,is_admin,created_at) VALUES
		('admin','admin@family-fixture.com','Admin',1,'now'),('member','member@family-fixture.com','Member',0,'now')`)
	sites := &followSites{t: t, chef: chef, family: family, cookies: map[string]*http.Cookie{}}
	sites.network = &siteTransport{site: handlerWithAuthConfig(chef, testAuth(chef), config{mediaDir: chefMedia})}
	sites.familyHandler = handlerWithAuthConfig(family, testAuth(family), config{followClient: &http.Client{Transport: sites.network}})
	for _, account := range []string{followerAdmin, followerMember} {
		token, _, err := issueSession(family, account)
		if err != nil {
			t.Fatal(err)
		}
		sites.cookies[account] = &http.Cookie{Name: sessionCookie, Value: token}
	}
	return sites
}

func mustExec(t *testing.T, db *sql.DB, query string, args ...any) {
	t.Helper()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func addChefRecipe(t *testing.T, db *sql.DB, id, title string, visible visibility, state, updated string) {
	t.Helper()
	mustExec(t, db, `INSERT INTO recipes(id,owner_id,creator_name,title,description,ingredients_json,steps_json,tags_json,visibility,edit_policy,created_at,updated_at)
		VALUES(?,'ana','Chef Ana',?,'','[{"name":"pasta","quantity":"200 g"}]','[{"text":"Boil","minutes":9,"hands_off":true}]','["quick"]',?,'owner_only','now',?)`, id, title, visible, updated)
	mustExec(t, db, `INSERT INTO recipe_publication_policy(recipe_id,publication_state,federation_mode,index_eligible,updated_at) VALUES(?,?,'off',0,'now')`, id, state)
	mustExec(t, db, `INSERT INTO cookbook_recipes(cookbook_id,recipe_id,added_by,created_at) VALUES('chef-book',?,'ana','now')`, id)
}

func (s *followSites) request(account, method, path, body string) *httptest.ResponseRecorder {
	s.t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	if method != http.MethodGet {
		request.Header.Set("Origin", testAuth(s.family).origin)
		request.Host = strings.TrimPrefix(strings.TrimPrefix(testAuth(s.family).origin, "https://"), "http://")
	}
	if cookie := s.cookies[account]; cookie != nil {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	s.familyHandler.ServeHTTP(response, request)
	return response
}

func (s *followSites) follow() followedCookbook {
	s.t.Helper()
	response := s.request(followerAdmin, http.MethodPost, "/api/following", `{"address":"`+chefBookAddress+`"}`)
	if response.Code != http.StatusCreated {
		s.t.Fatalf("follow = %d %s", response.Code, response.Body)
	}
	var book followedCookbook
	if err := json.Unmarshal(response.Body.Bytes(), &book); err != nil {
		s.t.Fatal(err)
	}
	return book
}

func (s *followSites) read(id string) followedCookbook {
	s.t.Helper()
	response := s.request(followerMember, http.MethodGet, "/api/following/"+id, "")
	var book followedCookbook
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &book) != nil {
		s.t.Fatalf("read followed cookbook = %d %s", response.Code, response.Body)
	}
	return book
}

// check runs the hourly check as it would run at the given time.
func (s *followSites) check(at time.Time) {
	s.t.Helper()
	if err := checkDueFollowedCookbooks(context.Background(), s.family, &http.Client{Transport: s.network}, at); err != nil {
		s.t.Fatal(err)
	}
}

func recipeNews(book followedCookbook) string {
	titles := []string{}
	for _, item := range book.Recipes {
		titles = append(titles, strings.TrimSuffix(item.Title+":"+item.News, ":"))
	}
	return strings.Join(titles, ",")
}

func TestFollowingBringsOnlyPublishedRecipesAndNamesTheirSource(t *testing.T) {
	sites := newFollowSites(t)
	book := sites.follow()
	if got := recipeNews(book); got != "Carbonara,Pesto" {
		t.Fatalf("followed recipes = %q, want only the two published ones", got)
	}
	if book.Title != "Weeknight pasta" || book.SiteName != "Chef Ana" || book.SiteHost != "chef.cookbook-fixture.com" || book.SourceURL != chefBookAddress || book.OfferedRecipeCount != 2 || book.State != "ok" {
		t.Fatalf("followed cookbook = %+v", book)
	}
	feed := httptest.NewRecorder()
	sites.network.site.ServeHTTP(feed, httptest.NewRequest(http.MethodGet, "/api/public/cookbooks/chef-book/feed", nil))
	for _, private := range []string{"sauce", "ana@", "Ana Account", "owner_id", "edit_policy"} {
		if strings.Contains(feed.Body.String(), private) {
			t.Fatalf("feed contains %q: %s", private, feed.Body)
		}
	}
	recipe := sites.request(followerMember, http.MethodGet, "/api/following/"+book.ID+"/recipes/carbonara", "")
	var item publicRecipeDetail
	if recipe.Code != http.StatusOK || json.Unmarshal(recipe.Body.Bytes(), &item) != nil {
		t.Fatalf("followed recipe = %d %s", recipe.Code, recipe.Body)
	}
	if item.CreatorName != "Chef Ana" || item.Ingredients[0].Quantity != "200 g" || item.Steps[0].Minutes != 9 || !item.Steps[0].HandsOff {
		t.Fatalf("followed recipe lost content: %+v", item)
	}
	photo := sites.request(followerMember, http.MethodGet, item.Image, "")
	if photo.Code != http.StatusOK || photo.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("followed photo = %d %v", photo.Code, photo.Header())
	}
	var local int
	if err := sites.family.QueryRow(`SELECT COUNT(*) FROM recipes`).Scan(&local); err != nil || local != 0 {
		t.Fatalf("followed recipes were mixed into the family's own: %d %v", local, err)
	}
}

func TestSiteOffersNothingToFollowUnlessItAndTheCookbookArePublic(t *testing.T) {
	sites := newFollowSites(t)
	feedStatus := func(id string) int {
		response := httptest.NewRecorder()
		sites.network.site.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/api/public/cookbooks/"+id+"/feed", nil))
		return response.Code
	}
	for _, id := range []string{"secret-book", "unlisted-book", "missing"} {
		if got := feedStatus(id); got != http.StatusNotFound {
			t.Errorf("feed of %s = %d, want 404", id, got)
		}
	}
	mustExec(t, sites.chef, `UPDATE instance_settings SET public_instance=0 WHERE id=1`)
	if got := feedStatus("chef-book"); got != http.StatusNotFound {
		t.Errorf("feed on a private site = %d, want 404", got)
	}
	response := sites.request(followerAdmin, http.MethodPost, "/api/following", `{"address":"`+chefBookAddress+`"}`)
	if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "cookbook_not_offered") {
		t.Fatalf("following a private site = %d %s", response.Code, response.Body)
	}
}

func TestFollowedCookbookPicksUpNewChangedAndWithdrawnRecipes(t *testing.T) {
	sites := newFollowSites(t)
	book := sites.follow()
	start := time.Now()

	sites.check(start.Add(30 * time.Minute))
	if got := len(sites.network.statuses); got != 1 {
		t.Fatalf("site was asked %d times within the hour, want 1", got)
	}
	sites.check(start.Add(2 * time.Hour))
	if got := sites.network.statuses[len(sites.network.statuses)-1]; got != http.StatusNotModified {
		t.Fatalf("unchanged cookbook answered %d, want 304", got)
	}
	if got := recipeNews(sites.read(book.ID)); got != "Carbonara,Pesto" {
		t.Fatalf("after an unchanged check = %q", got)
	}

	// Publishing again without editing raises the version but changes nothing a cook sees.
	mustExec(t, sites.chef, `UPDATE recipes SET version=version+1,updated_at='2026-02-01' WHERE id='carbonara'`)
	sites.check(start.Add(4 * time.Hour))
	if got := recipeNews(sites.read(book.ID)); got != "Carbonara,Pesto" {
		t.Fatalf("after republishing = %q", got)
	}

	addChefRecipe(t, sites.chef, "ragu", "Ragu", visibilityPublic, "published", "2026-02-03")
	mustExec(t, sites.chef, `UPDATE recipes SET title='Pesto with peas',version=version+1,updated_at='2026-02-02' WHERE id='pesto'`)
	sites.check(start.Add(6 * time.Hour))
	changed := sites.read(book.ID)
	if got := recipeNews(changed); got != "Ragu:new,Pesto with peas:changed,Carbonara" || changed.NewsCount != 2 {
		t.Fatalf("after changes = %q news=%d", got, changed.NewsCount)
	}
	later, err := readFollowedCookbook(context.Background(), sites.family, book.ID, start.Add(20*24*time.Hour))
	if err != nil || recipeNews(later) != "Ragu,Pesto with peas,Carbonara" || later.NewsCount != 0 {
		t.Fatalf("three weeks later = %q %d %v", recipeNews(later), later.NewsCount, err)
	}

	mustExec(t, sites.chef, `UPDATE recipes SET visibility='private' WHERE id='pesto'`)
	sites.check(start.Add(8 * time.Hour))
	if got := recipeNews(sites.read(book.ID)); got != "Ragu:new,Carbonara" {
		t.Fatalf("after one recipe was made private = %q", got)
	}

	mustExec(t, sites.chef, `UPDATE cookbooks SET visibility='private' WHERE id='chef-book'`)
	sites.check(start.Add(10 * time.Hour))
	if gone := sites.read(book.ID); gone.State != "withdrawn" || len(gone.Recipes) != 0 {
		t.Fatalf("after the cookbook was made private = %+v", gone)
	}
	if response := sites.request(followerMember, http.MethodGet, "/api/following/"+book.ID+"/recipes/ragu", ""); response.Code != http.StatusNotFound {
		t.Fatalf("withdrawn recipe = %d, want 404", response.Code)
	}

	mustExec(t, sites.chef, `UPDATE cookbooks SET visibility='public' WHERE id='chef-book'`)
	sites.check(start.Add(12 * time.Hour))
	if back := sites.read(book.ID); back.State != "ok" || len(back.Recipes) != 2 {
		t.Fatalf("after the cookbook came back = %+v", back)
	}
}

func TestFollowedRecipesSurviveTheOtherSiteBeingBroken(t *testing.T) {
	sites := newFollowSites(t)
	book := sites.follow()
	answer := func(status int, body string) func(*http.Request) (*http.Response, error) {
		return func(*http.Request) (*http.Response, error) {
			response := httptest.NewRecorder()
			response.WriteHeader(status)
			response.Body.WriteString(body)
			return response.Result(), nil
		}
	}
	for name, broken := range map[string]func(*http.Request) (*http.Response, error){
		"offline":        func(*http.Request) (*http.Response, error) { return nil, errors.New("no route") },
		"404 page":       answer(http.StatusNotFound, "<h1>Not found</h1>"),
		"redirect":       answer(http.StatusFound, ""),
		"other JSON":     answer(http.StatusOK, `{"recipes":[]}`),
		"another book":   answer(http.StatusOK, `{"format":"cookbook-feed","version":1,"cookbook":{"id":"other","title":"Other"},"recipes":[]}`),
		"future version": answer(http.StatusOK, `{"format":"cookbook-feed","version":2,"cookbook":{"id":"chef-book","title":"Pasta"},"recipes":[]}`),
		"too large":      answer(http.StatusOK, strings.Repeat(" ", maxFollowFeedBytes+1)),
	} {
		sites.network.broken = broken
		response := sites.request(followerAdmin, http.MethodPost, "/api/following/"+book.ID+"/check", "")
		if response.Code != http.StatusOK {
			t.Fatalf("%s: check = %d %s", name, response.Code, response.Body)
		}
		if after := sites.read(book.ID); after.State != "unreachable" || recipeNews(after) != "Carbonara,Pesto" {
			t.Errorf("%s: state=%s recipes=%q", name, after.State, recipeNews(after))
		}
	}
	sites.network.broken = nil
	sites.request(followerAdmin, http.MethodPost, "/api/following/"+book.ID+"/check", "")
	if after := sites.read(book.ID); after.State != "ok" {
		t.Fatalf("state after recovery = %s", after.State)
	}
}

func TestOnlySiteManagersChooseWhatIsFollowedAndOnlyMembersRead(t *testing.T) {
	sites := newFollowSites(t)
	add := `{"address":"` + chefBookAddress + `"}`
	if got := sites.request(followerMember, http.MethodPost, "/api/following", add).Code; got != http.StatusForbidden {
		t.Errorf("member follows = %d, want 403", got)
	}
	if got := len(sites.network.statuses); got != 0 {
		t.Errorf("a refused request still contacted the other site %d times", got)
	}
	book := sites.follow()
	path := "/api/following/" + book.ID
	if got := sites.request(followerAdmin, http.MethodPost, "/api/following", add).Code; got != http.StatusConflict {
		t.Errorf("following twice = %d, want 409", got)
	}
	for _, read := range []string{"/api/following", path, path + "/recipes/carbonara", path + "/recipes/carbonara/image"} {
		if got := sites.request(followerMember, http.MethodGet, read, "").Code; got != http.StatusOK {
			t.Errorf("member reads %s = %d, want 200", read, got)
		}
		if got := sites.request(followerNobody, http.MethodGet, read, "").Code; got != http.StatusUnauthorized {
			t.Errorf("signed-out visitor reads %s = %d, want 401", read, got)
		}
	}
	for method, target := range map[string]string{http.MethodPost: path + "/check", http.MethodDelete: path} {
		if got := sites.request(followerMember, method, target, "").Code; got != http.StatusForbidden {
			t.Errorf("member %s %s = %d, want 403", method, target, got)
		}
	}
	if got := sites.request(followerAdmin, http.MethodDelete, path, "").Code; got != http.StatusNoContent {
		t.Fatalf("unfollow = %d", got)
	}
	var left int
	if err := sites.family.QueryRow(`SELECT COUNT(*) FROM followed_recipes`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("recipes left after unfollowing = %d %v", left, err)
	}
	if got := sites.request(followerMember, http.MethodGet, path, "").Code; got != http.StatusNotFound {
		t.Errorf("unfollowed cookbook = %d, want 404", got)
	}
}

func TestFollowAddressMustNameACookbookOnAPublicSite(t *testing.T) {
	for _, address := range []string{chefBookAddress, "chef.cookbook-fixture.com/cookbook?id=chef-book", " " + chefSite + "/cookbook.html?id=chef-book&return_q=x "} {
		if origin, id, err := parseFollowAddress(address); err != nil || origin != chefSite || id != "chef-book" {
			t.Errorf("%q = %q %q %v", address, origin, id, err)
		}
	}
	for _, address := range []string{"", chefSite, chefSite + "/recipe?id=x", chefSite + "/cookbook", chefSite + "/cookbook?id=../../x", "http://chef.cookbook-fixture.com/cookbook?id=x", "https://localhost/cookbook?id=x", "https://127.0.0.1/cookbook?id=x", "https://chef.cookbook-fixture.com:8443/cookbook?id=x", "https://user@chef.cookbook-fixture.com/cookbook?id=x"} {
		if _, _, err := parseFollowAddress(address); err == nil {
			t.Errorf("%q was accepted", address)
		}
	}
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	if response, err := buildFollowClient().Get(strings.Replace(server.URL, "127.0.0.1", "localhost", 1)); err == nil || !strings.Contains(err.Error(), "non-public") {
		if response != nil {
			response.Body.Close()
		}
		t.Fatalf("follow client reached this computer's own network: %v", err)
	}
}

func TestUnusableRecipeInAFeedDoesNotBlockTheOthers(t *testing.T) {
	good := `{"id":"good","title":"Good","ingredients":[],"steps":[],"tags":[]}`
	body := `{"format":"cookbook-feed","version":1,"cookbook":{"id":"b","title":"B"},"recipes":[
		{"id":"../x","title":"Bad id"},{"id":"no-title"},{"id":"slow","title":"Slow","steps":[{"text":"Wait","minutes":-5}]},` + good + `,` + good + `]}`
	feed, err := decodeFollowFeed([]byte(body), "b")
	if err != nil || len(feed.recipes) != 1 || feed.recipes[0].ID != "good" {
		t.Fatalf("feed = %+v %v", feed.recipes, err)
	}
}

func TestSavedCopyOfAFollowedRecipeIsTheReadersOwnAndCreditsTheCook(t *testing.T) {
	sites := newFollowSites(t)
	book := sites.follow()
	copyPath := "/api/following/" + book.ID + "/recipes/carbonara/copy"
	if got := sites.request(followerNobody, http.MethodPost, copyPath, "").Code; got != http.StatusUnauthorized {
		t.Fatalf("signed-out visitor copies = %d, want 401", got)
	}
	response := sites.request(followerMember, http.MethodPost, copyPath, "")
	var saved recipe
	if response.Code != http.StatusCreated || json.Unmarshal(response.Body.Bytes(), &saved) != nil {
		t.Fatalf("copy = %d %s", response.Code, response.Body)
	}
	if saved.Title != "Carbonara" || saved.CreatorName != "Chef Ana" || saved.SourceRecipeID != chefSite+"/recipe?id=carbonara" ||
		saved.OwnerID != followerMember || saved.Visibility != visibilityPrivate || !saved.CanEdit || saved.Steps[0].Minutes != 9 {
		t.Fatalf("saved copy = %+v", saved)
	}
	if got := sites.request(followerAdmin, http.MethodGet, "/api/recipes/"+saved.ID, "").Code; got != http.StatusNotFound {
		t.Errorf("administrator reads a member's private copy = %d, want 404", got)
	}
	created := sites.request(followerMember, http.MethodPost, "/api/menus", `{"title":"Sunday","note":""}`)
	var menu struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(created.Body.Bytes(), &menu) != nil || menu.ID == "" {
		t.Fatalf("create menu = %d %s", created.Code, created.Body)
	}
	entry := sites.request(followerMember, http.MethodPost, "/api/menus/"+menu.ID+"/entries", `{"version":1,"recipe_id":"`+saved.ID+`","label":"Main","note":"","serving_note":""}`)
	if entry.Code != http.StatusCreated {
		t.Errorf("menu with the copy = %d %s", entry.Code, entry.Body)
	}

	// The copy outlives the original, and moves with its owner's export.
	mustExec(t, sites.chef, `UPDATE cookbooks SET visibility='private' WHERE id='chef-book'`)
	sites.check(time.Now().Add(2 * time.Hour))
	if got := sites.request(followerMember, http.MethodPost, copyPath, "").Code; got != http.StatusNotFound {
		t.Errorf("copying a withdrawn recipe = %d, want 404", got)
	}
	if got := sites.request(followerMember, http.MethodGet, "/api/recipes/"+saved.ID, "").Code; got != http.StatusOK {
		t.Errorf("copy after the original was withdrawn = %d", got)
	}
	longSource := "https://" + strings.Repeat("a", 60) + ".cookbook-fixture.com/recipe?id=" + newID()
	mustExec(t, sites.family, `UPDATE recipes SET source_recipe_id=? WHERE id=?`, longSource, saved.ID)
	exported := sites.request(followerMember, http.MethodGet, "/api/export", "")
	imported := sites.request(followerAdmin, http.MethodPost, "/api/import", exported.Body.String())
	var source string
	if err := sites.family.QueryRow(`SELECT source_recipe_id FROM recipes WHERE owner_id='admin'`).Scan(&source); err != nil || source != longSource {
		t.Fatalf("imported copy source=%q err=%v import=%d %s", source, err, imported.Code, imported.Body)
	}
}
