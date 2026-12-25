package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"Cookbook_Database_Backend/internal/federation/exchangev2"
)

func stepTimesTestAPI(t *testing.T) (apiHandler, func(method, path, body string) *httptest.ResponseRecorder) {
	t.Helper()
	db := testDatabase(t)
	if _, err := db.Exec(`INSERT INTO users(id,email,display_name,created_at) VALUES('owner','owner@example.test','Owner','now'),('importer','importer@example.test','Importer','now')`); err != nil {
		t.Fatal(err)
	}
	h := apiHandler{db: db}
	return h, func(method, path, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader(body))
		request = request.WithContext(requestForUser(method, path, "owner").Context())
		response := httptest.NewRecorder()
		h.ServeHTTP(response, request)
		return response
	}
}

func TestRecipeStepTimesAreSavedExportedAndImported(t *testing.T) {
	h, call := stepTimesTestAPI(t)
	want := []recipeStep{{Text: "Season.", Minutes: 10}, {Text: "Roast.", Minutes: 90, HandsOff: true}, {Text: "Rest."}}
	created := call(http.MethodPost, "/api/recipes", `{"title":"Chicken","steps":[{"text":"Season.","minutes":10},{"text":"Roast.","minutes":90,"hands_off":true},{"text":"Rest."}]}`)
	var item recipe
	if err := json.Unmarshal(created.Body.Bytes(), &item); err != nil || created.Code != http.StatusOK {
		t.Fatalf("create status=%d body=%s err=%v", created.Code, created.Body, err)
	}
	read := call(http.MethodGet, "/api/recipes/"+item.ID, "")
	if err := json.Unmarshal(read.Body.Bytes(), &item); err != nil || !reflect.DeepEqual(item.Steps, want) {
		t.Fatalf("read steps=%+v err=%v", item.Steps, err)
	}

	manifest, bundle := exportPortableBookmarkManifest(t, h, "owner")
	if bundle.Format != portableFormatV11 || !reflect.DeepEqual(bundle.Recipes[0].Steps, want) {
		t.Fatalf("export format=%q steps=%+v", bundle.Format, bundle.Recipes[0].Steps)
	}
	archive, err := buildPortableExportArchive(manifest, "", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if imported := importPortableBookmarkArchive(t, h, "importer", archive); imported.Code != http.StatusCreated {
		t.Fatalf("import status=%d body=%s", imported.Code, imported.Body)
	}
	var stepsJSON string
	if err := h.db.QueryRow(`SELECT steps_json FROM recipes WHERE owner_id='importer'`).Scan(&stepsJSON); err != nil {
		t.Fatal(err)
	}
	var steps []recipeStep
	if err := json.Unmarshal([]byte(stepsJSON), &steps); err != nil || !reflect.DeepEqual(steps, want) {
		t.Fatalf("imported steps=%s err=%v", stepsJSON, err)
	}

	bundle.Format = portableFormatV10
	if err := validatePortableBundle(bundle); err == nil {
		t.Fatal("a v10 archive carried step times")
	}
	bundle.Recipes[0].Steps = []recipeStep{{Text: "Season."}}
	if err := validatePortableBundle(bundle); err != nil {
		t.Fatalf("a v10 archive without step times was rejected: %v", err)
	}
}

func TestRecipeStepMinutesMustFitInADay(t *testing.T) {
	_, call := stepTimesTestAPI(t)
	for minutes, status := range map[string]int{"-1": http.StatusBadRequest, "0": http.StatusOK, "1440": http.StatusOK, "1441": http.StatusBadRequest, "1.5": http.StatusBadRequest} {
		if response := call(http.MethodPost, "/api/recipes", `{"title":"Dish","steps":[{"text":"Cook.","minutes":`+minutes+`}]}`); response.Code != status {
			t.Errorf("minutes=%s status=%d body=%s", minutes, response.Code, response.Body)
		}
	}
}

func TestFederationLeavesOutStepTimes(t *testing.T) {
	source := federationRecipeSource{ID: testFederationID, CreatorName: "Ada", Title: "Chicken", Visibility: visibilityPublic, Steps: []recipeStep{{Text: "Roast.", Minutes: 90, HandsOff: true}}}
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	v1, err := serializeFederationEvent(testFederationOrigin, testFederationID, federationEventSnapshot, 1, now, true, true, source)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := serializeFederationV2Event(testFederationOrigin, newID(), exchangev2.RecipeSnapshot, 1, now, source, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var event struct {
		Recipe json.RawMessage `json:"recipe"`
	}
	if err := json.Unmarshal(v1, &event); err != nil {
		t.Fatal(err)
	}
	parsed, err := exchangev2.Decode(v2)
	if err != nil {
		t.Fatal(err)
	}
	for _, recipe := range [][]byte{event.Recipe, parsed.Payload} {
		var shared struct {
			Steps []map[string]any `json:"steps"`
		}
		if err := json.Unmarshal(recipe, &shared); err != nil || !reflect.DeepEqual(shared.Steps, []map[string]any{{"text": "Roast."}}) {
			t.Fatalf("shared recipe=%s err=%v", recipe, err)
		}
	}
}
