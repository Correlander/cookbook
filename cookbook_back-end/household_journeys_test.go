package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"testing"
	"time"
)

// These tests cover what a household relies on, through the same handler the
// server runs: signing in and out, sharing a cookbook, and recipes that keep
// everything written in them. They check what a later read returns, because a
// "saved" response alone doesn't show that anything was saved.

type testHousehold struct {
	t       *testing.T
	db      *sql.DB
	handler http.Handler
	mail    chan string
}

type testMember struct {
	home   *testHousehold
	id     string
	cookie *http.Cookie
}

func newTestHousehold(t *testing.T) *testHousehold {
	t.Helper()
	db := testDatabase(t)
	auth := testAuth(db)
	return &testHousehold{t: t, db: db, handler: handlerWithAuth(db, auth), mail: auth.sender.(testEmailSender).sent}
}

// join adds an account named id, with the email id@example.test, and signs it in.
func (home *testHousehold) join(id string) *testMember {
	home.t.Helper()
	if _, err := home.db.Exec(`INSERT INTO users(id,email,display_name,created_at) VALUES(?,?,?,?)`, id, id+"@example.test", id, timestamp()); err != nil {
		home.t.Fatal(err)
	}
	token, _, err := issueSession(home.db, id)
	if err != nil {
		home.t.Fatal(err)
	}
	return &testMember{home: home, id: id, cookie: &http.Cookie{Name: sessionCookie, Value: token}}
}

// requestLink asks for a sign-in email and returns the token in it, or "" when no email was sent.
func (home *testHousehold) requestLink(email, invitation string) string {
	home.t.Helper()
	response := callAPI(home.handler, http.MethodPost, "/api/auth/email", map[string]string{"email": email, "invitation": invitation}, nil)
	if response.Code != http.StatusOK {
		home.t.Fatalf("request sign-in link for %s: status=%d body=%s", email, response.Code, response.Body)
	}
	select {
	case link := <-home.mail:
		parsed, err := url.Parse(link)
		if err != nil {
			home.t.Fatal(err)
		}
		return parsed.Query().Get("token")
	default:
		return ""
	}
}

func (home *testHousehold) openLink(token string) int {
	home.t.Helper()
	return callAPI(home.handler, http.MethodPost, "/api/auth/consume", map[string]string{"token": token}, nil).Code
}

// call makes a request, checks its status and decodes the answer into result when result isn't nil.
func (member *testMember) call(want int, method, path string, body, result any) {
	member.home.t.Helper()
	response := callAPI(member.home.handler, method, path, body, member.cookie)
	if response.Code != want {
		member.home.t.Fatalf("%s: %s %s status=%d, want %d: %s", member.id, method, path, response.Code, want, response.Body)
	}
	if result != nil {
		if err := json.Unmarshal(response.Body.Bytes(), result); err != nil {
			member.home.t.Fatalf("%s: %s %s: %v: %s", member.id, method, path, err, response.Body)
		}
	}
}

// recipeText is everything a cook writes in a recipe.
type recipeText struct {
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Ingredients []ingredient `json:"ingredients"`
	Steps       []recipeStep `json:"steps"`
	Servings    int          `json:"servings"`
	PrepTime    int          `json:"prep_time_minutes"`
	CookTime    int          `json:"cook_time_minutes"`
	Tags        []string     `json:"tags"`
}

func (member *testMember) readRecipeText(id string) recipeText {
	member.home.t.Helper()
	var text recipeText
	member.call(http.StatusOK, http.MethodGet, "/api/recipes/"+id, nil, &text)
	return text
}

func TestRecipeKeepsEverythingWrittenInIt(t *testing.T) {
	// Every value differs, so a dropped or swapped field can't go unnoticed.
	first := recipeText{
		Title: "Sunday chicken", Description: "The one with lemon.",
		Ingredients: []ingredient{{Name: "chicken", Quantity: "1", Notes: "at room temperature"}, {Name: "lemon", Quantity: "2"}},
		Steps:       []recipeStep{{Text: "Season it.", Minutes: 10}, {Text: "Roast it.", Minutes: 90, HandsOff: true}},
		Servings:    4, PrepTime: 15, CookTime: 95, Tags: []string{"dinner", "sunday"},
	}
	second := recipeText{
		Title: "Weeknight chicken", Description: "Now with garlic.",
		Ingredients: []ingredient{{Name: "chicken thighs", Quantity: "6", Notes: "skin on"}, {Name: "garlic", Quantity: "3 cloves"}, {Name: "salt"}},
		Steps:       []recipeStep{{Text: "Brown it.", Minutes: 12}, {Text: "Bake it.", Minutes: 25, HandsOff: true}, {Text: "Rest it."}},
		Servings:    3, PrepTime: 5, CookTime: 40, Tags: []string{"quick"},
	}
	home := newTestHousehold(t)
	owner, other := home.join("owner"), home.join("other")
	check := func(when string, got, want recipeText) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %+v\nwant %+v", when, got, want)
		}
	}

	var saved recipe
	owner.call(http.StatusOK, http.MethodPost, "/api/recipes", first, &saved)
	path := "/api/recipes/" + saved.ID
	check("after adding", owner.readRecipeText(saved.ID), first)

	owner.call(http.StatusOK, http.MethodPut, path, struct {
		recipeText
		Version int `json:"version"`
	}{second, saved.Version}, nil)
	check("after editing", owner.readRecipeText(saved.ID), second)

	var history []recipeText
	owner.call(http.StatusOK, http.MethodGet, path+"/revisions", nil, &history)
	if len(history) != 2 {
		t.Fatalf("history has %d versions, want 2", len(history))
	}
	check("newest version in history", history[0], second)
	check("oldest version in history", history[1], first)
	var diff revisionDiff
	owner.call(http.StatusOK, http.MethodGet, path+"/revisions/diff?from=1&to=2", nil, &diff)
	for _, field := range []string{"title", "description", "ingredients", "steps", "servings", "prep_time_minutes", "cook_time_minutes", "tags"} {
		if _, ok := diff.Changes[field]; !ok {
			t.Errorf("comparing versions doesn't mention that %s changed", field)
		}
	}
	owner.call(http.StatusOK, http.MethodPost, path+"/revisions/1/restore", map[string]int{"expected_version": 2}, nil)
	check("after restoring the first version", owner.readRecipeText(saved.ID), first)

	var copied recipe
	owner.call(http.StatusCreated, http.MethodPost, path+"/fork", nil, &copied)
	copyText := first
	copyText.Title += " (copy)"
	check("the copy", owner.readRecipeText(copied.ID), copyText)

	owner.call(http.StatusOK, http.MethodDelete, path, nil, nil)
	owner.call(http.StatusOK, http.MethodPost, path+"/restore", nil, nil)
	check("after trash and restore", owner.readRecipeText(saved.ID), first)

	owner.call(http.StatusOK, http.MethodDelete, "/api/recipes/"+copied.ID, nil, nil)
	export := callAPI(home.handler, http.MethodGet, "/api/export", nil, owner.cookie)
	if export.Code != http.StatusOK {
		t.Fatalf("export status=%d body=%s", export.Code, export.Body)
	}
	request := httptest.NewRequest(http.MethodPost, "http://localhost:5173/api/import", bytes.NewReader(export.Body.Bytes()))
	request.Header.Set("Origin", "http://localhost:5173")
	request.AddCookie(other.cookie)
	imported := httptest.NewRecorder()
	home.handler.ServeHTTP(imported, request)
	if imported.Code != http.StatusCreated {
		t.Fatalf("import status=%d body=%s", imported.Code, imported.Body)
	}
	var recipes []recipe
	other.call(http.StatusOK, http.MethodGet, "/api/recipes", nil, &recipes)
	recipes = slices.DeleteFunc(recipes, func(item recipe) bool { return item.OwnerID != "other" })
	if len(recipes) != 1 {
		t.Fatalf("import added %d recipes, want 1", len(recipes))
	}
	check("after export and import", other.readRecipeText(recipes[0].ID), first)
}

func TestRecipeSearchAndTagFilterFindTheRightRecipes(t *testing.T) {
	home := newTestHousehold(t)
	owner := home.join("owner")
	for _, item := range []recipeText{
		{Title: "Pancakes", Description: "Fluffy", Tags: []string{"breakfast"}},
		{Title: "Lentil soup", Description: "Good before breakfast shifts", Tags: []string{"dinner"}},
		{Title: "Roast carrots", Tags: []string{"dinner", "side"}},
	} {
		owner.call(http.StatusOK, http.MethodPost, "/api/recipes", item, nil)
	}
	for query, want := range map[string][]string{
		"q=SOUP":                 {"Lentil soup"},
		"q=fluffy":               {"Pancakes"},
		"q=side":                 {"Roast carrots"},
		"q=breakfast":            {"Lentil soup", "Pancakes"},
		"tag=breakfast":          {"Pancakes"},
		"tag=dinner":             {"Lentil soup", "Roast carrots"},
		"tag=dinner&q=carrots":   {"Roast carrots"},
		"tag=dinner&q=pancakes":  {},
		"q=nothing-matches-this": {},
	} {
		var found []recipe
		owner.call(http.StatusOK, http.MethodGet, "/api/recipes?sort=title&"+query, nil, &found)
		titles := []string{}
		for _, item := range found {
			titles = append(titles, item.Title)
		}
		if !slices.Equal(titles, want) {
			t.Errorf("%s found %q, want %q", query, titles, want)
		}
	}
}

func TestSigningOutEndsOnlyThatSession(t *testing.T) {
	home := newTestHousehold(t)
	phone := home.join("cook")
	token, _, err := issueSession(home.db, "cook")
	if err != nil {
		t.Fatal(err)
	}
	laptop := &testMember{home: home, id: "cook", cookie: &http.Cookie{Name: sessionCookie, Value: token}}

	response := callAPI(home.handler, http.MethodPost, "/api/auth/logout", nil, phone.cookie)
	if response.Code != http.StatusOK {
		t.Fatalf("sign out status=%d body=%s", response.Code, response.Body)
	}
	cookies := response.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != sessionCookie || cookies[0].Value != "" || cookies[0].MaxAge >= 0 {
		t.Errorf("signing out left the session cookie in the browser: %v", cookies)
	}
	// A copy of the old cookie must be useless too.
	phone.call(http.StatusUnauthorized, http.MethodGet, "/api/auth/me", nil, nil)
	phone.call(http.StatusUnauthorized, http.MethodGet, "/api/recipes", nil, nil)
	laptop.call(http.StatusOK, http.MethodGet, "/api/auth/me", nil, nil)
}

func TestRegistrationSettingDecidesWhoCanJoin(t *testing.T) {
	for _, test := range []struct {
		policy                    string
		strangerJoins, guestJoins bool
	}{
		{"disabled", false, false},
		{"invite_only", false, true},
		{"open", true, true},
	} {
		t.Run(test.policy, func(t *testing.T) {
			home := newTestHousehold(t)
			home.join("owner")
			if _, err := home.db.Exec(`UPDATE users SET is_admin=1; UPDATE instance_settings SET registration_policy=? WHERE id=1`, test.policy); err != nil {
				t.Fatal(err)
			}
			token, _, err := issueSession(home.db, "owner")
			if err != nil {
				t.Fatal(err)
			}
			admin := &testMember{home: home, id: "owner", cookie: &http.Cookie{Name: sessionCookie, Value: token}}
			var invitation struct{ Token string }
			admin.call(http.StatusCreated, http.MethodPost, "/api/admin/invitations", map[string]string{"email": "guest@example.test"}, &invitation)

			if home.requestLink("owner@example.test", "") == "" {
				t.Error("someone with an account can't sign in")
			}
			for _, visitor := range []struct {
				email, invitation string
				joins             bool
			}{
				{"stranger@example.test", "", test.strangerJoins},
				{"guest@example.test", invitation.Token, test.guestJoins},
			} {
				link := home.requestLink(visitor.email, visitor.invitation)
				if (link != "") != visitor.joins {
					t.Errorf("%s was sent a sign-in link: %t, want %t", visitor.email, link != "", visitor.joins)
				}
				if link != "" && home.openLink(link) != http.StatusOK {
					t.Errorf("%s couldn't use their sign-in link", visitor.email)
				}
			}
		})
	}
}

type testInvitation struct {
	ID    string `json:"id"`
	Token string `json:"token"`
	Role  role   `json:"role"`
}

func TestCookbookInvitationWorksOnceAndStopsWhenCancelledOrExpired(t *testing.T) {
	const invitations = "/api/cookbooks/book/members/invitations"
	for _, test := range []struct {
		name string
		end  func(home *testHousehold, owner *testMember, invitation testInvitation)
	}{
		{"cancelled", func(_ *testHousehold, owner *testMember, invitation testInvitation) {
			owner.call(http.StatusOK, http.MethodDelete, invitations+"?id="+invitation.ID, nil, nil)
		}},
		{"expired", func(home *testHousehold, _ *testMember, invitation testInvitation) {
			if _, err := home.db.Exec(`UPDATE invitations SET expires_at=? WHERE id=?`, time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano), invitation.ID); err != nil {
				home.t.Fatal(err)
			}
		}},
		{"already used", func(home *testHousehold, _ *testMember, invitation testInvitation) {
			if status := home.openLink(home.requestLink("guest@example.test", invitation.Token)); status != http.StatusOK {
				home.t.Fatalf("invited guest couldn't join: status=%d", status)
			}
			var joined role
			if err := home.db.QueryRow(`SELECT m.role FROM cookbook_memberships m JOIN users u ON u.id=m.user_id WHERE m.cookbook_id='book' AND u.email='guest@example.test'`).Scan(&joined); err != nil || joined != roleViewer {
				home.t.Fatalf("guest invited as a viewer joined as %q (err=%v)", joined, err)
			}
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			home := newTestHousehold(t)
			owner := home.join("owner")
			if _, err := home.db.Exec(`INSERT INTO cookbooks(id,owner_id,title,visibility,created_at,updated_at) VALUES('book','owner','Family','private','now','now')`); err != nil {
				t.Fatal(err)
			}
			var invitation testInvitation
			owner.call(http.StatusCreated, http.MethodPost, invitations, map[string]string{"email": "guest@example.test", "role": "viewer"}, &invitation)
			var pending []testInvitation
			owner.call(http.StatusOK, http.MethodGet, invitations, nil, &pending)
			if len(pending) != 1 || pending[0].ID != invitation.ID || pending[0].Token != "" {
				t.Fatalf("pending invitations = %+v", pending)
			}
			// The guest asked for a sign-in link before the invitation ended.
			earlierLink := home.requestLink("guest@example.test", invitation.Token)
			if earlierLink == "" {
				t.Fatal("a valid invitation didn't send a sign-in link")
			}

			test.end(home, owner, invitation)

			owner.call(http.StatusOK, http.MethodGet, invitations, nil, &pending)
			if len(pending) != 0 {
				t.Errorf("ended invitation is still listed as pending: %+v", pending)
			}
			members := func() (count int) {
				if err := home.db.QueryRow(`SELECT COUNT(*) FROM cookbook_memberships WHERE cookbook_id='book'`).Scan(&count); err != nil {
					t.Fatal(err)
				}
				return count
			}
			before := members()
			if status := home.openLink(earlierLink); status != http.StatusBadRequest {
				t.Errorf("a link sent before the invitation ended still works: status=%d", status)
			}
			var hasAccount bool
			if err := home.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM users WHERE email='guest@example.test')`).Scan(&hasAccount); err != nil {
				t.Fatal(err)
			}
			later := home.requestLink("guest@example.test", invitation.Token)
			if (later != "") != hasAccount {
				t.Errorf("an ended invitation sent a sign-in link: %v, for someone with an account: %v", later != "", hasAccount)
			}
			if later != "" {
				// It is an ordinary sign-in, so it must not let them back in here.
				if _, err := home.db.Exec(`DELETE FROM cookbook_memberships WHERE cookbook_id='book'`); err != nil {
					t.Fatal(err)
				}
				before = 0
				if status := home.openLink(later); status != http.StatusOK {
					t.Errorf("someone with an account couldn't sign in from an ended invitation: status=%d", status)
				}
			}
			if members() != before {
				t.Error("an ended invitation added a member")
			}
		})
	}
}

func TestOnlyTheCookbookOwnerManagesItsMembers(t *testing.T) {
	home := newTestHousehold(t)
	owner, editor, viewer, stranger := home.join("owner"), home.join("editor"), home.join("viewer"), home.join("stranger")
	admin := home.join("admin")
	if _, err := home.db.Exec(`UPDATE users SET is_admin=1 WHERE id='admin';
		INSERT INTO cookbooks(id,owner_id,title,visibility,created_at,updated_at) VALUES('book','owner','Family','private','now','now');
		INSERT INTO cookbook_memberships(cookbook_id,user_id,role,created_at) VALUES('book','editor','editor','now'),('book','viewer','viewer','now')`); err != nil {
		t.Fatal(err)
	}
	const members = "/api/cookbooks/book/members"
	invite := map[string]string{"email": "friend@example.test"}
	for _, person := range []*testMember{editor, viewer, stranger, admin} {
		person.call(http.StatusForbidden, http.MethodPatch, members, map[string]string{"user_id": "viewer", "role": "editor"}, nil)
		person.call(http.StatusForbidden, http.MethodDelete, members+"?user_id=editor", nil, nil)
		person.call(http.StatusForbidden, http.MethodPost, members+"/invitations", invite, nil)
		person.call(http.StatusForbidden, http.MethodGet, members+"/invitations", nil, nil)
	}
	stranger.call(http.StatusNotFound, http.MethodGet, members, nil, nil)
	admin.call(http.StatusNotFound, http.MethodGet, members, nil, nil)
	apiStatus := callAPI(home.handler, http.MethodGet, members, nil, nil).Code
	if apiStatus != http.StatusUnauthorized {
		t.Errorf("signed-out member list status=%d, want 401", apiStatus)
	}

	// Changing a role changes what the person can do, not just a label.
	var shared recipe
	owner.call(http.StatusOK, http.MethodPost, "/api/recipes", map[string]any{"title": "Stew", "edit_policy": "cookbook_editors", "cookbook_ids": []string{"book"}}, &shared)
	edit := func(person *testMember, want, version int) {
		t.Helper()
		person.call(want, http.MethodPut, "/api/recipes/"+shared.ID, map[string]any{"title": "Stew by " + person.id, "version": version}, nil)
	}
	edit(editor, http.StatusOK, 1)
	edit(viewer, http.StatusForbidden, 2)
	owner.call(http.StatusOK, http.MethodPatch, members, map[string]string{"user_id": "editor", "role": "viewer"}, nil)
	owner.call(http.StatusOK, http.MethodPatch, members, map[string]string{"user_id": "viewer", "role": "editor"}, nil)
	edit(editor, http.StatusForbidden, 2)
	edit(viewer, http.StatusOK, 2)

	owner.call(http.StatusOK, http.MethodDelete, members+"?user_id=viewer", nil, nil)
	edit(viewer, http.StatusForbidden, 3)
	viewer.call(http.StatusOK, http.MethodGet, "/api/recipes/"+shared.ID, nil, nil)
}

func TestOnlyTheCourseOwnerChangesItAndLessonsKeepTheirContent(t *testing.T) {
	home := newTestHousehold(t)
	owner, reader, admin := home.join("owner"), home.join("reader"), home.join("admin")
	if _, err := home.db.Exec(`UPDATE users SET is_admin=1 WHERE id='admin'; UPDATE instance_settings SET public_instance=1,courses_enabled=1 WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	insertCompletedPublisherProfile(t, home.db, "owner", "Owner")
	var butter recipe
	owner.call(http.StatusOK, http.MethodPost, "/api/recipes", recipeText{Title: "Butter"}, &butter)
	var made course
	owner.call(http.StatusCreated, http.MethodPost, "/api/courses", map[string]string{"title": "Making butter", "visibility": "public"}, &made)
	coursePath := "/api/courses/" + made.ID
	var churn, salt courseLesson
	owner.call(http.StatusCreated, http.MethodPost, coursePath+"/lessons", map[string]any{"title": "Churn", "content": "Shake the cream.", "position": 0}, &churn)
	owner.call(http.StatusCreated, http.MethodPost, coursePath+"/lessons", map[string]any{"title": "Salt", "content": "Fold it in.", "recipe_id": butter.ID, "position": 1}, &salt)

	lessons := func() (items []courseLesson) {
		t.Helper()
		owner.call(http.StatusOK, http.MethodGet, coursePath+"/lessons", nil, &items)
		return items
	}
	// Both can read this public course, but it still isn't theirs to change.
	for _, person := range []*testMember{reader, admin} {
		person.call(http.StatusOK, http.MethodGet, coursePath, nil, nil)
		person.call(http.StatusNotFound, http.MethodPatch, coursePath, map[string]string{"title": "Mine now"}, nil)
		person.call(http.StatusNotFound, http.MethodDelete, coursePath, nil, nil)
		person.call(http.StatusNotFound, http.MethodPost, coursePath+"/lessons", map[string]any{"title": "Extra"}, nil)
		person.call(http.StatusNotFound, http.MethodPatch, coursePath+"/lessons/"+churn.ID, map[string]string{"title": "Mine now"}, nil)
		person.call(http.StatusNotFound, http.MethodDelete, coursePath+"/lessons/"+churn.ID, nil, nil)
	}
	var unchanged course
	owner.call(http.StatusOK, http.MethodGet, coursePath, nil, &unchanged)
	if unchanged.Title != "Making butter" || len(lessons()) != 2 {
		t.Fatalf("someone else changed the course: %+v with %d lessons", unchanged, len(lessons()))
	}

	owner.call(http.StatusOK, http.MethodPatch, coursePath+"/lessons/"+churn.ID, map[string]string{"content": "Shake the cream for ten minutes."}, nil)
	owner.call(http.StatusOK, http.MethodPatch, coursePath+"/lessons/"+salt.ID, map[string]string{"title": "Add salt"}, nil)
	got := lessons()
	if got[0].Title != "Churn" || got[0].Content != "Shake the cream for ten minutes." || got[0].RecipeID != "" {
		t.Errorf("first lesson after editing its text = %+v", got[0])
	}
	if got[1].Title != "Add salt" || got[1].Content != "Fold it in." || got[1].RecipeID != butter.ID {
		t.Errorf("second lesson after editing its title = %+v", got[1])
	}

	owner.call(http.StatusNoContent, http.MethodDelete, coursePath+"/lessons/"+churn.ID, nil, nil)
	if got := lessons(); len(got) != 1 || got[0].ID != salt.ID {
		t.Errorf("lessons after deleting the first = %+v", got)
	}
	owner.call(http.StatusNoContent, http.MethodDelete, coursePath, nil, nil)
	owner.call(http.StatusNotFound, http.MethodGet, coursePath, nil, nil)
}
