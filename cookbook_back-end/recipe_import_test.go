package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"
)

func ldScript(body string) string {
	return `<script type="application/ld+json">` + body + `</script>`
}

const plainSoup = `{"@context":"https://schema.org","@type":"Recipe","name":"Soup","recipeIngredient":["2 carrots"],"recipeInstructions":"Simmer."}`

func stepTexts(item importedRecipe) []string {
	texts := []string{}
	for _, step := range item.Steps {
		texts = append(texts, step.Text)
	}
	return texts
}

func readOneRecipe(t *testing.T, page string) importedRecipe {
	t.Helper()
	items := readRecipePage([]byte(page))
	if len(items) != 1 {
		t.Fatalf("read %d recipes, want 1: %+v", len(items), items)
	}
	return items[0]
}

func TestRecipePageWithReferencesSectionsAndMarkup(t *testing.T) {
	item := readOneRecipe(t, `<html><head>`+ldScript(`{broken`)+ldScript(`{"@type":"Organization","name":"A shop"}`)+`
		<SCRIPT class="seo" type='application/ld&#x2B;json; charset=utf-8'>{"@context":"https://schema.org","@graph":[
			{"@type":"WebPage","@id":"#page","mainEntity":{"@id":"#recipe"}},
			{"@type":["Person"],"@id":"#ana","name":"Ana &amp; Co"},
			{"@type":["Thing","http://schema.org/Recipe"],"@id":"#recipe","name":"Fish &#39;n&#39; chips","description":"<p>Crisp.</p> Easy &amp;amp; quick",
			 "author":{"@id":"#ana"},"recipeYield":["4","4 servings"],"prepTime":"P0Y0M0DT0H20M0.000S","cookTime":"PT1H5M","totalTime":"PT1H25M",
			 "recipeCategory":"Dinner, Fish","recipeCuisine":["British"],"keywords":"best easy fish recipe",
			 "recipeIngredient":["500&nbsp;g  cod"," ","salt"],
			 "recipeInstructions":[
				{"@type":"HowToSection","name":"Batter:","itemListElement":[{"@type":"HowToStep","name":"Mix","text":"1. Mix."},{"@id":"#rest"}]},
				{"@type":"HowToStep","itemListElement":[{"@type":"HowToDirection","text":"Fry."},{"@type":"HowToTip","text":"Keep warm."}]},
				"Serve."]},
			{"@type":"HowToStep","@id":"#rest","text":"Rest."},
			{"@type":"Recipe","name":"Peas","recipeIngredient":["peas"]}
		]}</SCRIPT>`)
	want := []string{"Batter: Mix.", "Rest.", "Fry.", "Keep warm.", "Serve."}
	if got := stepTexts(item); !slices.Equal(got, want) {
		t.Errorf("steps = %q, want %q", got, want)
	}
	if item.Title != "Fish 'n' chips" || item.Description != "Crisp. Easy & quick" || item.Author != "Ana & Co" ||
		item.Servings != 4 || item.PrepTime != 20 || item.CookTime != 65 || len(item.Warnings) != 0 ||
		!slices.Equal(item.Tags, []string{"dinner", "fish", "british"}) ||
		!slices.Equal(item.Ingredients, []ingredient{{Name: "500 g cod"}, {Name: "salt"}}) {
		t.Errorf("recipe = %+v", item)
	}
}

func TestRecipePageWritesInstructionsInOneText(t *testing.T) {
	for name, instructions := range map[string]string{
		"list":              `"<ol><li>Chop.</li><li>Fry 2 eggs.</li></ol>"`,
		"escaped":           `"&lt;p&gt;Chop.&lt;/p&gt;&lt;p&gt;Fry 2 eggs.&lt;/p&gt;"`,
		"numbered":          `"Step 1: Chop.\n\n2) Fry 2 eggs."`,
		"one step for all":  `[{"@type":"HowToStep","text":"Chop.<br/>Fry 2 eggs."}]`,
		"broken over lines": "\"Chop.\nFry 2 eggs.\"",
	} {
		item := readOneRecipe(t, ldScript(`{"@type":"Recipe","name":"Eggs","ingredients":["2 eggs"],"recipeInstructions":`+instructions+`}`))
		if got := stepTexts(item); !slices.Equal(got, []string{"Chop.", "Fry 2 eggs."}) {
			t.Errorf("%s: steps = %q", name, got)
		}
	}
}

func TestRecipePageWithSeveralRecipes(t *testing.T) {
	stub := `{"@type":"Recipe","name":"Only a link","url":"https://example.com/other"}`
	salad := strings.Replace(plainSoup, "Soup", "Salad", 1)
	shorter := strings.Replace(plainSoup, `,"recipeInstructions":"Simmer."`, "", 1)
	items := readRecipePage([]byte(ldScript(`[`+shorter+`,`+stub+`]`) + ldScript(plainSoup) + ldScript(`{"@type":"ItemList","itemListElement":[{"@type":"ListItem","item":`+salad+`}]}`)))
	if len(items) != 2 || items[0].Title != "Soup" || len(items[0].Steps) != 1 || items[1].Title != "Salad" {
		t.Fatalf("recipes = %+v, want the full soup once and the salad", items)
	}
	if got := readRecipePage([]byte(ldScript(stub) + `<p>Recipe</p>`)); len(got) != 0 {
		t.Fatalf("a page without a recipe gave %+v", got)
	}
}

func TestRecipePageSaysWhatIsUnclear(t *testing.T) {
	for facts, want := range map[string]struct {
		servings, prep, cook int
		warnings             []importWarning
	}{
		`"recipeYield":6`:                                   {servings: 6},
		`"recipeYield":"Serves 6"`:                          {servings: 6},
		`"recipeYield":"12 cookies"`:                        {servings: 12, warnings: []importWarning{{"servings_unclear", "12 cookies"}}},
		`"recipeYield":"4-6 servings"`:                      {servings: 4, warnings: []importWarning{{"servings_unclear", "4-6 servings"}}},
		`"recipeYield":"a loaf"`:                            {warnings: []importWarning{{"servings_unclear", "a loaf"}}},
		`"cookTime":"30 minutes"`:                           {warnings: []importWarning{{"cook_time_unclear", "30 minutes"}}},
		`"prepTime":"P3D"`:                                  {warnings: []importWarning{{"prep_time_unclear", "P3D"}}},
		`"prepTime":"PT90S","cookTime":"PT1.5H"`:            {prep: 2, cook: 90},
		`"prepTime":"","cookTime":null,"totalTime":"PT0M"`:  {},
		`"totalTime":"PT45M"`:                               {warnings: []importWarning{{"only_total_time", "45"}}},
		`"description":"` + strings.Repeat("é", 3000) + `"`: {warnings: []importWarning{{Code: "shortened"}}},
	} {
		item := readOneRecipe(t, ldScript(strings.Replace(plainSoup, `"name":"Soup"`, `"name":"Soup",`+facts, 1)))
		if item.Servings != want.servings || item.PrepTime != want.prep || item.CookTime != want.cook || !slices.Equal(item.Warnings, want.warnings) {
			t.Errorf("%.60s gave servings %d, prep %d, cook %d, warnings %v", facts, item.Servings, item.PrepTime, item.CookTime, item.Warnings)
		}
	}
}

func TestRecipePageThatRefersToItselfEnds(t *testing.T) {
	loop := `{"@id":"#a","name":"again","itemListElement":[{"@id":"#a"},{"@id":"#a"},{"@id":"#a"}]}`
	readRecipePage([]byte(ldScript(`[` + loop + `,{"@type":"Recipe","name":"Loop","recipeIngredient":["x"],"recipeInstructions":{"@id":"#a"}}]`)))
	readRecipePage([]byte(ldScript(strings.Repeat("[", 5000) + strings.Repeat("]", 5000))))
}

func TestRecipePageOfAnotherCookbookSiteKeepsEveryDetail(t *testing.T) {
	shared := publicRecipeDetail{ID: "stew", Title: "Stew", CreatorName: "Chef Ana", Servings: 4, PrepTime: 5, CookTime: 60, Tags: []string{"winter"},
		Ingredients: []ingredient{{Name: "beans", Quantity: "200 g", Notes: "soaked"}}, Steps: []recipeStep{{Text: "Simmer.", Minutes: 60, HandsOff: true}}}
	body, err := json.Marshal(schemaRecipeFrom(shared, chefSite))
	if err != nil {
		t.Fatal(err)
	}
	item := readOneRecipe(t, ldScript(string(body)))
	if !slices.Equal(item.Ingredients, shared.Ingredients) || !slices.Equal(item.Steps, shared.Steps) || !slices.Equal(item.Tags, shared.Tags) || item.Author != "Chef Ana" || item.CookTime != 60 {
		t.Fatalf("recipe = %+v", item)
	}
}

// pageWeb is a made-up internet: a real HTTPS server behind the real client,
// with only the name lookup and the final connection replaced.
type pageWeb struct {
	client *http.Client
	seen   []*http.Request
	dialed []string
}

type fixedResolver map[string][]string

func (f fixedResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	found := []netip.Addr{}
	for _, address := range f[host] {
		found = append(found, netip.MustParseAddr(address))
	}
	return found, nil
}

func newPageWeb(t *testing.T, site http.HandlerFunc) *pageWeb {
	t.Helper()
	web := &pageWeb{client: buildImportClient()}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		web.seen = append(web.seen, r)
		site(w, r)
	}))
	t.Cleanup(server.Close)
	transport := web.client.Transport.(*http.Transport)
	transport.TLSClientConfig = server.Client().Transport.(*http.Transport).TLSClientConfig.Clone()
	transport.TLSClientConfig.ServerName = "example.com" // The name in the test certificate.
	transport.DialContext = publicDialContext(fixedResolver{
		"recipes.example.com": {"1.1.1.1"}, "www.example.com": {"1.0.0.1"},
		"inside.example.com": {"10.0.0.7"}, "mixed.example.com": {"1.1.1.1", "127.0.0.1"},
	}, func(ctx context.Context, network, address string) (net.Conn, error) {
		web.dialed = append(web.dialed, address)
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	})
	return web
}

func TestImportFollowsRedirectsOnlyToPublicHTTPSPages(t *testing.T) {
	target := ""
	web := newPageWeb(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			w.Header().Set("Set-Cookie", "seen=1")
			http.Redirect(w, r, target, http.StatusFound)
			return
		}
		if r.URL.Path == "/around" {
			http.Redirect(w, r, "/around", http.StatusFound)
			return
		}
		_, _ = w.Write([]byte(ldScript(plainSoup)))
	})
	target = "https://www.example.com/soup?print=1#top"
	found, err := fetchRecipePage(t.Context(), web.client, "https://recipes.example.com/start")
	if err != nil || found.SourceAddress != "https://www.example.com/soup?print=1" || len(found.Recipes) != 1 {
		t.Fatalf("followed redirect = %+v, %v", found, err)
	}
	if last := web.seen[len(web.seen)-1]; last.Header.Get("Referer") != "" || last.Header.Get("Cookie") != "" || last.Header.Get("Authorization") != "" {
		t.Errorf("headers after a redirect = %v", last.Header)
	}
	for _, target = range []string{
		"http://www.example.com/soup", "https://inside.example.com/soup", "https://mixed.example.com/soup", "https://127.0.0.1/soup",
		"https://www.example.com:8443/soup", "https://cook:secret@www.example.com/soup", "https://router.local/soup", "/around",
	} {
		before := len(web.seen)
		if _, err := fetchRecipePage(t.Context(), web.client, "https://recipes.example.com/start"); !errors.Is(err, errImportUnreadable) {
			t.Errorf("redirect to %s = %v, want it refused", target, err)
		}
		want := 1
		if target == "/around" {
			want = 1 + importMaxRedirects
		}
		if asked := len(web.seen) - before; asked != want {
			t.Errorf("redirect to %s made %d requests, want %d", target, asked, want)
		}
	}
	for _, address := range web.dialed {
		if address != "1.1.1.1:443" && address != "1.0.0.1:443" {
			t.Errorf("connected to %s", address)
		}
	}
}

func TestImportGivesUpOnPagesItCannotUse(t *testing.T) {
	web := newPageWeb(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/blocked":
			w.WriteHeader(http.StatusForbidden)
		case "/gone":
			w.WriteHeader(http.StatusNotFound)
		case "/down":
			w.WriteHeader(http.StatusBadGateway)
		case "/plain":
			_, _ = w.Write([]byte("<h1>Soup</h1>"))
		case "/headers":
			w.Header().Set("X-Long", strings.Repeat("x", 2*importMaxHeaderBytes))
		case "/bomb":
			w.Header().Set("Content-Encoding", "gzip")
			var packed bytes.Buffer
			writer := gzip.NewWriter(&packed)
			_, _ = writer.Write(bytes.Repeat([]byte(" "), 2*importMaxPageBytes))
			_ = writer.Close()
			_, _ = w.Write(packed.Bytes())
		case "/slow":
			_, _ = w.Write([]byte("<html>"))
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		}
	})
	for path, want := range map[string]error{
		"/blocked": errImportRefused, "/gone": errImportNoPage, "/down": errImportUnreadable, "/plain": errImportNoRecipe,
		"/headers": errImportUnreadable, "/bomb": errImportTooLarge, "/slow": errImportUnreadable,
	} {
		web.client.Timeout = importTimeout
		if path == "/slow" {
			web.client.Timeout = 300 * time.Millisecond
		}
		if _, err := fetchRecipePage(t.Context(), web.client, "https://recipes.example.com"+path); !errors.Is(err, want) {
			t.Errorf("%s = %v, want %v", path, err, want)
		}
	}
}

func TestPageAddressesThatPeopleTypeIn(t *testing.T) {
	for raw, want := range map[string]string{
		" recipes.example.com/soup ":               "https://recipes.example.com/soup",
		"http://recipes.example.com/soup#comments": "https://recipes.example.com/soup",
		"https://recipes.example.com/?p=12":        "https://recipes.example.com/?p=12",
		"":                                         "", "soup": "", "javascript:alert(1)": "", "ftp://recipes.example.com/soup": "",
		"https://cook:secret@recipes.example.com/": "", "https://10.0.0.7/soup": "", "https://[::1]/soup": "",
		"https://localhost/soup": "", "https://recipes.example.com:8443/soup": "",
		"https://recipes.example.com/" + strings.Repeat("a", maxSourceRecipeBytes): "",
	} {
		if got, err := parsePageAddress(raw); got != want || (err == nil) != (want != "") {
			t.Errorf("parsePageAddress(%.60q) = %q, %v, want %q", raw, got, err, want)
		}
	}
}

func TestImportLimitsHowManyPagesAreReadAtOnce(t *testing.T) {
	turns := &importTurns{}
	for attempt := range importsAtOnceByPerson + 1 {
		if got := turns.take("ana"); got != (attempt < importsAtOnceByPerson) {
			t.Fatalf("one person's attempt %d = %t", attempt+1, got)
		}
	}
	for person := range importsAtOnce - importsAtOnceByPerson {
		if !turns.take(fmt.Sprint(person)) {
			t.Fatal("refused a turn before the site was busy")
		}
	}
	if turns.take("ben") {
		t.Fatal("gave more turns than the site allows")
	}
	turns.giveBack("ana")
	if !turns.take("ben") {
		t.Fatal("a turn that was given back should be free")
	}
}

func TestRecipeCopiedFromAWebsiteIsPrivateAndKeepsItsCredit(t *testing.T) {
	sites := newFollowSites(t)
	mustExec(t, sites.family, `UPDATE instance_settings SET public_instance=1 WHERE id=1`)
	web := newPageWeb(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(ldScript(plainSoup))) })
	sites.familyHandler = handlerWithAuthConfig(sites.family, testAuth(sites.family), config{importClient: web.client})
	const page = "https://recipes.example.com/soup"
	importPage := func(account string) *httptest.ResponseRecorder {
		return sites.request(account, http.MethodPost, "/api/recipes/import", `{"address":"`+page+`"}`)
	}
	rows := func(table string) (count int) {
		if err := sites.family.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		return count
	}

	if got := importPage(followerNobody).Code; got != http.StatusUnauthorized || len(web.seen) != 0 {
		t.Fatalf("signed-out visitor = %d after %d requests to the website", got, len(web.seen))
	}
	if got := sites.request(followerMember, http.MethodPost, "/api/recipes/import", `{"address":"https://10.0.0.7/"}`); got.Code != http.StatusBadRequest {
		t.Errorf("private address = %d %s", got.Code, got.Body)
	}
	audited := rows("audit_events")
	response := importPage(followerMember)
	var found recipeImport
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &found) != nil || len(found.Recipes) != 1 || response.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("import = %d %v %s", response.Code, response.Header(), response.Body)
	}
	if rows("recipes") != 0 || rows("recipe_revisions") != 0 || rows("audit_events") != audited {
		t.Fatal("importing without saving changed the database")
	}

	create := func(source string) *httptest.ResponseRecorder {
		return sites.request(followerMember, http.MethodPost, "/api/recipes", `{"title":"Soup","ingredients":[{"name":"carrots"}],"steps":[{"text":"Simmer."}],
			"creator_attribution":{"kind":"name_claim","name":"Ana Reyes"},"source_address":"`+source+`"}`)
	}
	if got := create("javascript:alert(1)").Code; got != http.StatusBadRequest {
		t.Errorf("source that is no web page = %d", got)
	}
	var saved recipe
	if response := create(found.SourceAddress); response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &saved) != nil {
		t.Fatalf("save = %d %s", response.Code, response.Body)
	}
	if saved.Visibility != visibilityPrivate || saved.OwnerID != followerMember {
		t.Errorf("saved = %+v", saved)
	}
	edited := sites.request(followerMember, http.MethodPut, "/api/recipes/"+saved.ID, `{"title":"Our soup","ingredients":[{"name":"carrots"}],"steps":[],"visibility":"private","version":1}`)
	if edited.Code != http.StatusOK || json.Unmarshal(edited.Body.Bytes(), &saved) != nil || saved.Title != "Our soup" || saved.SourceRecipeID != page || saved.CreatorName != "Ana Reyes" {
		t.Errorf("after an edit = %d %+v", edited.Code, saved)
	}
	for _, account := range []string{followerAdmin, followerNobody} {
		if got := sites.request(account, http.MethodGet, "/api/public/recipes/"+saved.ID, "").Code; got != http.StatusNotFound {
			t.Errorf("%q reads it as public = %d, want 404", account, got)
		}
	}
	if got := sites.request(followerAdmin, http.MethodGet, "/api/recipes/"+saved.ID, "").Code; got != http.StatusNotFound {
		t.Errorf("administrator reads it = %d, want 404", got)
	}
	if got := sites.request(followerNobody, http.MethodGet, catalogueAddress, ""); got.Code != http.StatusOK || strings.Contains(got.Body.String(), saved.ID) {
		t.Errorf("catalogue = %d %s", got.Code, got.Body)
	}

	// Two attempts in different minutes may each be allowed, so go well past it.
	refused := false
	for range 2*importsPerMinute + 1 {
		refused = refused || importPage(followerMember).Code == http.StatusTooManyRequests
	}
	if asked := len(web.seen); !refused || asked > 2*importsPerMinute {
		t.Errorf("a burst was never refused: %d requests reached the website", asked)
	}
}
