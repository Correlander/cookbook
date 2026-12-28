package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	familyMenuID    = "11111111111111111111111111111111"
	familyRecipeID  = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	secretRecipeID  = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	familyDishEntry = "22222222222222222222222222222222"
	secretDishEntry = "33333333333333333333333333333333"
)

type mealPlanSite struct {
	handler http.Handler
	cookies map[string]*http.Cookie
	exec    func(query string, args ...any)
	count   func(query string) int
}

// newMealPlanSite has a menu with one dish from the family cookbook and one
// that is in no cookbook.
func newMealPlanSite(t *testing.T) mealPlanSite {
	t.Helper()
	db := testDatabase(t)
	site := mealPlanSite{handler: handlerWithAuth(db, testAuth(db)), cookies: map[string]*http.Cookie{"visitor": nil}}
	site.exec = func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	site.count = func(query string) int {
		t.Helper()
		var n int
		if err := db.QueryRow(query).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, person := range []string{"owner", "viewer", "editor", "unrelated", "admin"} {
		site.exec(`INSERT INTO users(id,email,display_name,is_admin,created_at) VALUES(?,?,?,?,'now')`, person, person+"@example.test", person, person == "admin")
		token, _, err := issueSession(db, person)
		if err != nil {
			t.Fatal(err)
		}
		site.cookies[person] = &http.Cookie{Name: sessionCookie, Value: token}
	}
	for id, title := range map[string]string{familyRecipeID: "Family stew", secretRecipeID: "Secret cake"} {
		site.exec(`INSERT INTO recipes(id,owner_id,creator_name,title,visibility,edit_policy,version,created_at,updated_at) VALUES(?,'owner','Owner',?,'private','owner_only',1,'now','now')`, id, title)
	}
	site.exec(`INSERT INTO cookbooks(id,owner_id,title,created_at,updated_at) VALUES('family','owner','Family','now','now')`)
	site.exec(`INSERT INTO cookbook_memberships(cookbook_id,user_id,role,created_at) VALUES('family','viewer','viewer','now'),('family','editor','editor','now')`)
	site.exec(`INSERT INTO cookbook_recipes(cookbook_id,recipe_id,added_by,created_at) VALUES('family',?,'owner','now')`, familyRecipeID)
	instanceID, err := currentLibraryInstanceID(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	site.exec(`INSERT INTO meal_menus(id,owner_id,title,created_at,updated_at) VALUES(?,'owner','Sunday','2026-12-20T10:00:00Z','2026-12-20T10:00:00Z')`, familyMenuID)
	site.exec(`INSERT INTO meal_menu_entries(id,menu_id,position,local_instance_id,local_recipe_id) VALUES(?,?,0,?,?),(?,?,1,?,?)`,
		familyDishEntry, familyMenuID, instanceID, familyRecipeID, secretDishEntry, familyMenuID, instanceID, secretRecipeID)
	return site
}

func (s mealPlanSite) read(t *testing.T, person string) (mealPlanResponse, string) {
	t.Helper()
	response := callAPI(s.handler, http.MethodGet, "/api/menus/"+familyMenuID+"/plan", nil, s.cookies[person])
	var plan mealPlanResponse
	if response.Code != http.StatusOK || json.Unmarshal(response.Body.Bytes(), &plan) != nil {
		t.Fatalf("%s read plan status=%d body=%s", person, response.Code, response.Body)
	}
	if !strings.Contains(response.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("plan may be cached: %q", response.Header().Get("Cache-Control"))
	}
	return plan, response.Body.String()
}

func (s mealPlanSite) change(person string, change map[string]any) (int, string) {
	response := callAPI(s.handler, http.MethodPatch, "/api/menus/"+familyMenuID+"/plan", change, s.cookies[person])
	return response.Code, response.Body.String()
}

func (s mealPlanSite) mustChange(t *testing.T, person string, change map[string]any) {
	t.Helper()
	if status, body := s.change(person, change); status != http.StatusOK {
		t.Fatalf("%s change %v status=%d body=%s", person, change, status, body)
	}
}

func TestEveryMemberSharesOneMealPlan(t *testing.T) {
	site := newMealPlanSite(t)
	people := 1
	for _, person := range []string{"owner", "viewer", "editor", "unrelated", "admin"} {
		people++
		site.mustChange(t, person, map[string]any{"action": "set_people", "people": people})
		for _, reader := range []string{"owner", "viewer", "editor", "unrelated", "admin"} {
			if plan, body := site.read(t, reader); plan.People == nil || *plan.People != people {
				t.Fatalf("%s doesn't see what %s set: %s", reader, person, body)
			}
		}
		menu := callAPI(site.handler, http.MethodGet, "/api/menus/"+familyMenuID, nil, site.cookies[person])
		if menu.Code != http.StatusOK || strings.Contains(menu.Body.String(), `"yours":true`) != (person == "owner") {
			t.Fatalf("%s open menu status=%d body=%s", person, menu.Code, menu.Body)
		}
		if person == "owner" {
			continue
		}
		for _, attempt := range []struct {
			method, path string
			body         any
		}{
			{http.MethodPut, "", map[string]any{"title": "Taken over", "note": "", "version": 1}},
			{http.MethodDelete, "?version=1", nil},
			{http.MethodPost, "/entries", map[string]any{"recipe_id": familyRecipeID, "version": 1}},
			{http.MethodPut, "/entries/order", map[string]any{"entry_ids": []string{secretDishEntry, familyDishEntry}, "version": 1}},
			{http.MethodPut, "/entries/" + familyDishEntry, map[string]any{"label": "Mine", "version": 1}},
			{http.MethodDelete, "/entries/" + familyDishEntry + "?version=1", nil},
		} {
			response := callAPI(site.handler, attempt.method, "/api/menus/"+familyMenuID+attempt.path, attempt.body, site.cookies[person])
			if response.Code != http.StatusNotFound {
				t.Fatalf("%s changed someone else's menu with %s %s: status=%d body=%s", person, attempt.method, attempt.path, response.Code, response.Body)
			}
		}
	}
	if status := callAPI(site.handler, http.MethodGet, "/api/menus/"+familyMenuID+"/plan", nil, nil).Code; status != http.StatusUnauthorized {
		t.Fatalf("visitor read the plan: status=%d", status)
	}
	if status, _ := site.change("visitor", map[string]any{"action": "clear_steps"}); status != http.StatusUnauthorized {
		t.Fatalf("visitor changed the plan: status=%d", status)
	}
	if n := site.count(`SELECT COUNT(*) FROM audit_events`); n != 0 {
		t.Fatalf("cooking taps filled the audit log with %d events", n)
	}
	if n := site.count(`SELECT version FROM meal_menus`); n != 1 {
		t.Fatalf("cooking changed the menu version to %d, which would refuse the owner's edits", n)
	}
}

func TestMealPlanLeavesOutTrashedDishes(t *testing.T) {
	site := newMealPlanSite(t)
	site.mustChange(t, "owner", map[string]any{"action": "set_step", "entry_id": secretDishEntry, "from": nil, "step": 1})
	site.mustChange(t, "owner", map[string]any{"action": "set_bought", "items": []map[string]any{
		{"entry_id": familyDishEntry, "key": "butter", "amount": "50 g"},
		{"entry_id": secretDishEntry, "key": "butter", "amount": "200 g"},
		{"entry_id": secretDishEntry, "key": "saffron", "amount": "1 pinch"},
	}})
	for _, person := range []string{"owner", "viewer", "unrelated", "admin"} {
		if plan, body := site.read(t, person); plan.Dishes[familyDishEntry].Bought["butter"] != "50 g" || plan.Dishes[secretDishEntry].Bought["saffron"] != "1 pinch" {
			t.Fatalf("%s sees the wrong dishes: %s", person, body)
		}
	}
	site.exec(`UPDATE recipes SET deleted_at='now' WHERE id=?`, secretRecipeID)
	if plan, body := site.read(t, "viewer"); strings.Contains(body, "saffron") || strings.Contains(body, "200 g") || strings.Contains(body, secretDishEntry) || plan.Dishes[familyDishEntry].Bought["butter"] != "50 g" {
		t.Fatalf("the plan shows a dish in the trash: %s", body)
	}
	for _, change := range []map[string]any{
		{"action": "set_step", "entry_id": secretDishEntry, "from": 1, "step": 2},
		{"action": "set_minutes", "entry_id": secretDishEntry, "minutes": 5},
		{"action": "set_bought", "items": []map[string]any{{"entry_id": secretDishEntry, "key": "saffron", "amount": nil}}},
	} {
		status, body := site.change("viewer", change)
		if status != http.StatusNotFound || strings.Contains(body, "Secret") {
			t.Fatalf("viewer changed a dish in the trash: status=%d body=%s", status, body)
		}
	}
	// Taking the recipe out of the trash brings its progress back.
	site.exec(`UPDATE recipes SET deleted_at=NULL WHERE id=?`, secretRecipeID)
	if plan, body := site.read(t, "viewer"); *plan.Dishes[secretDishEntry].Step != 1 || plan.Dishes[secretDishEntry].Bought["saffron"] != "1 pinch" {
		t.Fatalf("the dish was lost while its recipe was in the trash: %s", body)
	}
}

func TestMealPlanKeepsEveryonesTaps(t *testing.T) {
	site := newMealPlanSite(t)
	site.mustChange(t, "owner", map[string]any{"action": "set_step", "entry_id": familyDishEntry, "from": nil, "step": 0})
	site.mustChange(t, "viewer", map[string]any{"action": "set_bought", "items": []map[string]any{{"entry_id": familyDishEntry, "key": "onion", "amount": "2"}}})
	site.mustChange(t, "owner", map[string]any{"action": "set_step", "entry_id": familyDishEntry, "from": 0, "step": 1})
	// The editor's phone still shows step 0.
	if status, body := site.change("editor", map[string]any{"action": "set_step", "entry_id": familyDishEntry, "from": 0, "step": 1}); status != http.StatusConflict || !strings.Contains(body, "meal_plan_changed") {
		t.Fatalf("a phone that was behind moved the dish: status=%d body=%s", status, body)
	}
	plan, body := site.read(t, "editor")
	if dish := plan.Dishes[familyDishEntry]; dish.Step == nil || *dish.Step != 1 || dish.Bought["onion"] != "2" {
		t.Fatalf("a tap was lost: %s", body)
	}
	// Reordering keeps progress. Removing a dish drops it.
	order := callAPI(site.handler, http.MethodPut, "/api/menus/"+familyMenuID+"/entries/order", map[string]any{"entry_ids": []string{secretDishEntry, familyDishEntry}, "version": 1}, site.cookies["owner"])
	if order.Code != http.StatusOK {
		t.Fatalf("reorder status=%d body=%s", order.Code, order.Body)
	}
	if plan, body = site.read(t, "viewer"); plan.MenuVersion != 2 || *plan.Dishes[familyDishEntry].Step != 1 {
		t.Fatalf("reordering lost progress: %s", body)
	}
	site.mustChange(t, "viewer", map[string]any{"action": "clear_bought"})
	if plan, body = site.read(t, "viewer"); len(plan.Dishes[familyDishEntry].Bought) != 0 || *plan.Dishes[familyDishEntry].Step != 1 {
		t.Fatalf("unticking all changed something else: %s", body)
	}
	site.mustChange(t, "viewer", map[string]any{"action": "clear_steps"})
	if plan, body = site.read(t, "viewer"); plan.Dishes[familyDishEntry].Step != nil {
		t.Fatalf("starting over kept a step: %s", body)
	}
	if deleted := callAPI(site.handler, http.MethodDelete, "/api/menus/"+familyMenuID+"?version=2", nil, site.cookies["owner"]); deleted.Code != http.StatusOK || site.count(`SELECT COUNT(*) FROM meal_plans`) != 0 {
		t.Fatalf("deleting the menu left its plan: status=%d", deleted.Code)
	}
}

func TestMealPlanForgetsAFinishedMealButNotItsSettings(t *testing.T) {
	site := newMealPlanSite(t)
	start := func(servedAgo time.Duration) {
		site.mustChange(t, "owner", map[string]any{"action": "clear_steps"})
		for _, change := range []map[string]any{
			{"action": "set_people", "people": 6},
			{"action": "set_minutes", "entry_id": familyDishEntry, "minutes": 40},
			{"action": "set_step", "entry_id": familyDishEntry, "from": nil, "step": 1},
			{"action": "set_bought", "items": []map[string]any{{"entry_id": familyDishEntry, "key": "salt", "amount": ""}}},
			{"action": "set_serve_at", "serve_at": time.Now().Add(-servedAgo).UnixMilli()},
		} {
			site.mustChange(t, "owner", change)
		}
	}
	start(5 * time.Hour)
	if plan, body := site.read(t, "viewer"); plan.ServeAt == nil || plan.Dishes[familyDishEntry].Step == nil {
		t.Fatalf("a meal still on the table was forgotten: %s", body)
	}
	start(7 * time.Hour)
	plan, body := site.read(t, "viewer")
	if dish := plan.Dishes[familyDishEntry]; plan.ServeAt != nil || dish.Step != nil || len(dish.Bought) != 0 || *plan.People != 6 || *dish.Minutes != 40 {
		t.Fatalf("finished meal: %s", body)
	}
}

func TestMealPlanRefusesInvalidChanges(t *testing.T) {
	site := newMealPlanSite(t)
	for _, change := range []map[string]any{
		{},
		{"action": "unknown"},
		{"action": "set_people", "people": 0},
		{"action": "set_people", "people": 1001},
		{"action": "set_people", "surprise": true},
		{"action": "set_serve_at", "serve_at": -1},
		{"action": "set_minutes", "entry_id": familyDishEntry},
		{"action": "set_minutes", "entry_id": familyDishEntry, "minutes": 2881},
		{"action": "set_step", "entry_id": familyDishEntry, "step": -1},
		{"action": "set_step", "entry_id": familyDishEntry, "step": 201},
		{"action": "set_bought", "items": []any{}},
		{"action": "set_bought", "items": []map[string]any{{"entry_id": familyDishEntry, "key": strings.Repeat("x", 301), "amount": "1"}}},
	} {
		if status, body := site.change("owner", change); status != http.StatusBadRequest {
			t.Errorf("%v accepted: status=%d body=%s", change, status, body)
		}
	}
	if status, _ := site.change("owner", map[string]any{"action": "set_step", "entry_id": "44444444444444444444444444444444", "step": 1}); status != http.StatusNotFound {
		t.Errorf("a dish from another menu was accepted: status=%d", status)
	}
	if n := site.count(`SELECT COUNT(*) FROM meal_plans`); n != 0 {
		t.Errorf("refused changes were saved")
	}
}
