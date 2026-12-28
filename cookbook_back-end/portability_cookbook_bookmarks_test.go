package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestPortableExportImportPreservesCookbookReferenceIdentityOnly(t *testing.T) {
	db := testDatabase(t)
	if _, err := db.Exec(`INSERT INTO users(id,email,display_name,created_at) VALUES
		('reader','reader@example.test','Reader','now'),
		('importer','importer@example.test','Importer','now'),
		('other','other@example.test','Other','now');
		INSERT INTO cookbooks(id,owner_id,title,description,visibility,created_at,updated_at)
		VALUES('source-book','reader','Owned source title','Owned source description','private','now','now')`); err != nil {
		t.Fatal(err)
	}
	instanceID, err := currentLibraryInstanceID(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	foreignInstanceID := strings.Repeat("f", 32)
	createdAt := "2026-11-04T01:00:00.123456789Z"
	if _, err := db.Exec(`INSERT INTO cookbook_bookmarks(id,user_id,local_instance_id,local_cookbook_id,created_at) VALUES
		('owned-reference','reader',?,'source-book',?),
		('foreign-reference','reader',?,'remote-book',?),
		('other-reference','other',?,'must-not-export','now')`, instanceID, createdAt, foreignInstanceID, createdAt, instanceID); err != nil {
		t.Fatal(err)
	}
	h := apiHandler{db: db}
	manifest, bundle := exportPortableBookmarkManifest(t, h, "reader")
	if bundle.Format != portableFormat || len(bundle.Cookbooks) != 1 {
		t.Fatalf("export format/cookbooks=%q/%d", bundle.Format, len(bundle.Cookbooks))
	}
	bookmarks, err := portableCookbookBookmarksFromBundle(bundle)
	if err != nil || len(bookmarks) != 2 {
		t.Fatalf("cookbook bookmarks=%+v err=%v manifest=%s", bookmarks, err, manifest)
	}
	byID := make(map[string]portableCookbookBookmark)
	for _, bookmark := range bookmarks {
		byID[bookmark.LocalCookbookID] = bookmark
	}
	if byID["source-book"].LocalInstanceID != instanceID || byID["source-book"].CreatedAt != createdAt || byID["remote-book"].LocalInstanceID != foreignInstanceID {
		t.Fatalf("export did not preserve exact reference identities: %+v", bookmarks)
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(manifest, &raw); err != nil {
		t.Fatal(err)
	}
	var rawBookmarks []map[string]json.RawMessage
	if err := json.Unmarshal(raw["cookbook_bookmarks"], &rawBookmarks); err != nil || len(rawBookmarks) != 2 {
		t.Fatalf("raw cookbook bookmark fields=%s err=%v", raw["cookbook_bookmarks"], err)
	}
	for _, item := range rawBookmarks {
		if len(item) != 3 || item["local_instance_id"] == nil || item["local_cookbook_id"] == nil || item["created_at"] == nil {
			t.Fatalf("bookmark exported fields other than namespace, ID and time: %v", item)
		}
	}
	if strings.Contains(string(manifest), "must-not-export") {
		t.Fatal("export included another account's saved reference")
	}
	archive := portableBookmarkArchive(t, bundle, nil)
	imported := importPortableBookmarkArchive(t, h, "importer", archive)
	if imported.Code != http.StatusCreated {
		t.Fatalf("import status=%d body=%s", imported.Code, imported.Body)
	}
	var importedTarget, importedNamespace, importedTime string
	if err := db.QueryRow(`SELECT local_cookbook_id,local_instance_id,created_at FROM cookbook_bookmarks WHERE user_id='importer' AND local_cookbook_id='source-book'`).Scan(&importedTarget, &importedNamespace, &importedTime); err != nil || importedTarget != "source-book" || importedNamespace != instanceID || importedTime != createdAt {
		t.Fatalf("imported source identity target=%q namespace=%q time=%q err=%v", importedTarget, importedNamespace, importedTime, err)
	}
	var copiedID string
	if err := db.QueryRow(`SELECT id FROM cookbooks WHERE owner_id='importer' AND title='Owned source title'`).Scan(&copiedID); err != nil || copiedID == "source-book" {
		t.Fatalf("imported cookbook copy id=%q err=%v", copiedID, err)
	}
	list := callCreatorProfileAPI(t, h, http.MethodGet, cookbookBookmarkRoute, "importer", nil)
	var page CookbookBookmarkPage
	if list.Code != http.StatusOK || json.Unmarshal(list.Body.Bytes(), &page) != nil || page.Total != 2 || len(page.Items) != 2 {
		t.Fatalf("imported bookmark list status=%d body=%s", list.Code, list.Body)
	}
	for _, item := range page.Items {
		if item.Availability == "unavailable" && item.Cookbook == nil && item.Target == nil {
			continue // The bookmark for another site.
		}
		if item.Cookbook == nil || item.Cookbook.ID != "source-book" {
			t.Fatalf("import rebound reference to the copied cookbook: %+v", item)
		}
	}
}

func TestPortableCookbookBookmarkValidation(t *testing.T) {
	base := completePortableBundle(portableBundle{})
	if err := validatePortableBundle(base); err != nil {
		t.Fatalf("valid empty archive rejected: %v", err)
	}
	for _, raw := range []json.RawMessage{nil, json.RawMessage("null"), json.RawMessage("{}"), json.RawMessage(`[{"local_instance_id":"bad","local_cookbook_id":"book","created_at":"2026-11-04T00:00:00Z"}]`), json.RawMessage(`[{"local_instance_id":"` + strings.Repeat("a", 32) + `","local_cookbook_id":"book","created_at":"bad"}]`), json.RawMessage(`[{"local_instance_id":"` + strings.Repeat("a", 32) + `","local_cookbook_id":"book","created_at":"2026-11-04T00:00:00Z","title":"stale"}]`)} {
		candidate := base
		candidate.CookbookBookmarks = raw
		if err := validatePortableBundle(candidate); err == nil {
			t.Errorf("invalid cookbook_bookmarks accepted: %s", raw)
		}
	}
	validBookmark := portableCookbookBookmark{LocalInstanceID: strings.Repeat("a", 32), LocalCookbookID: "book", CreatedAt: "2026-11-04T00:00:00Z"}
	encodedBookmark, err := json.Marshal([]portableCookbookBookmark{validBookmark})
	if err != nil {
		t.Fatal(err)
	}
	base.CookbookBookmarks = encodedBookmark
	if err := validatePortableBundle(base); err != nil {
		t.Fatalf("valid reference rejected: %v", err)
	}
	if _, err := readPortableManifest(t, strings.Replace(marshalPortableBundle(t, base), `"local_cookbook_id"`, `"title":"stale","local_cookbook_id"`, 1)); err == nil {
		t.Fatal("archive accepted unknown cookbook bookmark fields")
	}
}

func TestPortableCookbookBookmarkImportFailureIsAtomic(t *testing.T) {
	db := testDatabase(t)
	if _, err := db.Exec(`INSERT INTO users(id,email,display_name,created_at) VALUES('importer','importer@example.test','Importer','now')`); err != nil {
		t.Fatal(err)
	}
	bundle := completePortableBundle(portableBundle{
		Cookbooks:         []portableCookbook{{ID: "copied", Title: "Copy", Visibility: "private", RecipeIDs: []string{}}},
		CookbookBookmarks: json.RawMessage(`[{"local_instance_id":"` + strings.Repeat("z", 32) + `","local_cookbook_id":"bad","created_at":"2026-11-04T00:00:00Z"}]`),
	})
	response := importPortableBookmarkArchive(t, apiHandler{db: db}, "importer", portableBookmarkArchive(t, bundle, nil))
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid reference import status=%d body=%s", response.Code, response.Body)
	}
	var cookbooks, bookmarks int
	if err := db.QueryRow(`SELECT COUNT(*) FROM cookbooks`).Scan(&cookbooks); err != nil || cookbooks != 0 {
		t.Fatalf("malformed import created cookbooks=%d err=%v", cookbooks, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM cookbook_bookmarks`).Scan(&bookmarks); err != nil || bookmarks != 0 {
		t.Fatalf("malformed import created bookmarks=%d err=%v", bookmarks, err)
	}
}

func TestPortableCookbookBookmarkDatabaseFailureRollsBackImportedCopy(t *testing.T) {
	db := testDatabase(t)
	if _, err := db.Exec(`INSERT INTO users(id,email,display_name,created_at) VALUES('importer','importer@example.test','Importer','now');
		CREATE TRIGGER reject_cookbook_bookmark_import BEFORE INSERT ON cookbook_bookmarks
		BEGIN SELECT RAISE(ABORT,'forced cookbook bookmark failure'); END`); err != nil {
		t.Fatal(err)
	}
	instanceID, err := currentLibraryInstanceID(context.Background(), db)
	if err != nil {
		t.Fatal(err)
	}
	bookmarkJSON, _ := json.Marshal([]portableCookbookBookmark{{LocalInstanceID: instanceID, LocalCookbookID: "source-book", CreatedAt: "2026-11-04T00:00:00Z"}})
	bundle := completePortableBundle(portableBundle{
		Cookbooks:         []portableCookbook{{ID: "source-book", Title: "Copy", Visibility: "private", RecipeIDs: []string{}}},
		CookbookBookmarks: bookmarkJSON,
	})
	response := importPortableBookmarkArchive(t, apiHandler{db: db}, "importer", portableBookmarkArchive(t, bundle, nil))
	if response.Code != http.StatusInternalServerError {
		t.Fatalf("forced database failure status=%d body=%s", response.Code, response.Body)
	}
	var cookbooks, bookmarks int
	if err := db.QueryRow(`SELECT COUNT(*) FROM cookbooks WHERE owner_id='importer'`).Scan(&cookbooks); err != nil || cookbooks != 0 {
		t.Fatalf("failed import retained copied cookbook count=%d err=%v", cookbooks, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM cookbook_bookmarks WHERE user_id='importer'`).Scan(&bookmarks); err != nil || bookmarks != 0 {
		t.Fatalf("failed import retained bookmarks count=%d err=%v", bookmarks, err)
	}
}

func TestPortableCookbookRecipeAssociationsAreReciprocalAndAtomic(t *testing.T) {
	for _, test := range []struct {
		name        string
		bookRecipes []string
		recipeBooks []string
		status      int
		copies      int
	}{
		{name: "both sides", bookRecipes: []string{"source-recipe"}, recipeBooks: []string{"source-book"}, status: http.StatusCreated, copies: 1},
		{name: "recipe side only", recipeBooks: []string{"source-book"}, status: http.StatusBadRequest},
		{name: "cookbook side only", bookRecipes: []string{"source-recipe"}, status: http.StatusBadRequest},
	} {
		t.Run(test.name, func(t *testing.T) {
			db := testDatabase(t)
			if _, err := db.Exec(`INSERT INTO users(id,email,display_name,created_at) VALUES('importer','importer@example.test','Importer','now')`); err != nil {
				t.Fatal(err)
			}
			bundle := completePortableBundle(portableBundle{
				Cookbooks: []portableCookbook{{ID: "source-book", Title: "Source cookbook", Visibility: "private", RecipeIDs: test.bookRecipes}},
				Recipes:   []portableRecipe{{ID: "source-recipe", CreatorName: "Recipe creator", Title: "Source recipe", Ingredients: []ingredient{}, Steps: []recipeStep{}, Servings: 1, Tags: []string{}, Visibility: "private", EditPolicy: "owner_only", CookbookIDs: test.recipeBooks}},
			})
			response := importPortableBookmarkArchive(t, apiHandler{db: db}, "importer", portableBookmarkArchive(t, bundle, nil))
			if response.Code != test.status {
				t.Fatalf("import status=%d body=%s", response.Code, response.Body)
			}
			var cookbooks, recipes, relationships int
			if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM cookbooks WHERE owner_id='importer'),(SELECT COUNT(*) FROM recipes WHERE owner_id='importer'),
				(SELECT COUNT(*) FROM cookbook_recipes cr JOIN cookbooks c ON c.id=cr.cookbook_id JOIN recipes r ON r.id=cr.recipe_id WHERE c.owner_id='importer' AND r.owner_id='importer')`).Scan(&cookbooks, &recipes, &relationships); err != nil {
				t.Fatal(err)
			}
			if cookbooks != test.copies || recipes != test.copies || relationships != test.copies {
				t.Fatalf("import left cookbooks=%d recipes=%d relationships=%d, want %d of each", cookbooks, recipes, relationships, test.copies)
			}
		})
	}
}
