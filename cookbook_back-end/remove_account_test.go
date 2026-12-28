package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const (
	grandmaProfile = "11111111111111111111111111111111"
	grandmaMenu    = "22222222222222222222222222222222"
)

// newHouseholdWithGrandma has an administrator, and a grandmother who owns
// something of every kind and has used every other part of the site.
func newHouseholdWithGrandma(t *testing.T) (home *testHousehold, admin, grandma, cousin *testMember) {
	t.Helper()
	home = newTestHousehold(t)
	admin, grandma, cousin = home.join("admin"), home.join("grandma"), home.join("cousin")
	home.exec(`UPDATE users SET is_admin=1 WHERE id='admin';
		UPDATE instance_settings SET public_instance=1,courses_enabled=1;
		INSERT INTO creator_profiles(creator_id,user_id,public_name,bio,visibility,created_at,updated_at) VALUES('` + grandmaProfile + `','grandma','Grandma Rose','','instance','now','now');
		INSERT INTO cookbooks(id,owner_id,title,visibility,created_at,updated_at) VALUES('hers','grandma','Her book','public','now','now'),('family','cousin','Family','private','now','now');
		INSERT INTO cookbook_memberships(cookbook_id,user_id,role,created_at) VALUES('hers','admin','viewer','now'),('hers','cousin','viewer','now'),('family','grandma','editor','now');
		INSERT INTO invitations(id,token_hash,email,cookbook_id,invited_by,expires_at,created_at) VALUES('to-friend','hash','friend@example.test','hers','grandma','2999-01-01T00:00:00Z','now');
		INSERT INTO email_challenges(id,email,invitation_id,token_hash,expires_at,created_at) VALUES('friend-link','friend@example.test','to-friend','friend-hash','2999-01-01T00:00:00Z','now');
		INSERT INTO courses(id,owner_id,title,description,visibility,created_at,updated_at) VALUES('butter','grandma','Butter','','public','now','now');
		INSERT INTO meal_menus(id,owner_id,title,created_at,updated_at) VALUES('` + grandmaMenu + `','grandma','Sunday','now','now');
		INSERT INTO content_attributions(id,menu_id,subject_kind,creator_id,role,provenance,created_at) VALUES('33333333333333333333333333333333','` + grandmaMenu + `','local','` + grandmaProfile + `','creator','self_asserted_at_creation','now')`)
	return home, admin, grandma, cousin
}

func (member *testMember) addRecipe(title, visibility, state string, books ...string) string {
	member.home.t.Helper()
	var made struct {
		ID string `json:"id"`
	}
	member.call(http.StatusOK, http.MethodPost, "/api/recipes", map[string]any{
		"title": title, "ingredients": []map[string]string{{"name": "Leeks"}}, "steps": []map[string]string{{"text": "Cook."}},
		"visibility": visibility, "cookbook_ids": books, "confirm_public_access": visibility == "public",
		"creator_attribution": map[string]string{"kind": "local_profile"}, "initial_publication": map[string]string{"publication_state": state},
	}, &made)
	return made.ID
}

func TestRemovingAPersonHandsOverWhatTheyOwned(t *testing.T) {
	home, admin, grandma, cousin := newHouseholdWithGrandma(t)
	soup := grandma.addRecipe("Soup", "public", "published", "family")
	pie := grandma.addRecipe("Pie", "private", "unpublished")
	stew := cousin.addRecipe("Stew", "private", "unpublished", "family")
	// She edited a relative's recipe, so its history names her.
	home.exec(`UPDATE recipe_revisions SET editor_id='grandma' WHERE recipe_id='` + stew + `'`)
	waitingLink := home.requestLink("grandma@example.test", "")

	admin.call(http.StatusOK, http.MethodDelete, "/api/admin/users/grandma?give_to=admin", nil, nil)

	grandma.call(http.StatusUnauthorized, http.MethodGet, "/api/recipes", nil, nil)
	if status := home.openLink(waitingLink); status == http.StatusOK {
		t.Error("a sign-in link from before the removal let her back in")
	}
	if home.requestLink("grandma@example.test", "") != "" {
		t.Error("a removed person got a new sign-in link")
	}

	for _, id := range []string{soup, pie} {
		var got recipe
		admin.call(http.StatusOK, http.MethodGet, "/api/recipes/"+id, nil, &got)
		if got.OwnerID != "admin" || got.CreatorName != "Grandma Rose" || !got.CanEdit {
			t.Errorf("%s is owned by %q and credits %q", got.Title, got.OwnerID, got.CreatorName)
		}
	}
	if status := callAPI(home.handler, http.MethodGet, "/api/public/recipes/"+soup, nil, nil).Code; status != http.StatusNotFound {
		t.Errorf("her public recipe stayed public: %d", status)
	}
	// It is still in the family cookbook, where a relative cooks from it.
	cousin.call(http.StatusOK, http.MethodGet, "/api/recipes/"+soup, nil, nil)
	cousin.call(http.StatusNotFound, http.MethodGet, "/api/recipes/"+pie, nil, nil)

	var history []recipeRevision
	cousin.call(http.StatusOK, http.MethodGet, "/api/recipes/"+stew+"/revisions", nil, &history)
	if len(history) != 1 || history[0].EditorName != "" {
		t.Errorf("history after the removal: %+v", history)
	}

	var book cookbook
	admin.call(http.StatusOK, http.MethodGet, "/api/cookbooks/hers", nil, &book)
	if book.OwnerID != "admin" || book.IsMember || book.Visibility != visibilityPrivate {
		t.Errorf("her cookbook: %+v", book)
	}
	cousin.call(http.StatusOK, http.MethodGet, "/api/cookbooks/hers", nil, nil)
	admin.call(http.StatusOK, http.MethodGet, "/api/courses/butter", nil, nil)
	var menu struct {
		CreatorName string `json:"creator_name"`
	}
	admin.call(http.StatusOK, http.MethodGet, "/api/menus/"+grandmaMenu, nil, &menu)
	if menu.CreatorName != "Grandma Rose" {
		t.Errorf("her menu credits %q", menu.CreatorName)
	}
	var traces int
	if err := home.db.QueryRow(`SELECT (SELECT COUNT(*) FROM users WHERE id='grandma')+(SELECT COUNT(*) FROM creator_profiles WHERE user_id='grandma')+(SELECT COUNT(*) FROM invitations WHERE id='to-friend')+(SELECT COUNT(*) FROM pragma_foreign_key_check)`).Scan(&traces); err != nil || traces != 0 {
		t.Errorf("%d traces left, err=%v", traces, err)
	}
	if err := home.db.QueryRow(`SELECT COUNT(*) FROM audit_events WHERE action='account.remove' AND actor_id='admin' AND resource_id='grandma'`).Scan(&traces); err != nil || traces != 1 {
		t.Errorf("the activity log has %d entries for the removal, err=%v", traces, err)
	}
}

func TestRemovingAPersonDoesNotRevealAPrivateName(t *testing.T) {
	home, admin, grandma, _ := newHouseholdWithGrandma(t)
	home.exec(`UPDATE creator_profiles SET visibility='private'`)
	private := grandma.addRecipe("Pie", "private", "unpublished")
	public := grandma.addRecipe("Soup", "public", "published")
	admin.call(http.StatusOK, http.MethodDelete, "/api/admin/users/grandma?give_to=cousin", nil, nil)
	for id, want := range map[string]string{private: "", public: "Grandma Rose"} {
		var name string
		if err := home.db.QueryRow(`SELECT creator_name FROM recipes WHERE id=? AND owner_id='cousin'`, id).Scan(&name); err != nil || name != want {
			t.Errorf("recipe credits %q, want %q, err=%v", name, want, err)
		}
	}
}

func TestOnlyWhoeverManagesRolesCanRemoveAPerson(t *testing.T) {
	home, admin, _, cousin := newHouseholdWithGrandma(t)
	const address = "/api/admin/users/"
	cousin.call(http.StatusForbidden, http.MethodDelete, address+"grandma?give_to=cousin", nil, nil)
	if status := callAPI(home.handler, http.MethodDelete, address+"grandma?give_to=cousin", nil, nil).Code; status != http.StatusUnauthorized {
		t.Errorf("signed-out visitor: %d", status)
	}
	admin.call(http.StatusConflict, http.MethodDelete, address+"admin?give_to=cousin", nil, nil)
	admin.call(http.StatusNotFound, http.MethodDelete, address+"nobody?give_to=cousin", nil, nil)
	for _, recipient := range []string{"", "nobody", "grandma"} {
		admin.call(http.StatusBadRequest, http.MethodDelete, address+"grandma?give_to="+recipient, nil, nil)
	}

	// Once somebody is the instance owner, only they can, and nobody can remove them.
	home.exec(`UPDATE instance_authority SET owner_user_id='cousin',owner_claimed_at='now',generation=1`)
	admin.call(http.StatusForbidden, http.MethodDelete, address+"grandma?give_to=admin", nil, nil)
	admin.call(http.StatusForbidden, http.MethodDelete, address+"cousin?give_to=admin", nil, nil)
	home.exec(`UPDATE sessions SET created_at='2020-01-01T00:00:00Z' WHERE user_id='cousin'`)
	if body := callAPI(home.handler, http.MethodDelete, address+"grandma?give_to=admin", nil, cousin.cookie).Body.String(); !strings.Contains(body, "reauthentication_required") {
		t.Errorf("an old sign-in was enough: %s", body)
	}
	var people int
	if err := home.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&people); err != nil || people != 3 {
		t.Errorf("%d people left, err=%v", people, err)
	}
}

func TestDeletingAndLeavingACookbook(t *testing.T) {
	home, admin, grandma, cousin := newHouseholdWithGrandma(t)
	stranger := home.join("stranger")
	soup := grandma.addRecipe("Soup", "private", "unpublished", "family")
	stew := cousin.addRecipe("Stew", "private", "unpublished", "family")

	// Only someone who was invited can leave, and only for themselves.
	stranger.call(http.StatusNotFound, http.MethodDelete, "/api/cookbooks/family/members?user_id=stranger", nil, nil)
	stranger.call(http.StatusForbidden, http.MethodDelete, "/api/cookbooks/family/members?user_id=grandma", nil, nil)
	cousin.call(http.StatusBadRequest, http.MethodDelete, "/api/cookbooks/family/members?user_id=cousin", nil, nil)
	var before cookbook
	grandma.call(http.StatusOK, http.MethodGet, "/api/cookbooks/family", nil, &before)
	grandma.call(http.StatusOK, http.MethodDelete, "/api/cookbooks/family/members?user_id=grandma", nil, nil)
	if !before.IsMember {
		t.Error("the page can't tell that she could leave")
	}
	grandma.call(http.StatusNotFound, http.MethodGet, "/api/cookbooks/family", nil, nil)
	grandma.call(http.StatusNotFound, http.MethodGet, "/api/recipes/"+stew, nil, nil)
	cousin.call(http.StatusNotFound, http.MethodGet, "/api/recipes/"+soup, nil, nil)

	// Being an administrator, a member, or signed in is not enough to delete.
	for _, person := range []*testMember{stranger, admin, cousin} {
		person.call(http.StatusNotFound, http.MethodDelete, "/api/cookbooks/hers", nil, nil)
	}
	kept := grandma.addRecipe("Pie", "private", "unpublished", "hers")
	cousin.call(http.StatusOK, http.MethodGet, "/api/recipes/"+kept, nil, nil)
	grandma.call(http.StatusOK, http.MethodDelete, "/api/cookbooks/hers", nil, nil)
	grandma.call(http.StatusNotFound, http.MethodGet, "/api/cookbooks/hers", nil, nil)
	grandma.call(http.StatusOK, http.MethodGet, "/api/recipes/"+kept, nil, nil)
	cousin.call(http.StatusNotFound, http.MethodGet, "/api/recipes/"+kept, nil, nil)
	var books []json.RawMessage
	cousin.call(http.StatusOK, http.MethodGet, "/api/cookbooks", nil, &books)
	if len(books) != 1 {
		t.Errorf("%d cookbooks left, want 1", len(books))
	}
}
