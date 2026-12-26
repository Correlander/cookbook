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
	"reflect"
	"slices"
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
	mustExec(t, db, `INSERT INTO recipe_publication_policy(recipe_id,publication_state,updated_at) VALUES(?,?,'now')`, id, state)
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

const chefBookChoice = `"cookbook_ids":["chef-book"],"recipe_ids":[]`

// follow follows the chef's one public cookbook.
func (s *followSites) follow() followedSite {
	s.t.Helper()
	return s.choose(chefBookChoice)
}

func (s *followSites) choose(choices string) followedSite {
	s.t.Helper()
	response := s.request(followerAdmin, http.MethodPut, "/api/following", `{"address":"`+chefSite+`",`+choices+`}`)
	var site followedSite
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &site) != nil {
		s.t.Fatalf("choose %s = %d %s", choices, response.Code, response.Body)
	}
	return site
}

func (s *followSites) look(address string) siteOffer {
	s.t.Helper()
	response := s.request(followerAdmin, http.MethodPost, "/api/following/look", `{"address":"`+address+`"}`)
	var offer siteOffer
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &offer) != nil {
		s.t.Fatalf("look at %s = %d %s", address, response.Code, response.Body)
	}
	return offer
}

func (s *followSites) catalogue() *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	s.network.site.ServeHTTP(response, httptest.NewRequest(http.MethodGet, catalogueAddress, nil))
	return response
}

func (s *followSites) read(id string) followedSite {
	s.t.Helper()
	response := s.request(followerMember, http.MethodGet, "/api/following/"+id, "")
	var site followedSite
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &site) != nil {
		s.t.Fatalf("read followed site = %d %s", response.Code, response.Body)
	}
	return site
}

// check runs the hourly check as it would run at the given time.
func (s *followSites) check(at time.Time) {
	s.t.Helper()
	if err := checkDueFollowedSites(context.Background(), s.family, &http.Client{Transport: s.network}, at); err != nil {
		s.t.Fatal(err)
	}
}

func recipeNews(site followedSite) string {
	titles := []string{}
	for _, item := range site.Recipes {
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
	if len(book.Cookbooks) != 1 || book.Cookbooks[0].Title != "Weeknight pasta" || book.SiteName != "Chef Ana" || book.SiteHost != "chef.cookbook-fixture.com" || book.OfferedRecipeCount != 2 || book.State != "ok" {
		t.Fatalf("followed site = %+v", book)
	}
	list := sites.catalogue()
	for _, private := range []string{"sauce", "secret", "ana@", "Ana Account", "owner_id", "edit_policy"} {
		if strings.Contains(list.Body.String(), private) {
			t.Fatalf("catalogue contains %q: %s", private, list.Body)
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
	list := sites.catalogue().Body.String()
	for _, hidden := range []string{"secret-book", "unlisted-book", "Drafts"} {
		if strings.Contains(list, hidden) {
			t.Errorf("catalogue names %s", hidden)
		}
	}
	site := sites.choose(`"cookbook_ids":["secret-book","unlisted-book"],"recipe_ids":["private-sauce","draft-sauce"]`)
	if len(site.Cookbooks) != 0 || len(site.Recipes) != 0 {
		t.Errorf("following things that aren't public brought %+v", site)
	}
	mustExec(t, sites.chef, `UPDATE instance_settings SET public_instance=0 WHERE id=1`)
	if got := sites.catalogue().Code; got != http.StatusNotFound {
		t.Errorf("catalogue of a private site = %d, want 404", got)
	}
	for method, path := range map[string]string{http.MethodPost: "/api/following/look", http.MethodPut: "/api/following"} {
		choice := ""
		if method == http.MethodPut {
			choice = "," + chefBookChoice
		}
		response := sites.request(followerAdmin, method, path, `{"address":"`+chefBookAddress+`"`+choice+`}`)
		if response.Code != http.StatusUnprocessableEntity || !strings.Contains(response.Body.String(), "not_offered") {
			t.Fatalf("%s %s for a private site = %d %s", method, path, response.Code, response.Body)
		}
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
	later, err := readFollowedSite(context.Background(), sites.family, book.ID, start.Add(20*24*time.Hour))
	if err != nil || recipeNews(*later) != "Ragu,Pesto with peas,Carbonara" || later.NewsCount != 0 {
		t.Fatalf("three weeks later = %q %d %v", recipeNews(*later), later.NewsCount, err)
	}

	mustExec(t, sites.chef, `UPDATE recipes SET visibility='private' WHERE id='pesto'`)
	sites.check(start.Add(8 * time.Hour))
	if got := recipeNews(sites.read(book.ID)); got != "Ragu:new,Carbonara" {
		t.Fatalf("after one recipe was made private = %q", got)
	}

	mustExec(t, sites.chef, `UPDATE cookbooks SET visibility='private' WHERE id='chef-book'`)
	sites.check(start.Add(10 * time.Hour))
	if gone := sites.read(book.ID); gone.State != "ok" || len(gone.Recipes) != 0 || len(gone.Cookbooks) != 0 {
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

	mustExec(t, sites.chef, `UPDATE instance_settings SET public_instance=0 WHERE id=1`)
	sites.check(start.Add(14 * time.Hour))
	if gone := sites.read(book.ID); gone.State != "withdrawn" || len(gone.Recipes) != 0 || len(gone.Cookbooks) != 0 {
		t.Fatalf("after the site was made private = %+v", gone)
	}
	mustExec(t, sites.chef, `UPDATE instance_settings SET public_instance=1 WHERE id=1`)
	sites.check(start.Add(16 * time.Hour))
	if back := sites.read(book.ID); back.State != "ok" || len(back.Recipes) != 2 {
		t.Fatalf("after the site came back = %+v", back)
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
		"a blog's feed":  answer(http.StatusOK, `{"version":"https://jsonfeed.org/version/1.1","title":"Blog","items":[]}`),
		"future version": answer(http.StatusOK, `{"version":"https://jsonfeed.org/version/2","title":"Chef Ana","_cookbook":{"cookbooks":[]},"items":[]}`),
		"too large":      answer(http.StatusOK, strings.Repeat(" ", maxCatalogueRead+1)),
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
	address := `{"address":"` + chefBookAddress + `"`
	choice := address + "," + chefBookChoice + "}"
	for account, want := range map[string]int{followerMember: http.StatusForbidden, followerNobody: http.StatusUnauthorized} {
		if got := sites.request(account, http.MethodPut, "/api/following", choice).Code; got != want {
			t.Errorf("%q follows = %d, want %d", account, got, want)
		}
		if got := sites.request(account, http.MethodPost, "/api/following/look", address+"}").Code; got != want {
			t.Errorf("%q looks at a site = %d, want %d", account, got, want)
		}
	}
	if got := len(sites.network.statuses); got != 0 {
		t.Errorf("a refused request still contacted the other site %d times", got)
	}
	book := sites.follow()
	path := "/api/following/" + book.ID
	if again := sites.follow(); again.ID != book.ID {
		t.Errorf("following twice made a second entry: %s and %s", book.ID, again.ID)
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
	if err := sites.family.QueryRow(`SELECT (SELECT COUNT(*) FROM followed_recipes)+(SELECT COUNT(*) FROM followed_cookbooks)+(SELECT COUNT(*) FROM followed_choices)`).Scan(&left); err != nil || left != 0 {
		t.Fatalf("recipes left after unfollowing = %d %v", left, err)
	}
	if got := sites.request(followerMember, http.MethodGet, path, "").Code; got != http.StatusNotFound {
		t.Errorf("unfollowed cookbook = %d, want 404", got)
	}
}

func TestFollowAddressMustNameAPublicSite(t *testing.T) {
	for address, want := range map[string]string{
		chefBookAddress: "chef-book/",
		"chef.cookbook-fixture.com/cookbook?id=chef-book":          "chef-book/",
		" " + chefSite + "/cookbook.html?id=chef-book&return_q=x ": "chef-book/",
		chefSite + "/recipe?id=pesto":                              "/pesto",
		chefSite:                                                   "/",
		"chef.cookbook-fixture.com":                                "/",
		chefSite + "/discover":                                     "/",
		chefSite + "/cookbook":                                     "/",
		chefSite + "/cookbook?id=../../x":                          "/",
	} {
		origin, meant, err := parseFollowAddress(address)
		if got := strings.Join(meant.CookbookIDs, ",") + "/" + strings.Join(meant.RecipeIDs, ","); err != nil || origin != chefSite || got != want {
			t.Errorf("%q = %q %q %v, want %q", address, origin, got, err, want)
		}
	}
	for _, address := range []string{"", "a chef", "http://chef.cookbook-fixture.com/cookbook?id=x", "https://localhost/cookbook?id=x", "https://127.0.0.1/cookbook?id=x", "https://chef.cookbook-fixture.com:8443/cookbook?id=x", "https://user@chef.cookbook-fixture.com/cookbook?id=x"} {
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

func TestUnusableRecipeInACatalogueDoesNotBlockTheOthers(t *testing.T) {
	entry := func(id, recipe string) string {
		return `{"_cookbook":{"recipe_id":"` + id + `","cookbook_ids":[],"recipe":` + recipe + `}}`
	}
	good := entry("good", `{"name":"Good"}`)
	body := `{"version":"https://jsonfeed.org/version/1.1","title":"S","_cookbook":{"cookbooks":[{"id":"../b","title":"Bad id"},{"id":"b","title":"B"}]},"items":[` + strings.Join([]string{
		entry("../x", `{"name":"Bad id"}`), entry("no-title", `{}`), `{"id":"plain blog post"}`,
		entry("slow", `{"name":"Slow","recipeInstructions":[{"text":"Wait","cookbookMinutes":-5}]}`),
		entry("odd-time", `{"name":"Odd","cookTime":"P1D"}`), good, good,
	}, ",") + `]}`
	offered, err := decodeCatalogue([]byte(body))
	if err != nil || len(offered.recipes) != 1 || offered.recipes[0].ID != "good" || len(offered.books) != 1 || offered.books[0].ID != "b" {
		t.Fatalf("catalogue = %+v %v", offered, err)
	}
}

func TestFollowedRecipeArrivesExactlyAsItsCookWroteIt(t *testing.T) {
	sites := newFollowSites(t)
	mustExec(t, sites.chef, `UPDATE recipes SET title='Tom & "Jerry" <b>',description='Two
lines',ingredients_json='[{"name":"flour","quantity":"1 1/2 cups","notes":"sifted, twice"},{"name":"salt"}]',
		steps_json='[{"text":"Mix","minutes":5},{"text":"Rest","minutes":60,"hands_off":true},{"text":"Eat"}]',tags_json='["quick, easy","rye"]',servings=8,prep_time_minutes=95,cook_time_minutes=5 WHERE id='carbonara'`)
	site := sites.follow()
	response := sites.request(followerMember, http.MethodGet, "/api/following/"+site.ID+"/recipes/carbonara", "")
	var got publicRecipeDetail
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &got) != nil {
		t.Fatalf("followed recipe = %d %s", response.Code, response.Body)
	}
	want, err := readPublicRecipe(context.Background(), sites.chef, "carbonara")
	if err != nil {
		t.Fatal(err)
	}
	got.Image, want.Image = "", ""
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("followed recipe\n%+v\nwant\n%+v", got, want)
	}
}

// The chef also shares a bread cookbook, and a recipe that is in no cookbook.
func shareMoreRecipes(t *testing.T, sites *followSites) {
	t.Helper()
	mustExec(t, sites.chef, `INSERT INTO cookbooks(id,owner_id,title,description,visibility,created_at,updated_at) VALUES('bread-book','ana','Bread at home','','public','now','now')`)
	addChefRecipe(t, sites.chef, "rye", "Rye", visibilityPublic, "published", "2026-01-01")
	addChefRecipe(t, sites.chef, "focaccia", "Focaccia", visibilityPublic, "published", "2025-12-31")
	addChefRecipe(t, sites.chef, "lemons", "Preserved lemons", visibilityPublic, "published", "2025-12-30")
	mustExec(t, sites.chef, `UPDATE cookbook_recipes SET cookbook_id='bread-book' WHERE recipe_id IN ('rye','focaccia');
		UPDATE cookbook_recipes SET cookbook_id='secret-book' WHERE recipe_id='lemons'`)
}

func TestSiteManagersChooseEverythingCookbooksOrSingleRecipes(t *testing.T) {
	sites := newFollowSites(t)
	shareMoreRecipes(t, sites)
	offer := sites.look(chefSite + "/recipe?id=rye")
	if offer.SiteHost != "chef.cookbook-fixture.com" || offer.FollowID != "" || len(offer.Recipes) != 5 || len(offer.Cookbooks) != 2 || offer.Cookbooks[0].Title != "Bread at home" {
		t.Fatalf("offer = %+v", offer)
	}
	if !slices.Equal(offer.Choices.RecipeIDs, []string{"rye"}) || len(offer.Choices.CookbookIDs) != 0 {
		t.Fatalf("a recipe's address ticked %+v", offer.Choices)
	}
	for _, item := range offer.Recipes {
		if item.ID == "lemons" && len(item.CookbookIDs) != 0 {
			t.Fatalf("the offer names a private cookbook: %+v", item)
		}
	}
	if response := sites.request(followerAdmin, http.MethodGet, "/api/following", ""); !strings.Contains(response.Body.String(), `"sites":[]`) {
		t.Fatalf("looking alone followed something: %s", response.Body)
	}

	start := time.Now()
	site := sites.choose(`"cookbook_ids":["chef-book"],"recipe_ids":["rye"]`)
	if got := recipeNews(site); got != "Carbonara,Pesto,Rye" || len(site.Cookbooks) != 1 || site.Cookbooks[0].RecipeCount != 2 || site.Others.RecipeCount != 1 {
		t.Fatalf("a cookbook and a recipe = %q %+v", got, site)
	}
	addChefRecipe(t, sites.chef, "ragu", "Ragu", visibilityPublic, "published", "2026-02-03")
	addChefRecipe(t, sites.chef, "bagels", "Bagels", visibilityPublic, "published", "2026-02-02")
	mustExec(t, sites.chef, `UPDATE cookbook_recipes SET cookbook_id='bread-book' WHERE recipe_id='bagels';
		UPDATE recipes SET title='Seeded rye',updated_at='2026-02-01' WHERE id='rye'`)
	sites.check(start.Add(2 * time.Hour))
	if got := recipeNews(sites.read(site.ID)); got != "Ragu:new,Seeded rye:changed,Carbonara,Pesto" {
		t.Fatalf("after new recipes in both cookbooks = %q", got)
	}

	offer = sites.look(chefSite)
	if offer.FollowID != site.ID || !slices.Equal(offer.Choices.CookbookIDs, []string{"chef-book"}) || !slices.Equal(offer.Choices.RecipeIDs, []string{"rye"}) {
		t.Fatalf("choices when looking again = %+v", offer)
	}
	// What arrives because someone ticked it isn't news. What was news still is.
	site = sites.choose(`"everything":true,"cookbook_ids":[],"recipe_ids":[]`)
	if got := recipeNews(site); got != "Ragu:new,Bagels,Seeded rye:changed,Carbonara,Pesto,Focaccia,Preserved lemons" || site.Others.RecipeCount != 1 || len(site.Cookbooks) != 2 {
		t.Fatalf("everything = %q %+v", got, site)
	}
	site = sites.choose(`"cookbook_ids":[],"recipe_ids":["lemons"]`)
	if got := recipeNews(site); got != "Preserved lemons" || site.Everything || site.OfferedRecipeCount != 7 {
		t.Fatalf("one recipe = %q %+v", got, site)
	}
	if response := sites.request(followerAdmin, http.MethodPut, "/api/following", `{"address":"`+chefSite+`","cookbook_ids":[],"recipe_ids":[]}`); response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), "nothing_chosen") {
		t.Fatalf("choosing nothing = %d %s", response.Code, response.Body)
	}
}

func TestCatalogueIsAJSONFeedThatCarriesEachRecipesPageData(t *testing.T) {
	sites := newFollowSites(t)
	response := sites.catalogue()
	if got := response.Header().Get("Content-Type"); response.Code != http.StatusOK || !strings.HasPrefix(got, "application/feed+json") {
		t.Fatalf("catalogue = %d %q", response.Code, got)
	}
	var list struct {
		Version, Title string
		Items          []struct {
			ID, URL, Title string
			ContentText    string `json:"content_text"`
			Cookbook       struct {
				Recipe json.RawMessage `json:"recipe"`
			} `json:"_cookbook"`
		}
	}
	if err := json.Unmarshal(response.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if list.Version != "https://jsonfeed.org/version/1.1" || list.Title != "Chef Ana" || len(list.Items) != 2 {
		t.Fatalf("catalogue = %+v", list)
	}
	for _, item := range list.Items {
		if item.ID == "" || item.ContentText == "" || !strings.Contains(item.URL, "/recipe?id=") {
			t.Errorf("item lacks what JSON Feed requires: %+v", item)
		}
		page := httptest.NewRecorder()
		_, id, _ := strings.Cut(item.URL, "?id=")
		sites.network.site.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/api/public/recipe-page-data?id="+id, nil))
		if !strings.Contains(page.Body.String(), string(item.Cookbook.Recipe)) {
			t.Errorf("%s differs between its page and the catalogue:\n%s\n%s", id, page.Body, item.Cookbook.Recipe)
		}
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

// shareBigArchive gives the chef more newer public recipes than one page of the
// catalogue holds. They are in no cookbook.
func shareBigArchive(t *testing.T, sites *followSites, count int) {
	t.Helper()
	mustExec(t, sites.chef, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<?)
		INSERT INTO recipes(id,owner_id,creator_name,title,visibility,edit_policy,created_at,updated_at)
		SELECT printf('archive-%05d',i),'ana','Chef Ana',printf('Archive %05d',i),'public','owner_only',printf('now+%05d',i/3),'2026-03-01' FROM n`, count)
	mustExec(t, sites.chef, `INSERT INTO recipe_publication_policy(recipe_id,publication_state,updated_at) SELECT id,'published','now' FROM recipes WHERE id LIKE 'archive-%'`)
}

func TestFollowedRecipesStayWhenTheSiteOutgrowsOnePage(t *testing.T) {
	sites := newFollowSites(t)
	shareMoreRecipes(t, sites)
	start := time.Now()
	site := sites.choose(`"cookbook_ids":["chef-book"],"recipe_ids":["rye"]`)
	shareBigArchive(t, sites, 2*catalogueMaxRecipes)

	sites.check(start.Add(2 * time.Hour))
	if got := recipeNews(sites.read(site.ID)); got != "Carbonara,Pesto,Rye" {
		t.Fatalf("after the site grew = %q", got)
	}
	mustExec(t, sites.chef, `UPDATE recipes SET title='Seeded rye' WHERE id='rye'; UPDATE recipes SET visibility='private' WHERE id='pesto'`)
	sites.check(start.Add(4 * time.Hour))
	if got := recipeNews(sites.read(site.ID)); got != "Carbonara,Seeded rye:changed" {
		t.Fatalf("after one recipe changed and one was taken back = %q", got)
	}

	offer := sites.look(chefSite + "/recipe?id=focaccia")
	if want := 2*catalogueMaxRecipes + 4; len(offer.Recipes) != want || !slices.Equal(offer.Choices.RecipeIDs, []string{"rye", "focaccia"}) {
		t.Fatalf("offer = %d recipes, ticked %v, want %d", len(offer.Recipes), offer.Choices.RecipeIDs, want)
	}
	if everything := sites.choose(`"everything":true,"cookbook_ids":[],"recipe_ids":[]`); everything.RecipeCount != len(offer.Recipes) {
		t.Fatalf("following everything brought %d of %d recipes", everything.RecipeCount, len(offer.Recipes))
	}
}

func TestAnInterruptedOrOddCatalogueTakesNothingAway(t *testing.T) {
	sites := newFollowSites(t)
	site := sites.follow()
	shareBigArchive(t, sites, catalogueMaxRecipes)
	normal := &siteTransport{site: sites.network.site}
	onLaterPages := func(answer func(*http.Request) (*http.Response, error)) func(*http.Request) (*http.Response, error) {
		return func(r *http.Request) (*http.Response, error) {
			if r.URL.Query().Has("after") {
				return answer(r)
			}
			return normal.RoundTrip(r)
		}
	}
	page := func(next string) func(*http.Request) (*http.Response, error) {
		return func(r *http.Request) (*http.Response, error) {
			if "https://"+r.URL.Host != chefSite {
				t.Errorf("a next page led to %s", r.URL)
			}
			response := httptest.NewRecorder()
			_ = json.NewEncoder(response).Encode(catalogue{Version: catalogueVersion, Title: "Chef Ana", NextURL: next, Cookbook: catalogueSite{Cookbooks: []catalogueBook{}}})
			return response.Result(), nil
		}
	}
	for name, broken := range map[string]func(*http.Request) (*http.Response, error){
		"connection lost":   func(*http.Request) (*http.Response, error) { return nil, errors.New("connection lost") },
		"endless pages":     page("https://elsewhere.cookbook-fixture.com" + catalogueAddress + "?after=x"),
		"no place to go on": page(chefSite + catalogueAddress),
	} {
		sites.network.broken = onLaterPages(broken)
		sites.request(followerAdmin, http.MethodPost, "/api/following/"+site.ID+"/check", "")
		if after := sites.read(site.ID); after.State != "unreachable" || recipeNews(after) != "Carbonara,Pesto" {
			t.Errorf("%s: state=%s recipes=%q", name, after.State, recipeNews(after))
		}
	}

	// The cook saves a recipe from the second page while the first is being read.
	sites.network.broken = onLaterPages(func(r *http.Request) (*http.Response, error) {
		mustExec(t, sites.chef, `UPDATE recipes SET title='Pesto with peas',updated_at='2027-01-01' WHERE id='pesto'`)
		return normal.RoundTrip(r)
	})
	sites.request(followerAdmin, http.MethodPost, "/api/following/"+site.ID+"/check", "")
	if after := sites.read(site.ID); after.State != "ok" || recipeNews(after) != "Pesto with peas:changed,Carbonara" {
		t.Errorf("edited halfway: state=%s recipes=%q", after.State, recipeNews(after))
	}
}

func TestEveryPageOfTheCatalogueKeepsItsLimitsAndHidesWhatIsPrivate(t *testing.T) {
	sites := newFollowSites(t)
	shareBigArchive(t, sites, 40)
	mustExec(t, sites.chef, `UPDATE recipes SET ingredients_json=json_array(json_object('name',printf('%.*c',500000,'x'))) WHERE id LIKE 'archive-%'`)
	seen, pages := map[string]int{}, 0
	for address := catalogueAddress; address != ""; pages++ {
		response := httptest.NewRecorder()
		sites.network.site.ServeHTTP(response, httptest.NewRequest(http.MethodGet, address, nil))
		var list catalogue
		if response.Code != http.StatusOK || response.Body.Len() > maxCatalogueRead || json.Unmarshal(response.Body.Bytes(), &list) != nil || len(list.Items) == 0 || pages > 40 {
			t.Fatalf("page %d = %d, %d bytes", pages, response.Code, response.Body.Len())
		}
		for _, raw := range list.Items {
			var item catalogueItem
			if err := json.Unmarshal(raw, &item); err != nil {
				t.Fatal(err)
			}
			seen[item.Cookbook.RecipeID]++
		}
		address = strings.TrimPrefix(list.NextURL, testAuth(sites.chef).origin)
	}
	if pages < 3 || len(seen) != 42 {
		t.Fatalf("%d pages held %d recipes, want 42 on several pages", pages, len(seen))
	}
	for id, times := range seen {
		if times != 1 || strings.HasSuffix(id, "-sauce") {
			t.Errorf("%s was listed %d times", id, times)
		}
	}
}

func TestFollowedCookMayHaveTheLongestNameThisAppAllows(t *testing.T) {
	sites := newFollowSites(t)
	mustExec(t, sites.chef, `UPDATE recipes SET creator_name=? WHERE id='pesto'`, strings.Repeat("𠮷", 80))
	if got := recipeNews(sites.follow()); got != "Carbonara,Pesto" {
		t.Fatalf("followed recipes = %q", got)
	}
}
