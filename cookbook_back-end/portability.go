package main

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"image"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"Cookbook_Database_Backend/internal/menus"
)

// maxImportBytes limits everything except photos, which is held in memory.
// Photos are only ever read one at a time, so their limit can be much larger.
const maxImportBytes = 100 << 20
const maxPortableArchiveBytes int64 = 2 << 30
const maxPortableMediaBytes = maxPortableArchiveBytes - maxImportBytes
const maxPortableRecipes = 10000
const maxImportManifestBytes = 40 << 20

// maxPortableDirectoryBytes limits the ZIP file list, which is read into memory
// before the entries in it can be counted.
const maxPortableDirectoryBytes = 16 << 20

// portableTransferTimeout replaces the server's usual limit, which is too short
// for a slow connection to move a large export.
const portableTransferTimeout = 30 * time.Minute
const maxPortableRelationships = 100_000
const maxPortableCourses = 1000
const maxPortableCourseLessons = 10000
const maxPortableCookbookBookmarks = 10000
const maxPortableCourseBookmarks = 10000
const portableFormatV6 = "cookbook-export-v6"
const portableFormatV7 = "cookbook-export-v7"
const portableFormatV9 = "cookbook-export-v9"
const portableFormatV10 = "cookbook-export-v10"
const portableFormatV11 = "cookbook-export-v11"
const portableFormatV5 = "cookbook-export-v5"
const portableFormatV4 = "cookbook-export-v4"
const portableFormatV3 = "cookbook-export-v3"
const portableFormat = "cookbook-export-v2"
const legacyPortableFormat = "cookbook-export-v1"

type portableBundle struct {
	Format                   string                       `json:"format"`
	Exported                 string                       `json:"exported_at"`
	Cookbooks                []portableCookbook           `json:"cookbooks"`
	Recipes                  []portableRecipe             `json:"recipes"`
	Bookmarks                []portableBookmark           `json:"bookmarks"`
	Attributions             []portableAttribution        `json:"attributions"`
	CookbookBookmarks        json.RawMessage              `json:"cookbook_bookmarks,omitempty"`
	CourseBookmarks          json.RawMessage              `json:"course_bookmarks,omitempty"`
	Courses                  *[]portableCourse            `json:"courses,omitempty"`
	OmittedCourseRecipeLinks *int                         `json:"omitted_course_recipe_links,omitempty"`
	Menus                    *[]portableMenu              `json:"menus,omitempty"`
	OmittedMenuRecipeLinks   *int                         `json:"omitted_menu_recipe_links,omitempty"`
	SnapshotEntries          *[]portableSnapshotReference `json:"snapshot_entries,omitempty"`
	snapshotFiles            map[string][]byte
}

// portableBookmark contains only the saved source identity and creation time.
// It never carries source content, media, authorization, or cached projections.
type portableBookmark struct {
	TargetKind      string `json:"target_kind"`
	LocalInstanceID string `json:"local_instance_id,omitempty"`
	LocalRecipeID   string `json:"local_recipe_id,omitempty"`
	RemoteObjectURI string `json:"remote_object_uri,omitempty"`
	CreatedAt       string `json:"created_at"`
}

type portableBookmarkIdentity struct {
	kind, instanceID, recipeID, objectURI string
}

type portableCookbookBookmark struct {
	LocalInstanceID string `json:"local_instance_id"`
	LocalCookbookID string `json:"local_cookbook_id"`
	CreatedAt       string `json:"created_at"`
}

type portableCookbookBookmarkIdentity struct {
	instanceID, cookbookID string
}

type portableCourseBookmark struct {
	LocalInstanceID string `json:"local_instance_id"`
	LocalCourseID   string `json:"local_course_id"`
	CreatedAt       string `json:"created_at"`
}

type portableCourseBookmarkIdentity struct{ instanceID, courseID string }

type portableCourse struct {
	ID          string                 `json:"id"`
	Title       string                 `json:"title"`
	Description string                 `json:"description"`
	CreatorName *string                `json:"creator_name,omitempty"`
	Visibility  string                 `json:"visibility"`
	Lessons     []portableCourseLesson `json:"lessons"`
}

// portableFormats lists every archive version in order, starting at v1.
var portableFormats = []string{legacyPortableFormat, portableFormat, portableFormatV3, portableFormatV4, portableFormatV5, portableFormatV6, portableFormatV7, portableFormatV8, portableFormatV9, portableFormatV10, portableFormatV11}

// portableFormatVersion returns the archive version, or 0 for an unknown format.
func portableFormatVersion(format string) int {
	return slices.Index(portableFormats, format) + 1
}

func portableFormatHasCourses(format string) bool {
	return portableFormatVersion(format) >= 7
}

func portableFormatHasSnapshots(format string) bool {
	return portableFormatVersion(format) >= 8
}

func validPortableCourseCreatorName(name string) bool {
	return utf8.ValidString(name) && !strings.ContainsRune(name, '\x00') && utf8.RuneCountInString(name) <= 80 && len(name) <= 320
}

type portableRawField struct {
	present bool
	value   json.RawMessage
}

func (field *portableRawField) UnmarshalJSON(data []byte) error {
	field.present = true
	field.value = append(field.value[:0], data...)
	return nil
}

type portableCourseVersionFields struct {
	CreatorName portableRawField `json:"creator_name"`
}

type portableCourseListVersionField struct {
	Courses portableRawField `json:"courses"`
}

type portableMenuVersionFields struct {
	CreatorName portableRawField `json:"creator_name"`
}

type portableMenuListVersionField struct {
	Menus portableRawField `json:"menus"`
}

func validatePortableMenuFieldVersion(manifest []byte, format string) error {
	var root portableMenuListVersionField
	if err := json.Unmarshal(manifest, &root); err != nil {
		return err
	}
	if !root.Menus.present {
		return nil
	}
	if portableFormatVersion(format) < 10 {
		return errors.New("menus are only supported from v10 archives")
	}
	if bytes.Equal(bytes.TrimSpace(root.Menus.value), []byte("null")) {
		return errors.New("v10 menus must be an array")
	}
	var values []portableMenuVersionFields
	if err := json.Unmarshal(root.Menus.value, &values); err != nil {
		return errors.New("invalid portable menus")
	}
	for _, menu := range values {
		trimmed := bytes.TrimSpace(menu.CreatorName.value)
		if !menu.CreatorName.present || len(trimmed) == 0 || trimmed[0] != '"' {
			return errors.New("v10 menu is missing creator_name")
		}
	}
	return nil
}

func validatePortableCourseFieldVersion(manifest []byte, format string) error {
	var root portableCourseListVersionField
	if err := json.Unmarshal(manifest, &root); err != nil {
		return err
	}
	if !root.Courses.present {
		return nil
	}
	if !portableFormatHasCourses(format) {
		return errors.New("courses are only supported from v7 archives")
	}
	if bytes.Equal(bytes.TrimSpace(root.Courses.value), []byte("null")) {
		return nil
	}
	var courses []portableCourseVersionFields
	if err := json.Unmarshal(root.Courses.value, &courses); err != nil {
		return errors.New("invalid portable courses")
	}
	for _, course := range courses {
		if portableFormatVersion(format) >= 9 {
			trimmed := bytes.TrimSpace(course.CreatorName.value)
			if !course.CreatorName.present || len(trimmed) == 0 || trimmed[0] != '"' {
				return errors.New("v9 or later course is missing creator_name")
			}
		} else if course.CreatorName.present {
			return errors.New("creator_name is only supported from v9 archives")
		}
	}
	return nil
}

type portableCourseLesson struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Content  string `json:"content"`
	Position int    `json:"position"`
	RecipeID string `json:"recipe_id,omitempty"`
}

var errPortableBookmarkLimitReached = errors.New("portable bookmark limit reached")
var errPortableCookbookBookmarkLimitReached = errors.New("portable cookbook bookmark limit reached")
var errPortableCourseBookmarkLimitReached = errors.New("portable course bookmark limit reached")
var errPortableExportTooLarge = errors.New("portable export too large")

type portableCookbook struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Visibility  string   `json:"visibility"`
	RecipeIDs   []string `json:"recipe_ids"`
}

type portableRecipe struct {
	ID             string       `json:"id"`
	CreatorName    string       `json:"creator_name"`
	SourceRecipeID string       `json:"source_recipe_id,omitempty"`
	Title          string       `json:"title"`
	Description    string       `json:"description"`
	Ingredients    []ingredient `json:"ingredients"`
	Steps          []recipeStep `json:"steps"`
	Servings       int          `json:"servings"`
	PrepTime       int          `json:"prep_time_minutes"`
	CookTime       int          `json:"cook_time_minutes"`
	Tags           []string     `json:"tags"`
	Visibility     string       `json:"visibility"`
	EditPolicy     string       `json:"edit_policy"`
	CookbookIDs    []string     `json:"cookbook_ids"`
	CreatedAt      string       `json:"created_at"`
	UpdatedAt      string       `json:"updated_at"`
	ImageFile      string       `json:"image_file,omitempty"`
}

func (h apiHandler) exportData(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	uid := authenticatedUser(r)
	omittedCourseLinks := 0
	emptyCourses := []portableCourse{}
	emptyMenus := []portableMenu{}
	emptySnapshotEntries := []portableSnapshotReference{}
	omittedMenuLinks := 0
	bundle := portableBundle{Format: portableFormatV11, Exported: time.Now().UTC().Format(time.RFC3339Nano), Cookbooks: []portableCookbook{}, Recipes: []portableRecipe{}, Bookmarks: []portableBookmark{}, Attributions: []portableAttribution{}, CookbookBookmarks: json.RawMessage("[]"), CourseBookmarks: json.RawMessage("[]"), Courses: &emptyCourses, OmittedCourseRecipeLinks: &omittedCourseLinks, Menus: &emptyMenus, OmittedMenuRecipeLinks: &omittedMenuLinks, SnapshotEntries: &emptySnapshotEntries}
	manifestSize := 128
	books, err := h.db.Query(`SELECT id,title,description,visibility FROM cookbooks WHERE owner_id=? ORDER BY id`, uid)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	bookSet := map[string]bool{}
	bookIndex := map[string]int{}
	for books.Next() {
		var book portableCookbook
		if err := books.Scan(&book.ID, &book.Title, &book.Description, &book.Visibility); err != nil {
			books.Close()
			writeError(w, 500, "storage_error")
			return
		}
		book.RecipeIDs = []string{}
		if len(bundle.Cookbooks) == 1000 {
			books.Close()
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
			return
		}
		encodedBook, err := json.Marshal(book)
		if err != nil || manifestSize+len(encodedBook)+1 > maxImportManifestBytes {
			books.Close()
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
			return
		}
		manifestSize += len(encodedBook) + 1
		bundle.Cookbooks = append(bundle.Cookbooks, book)
		bookSet[book.ID] = true
		bookIndex[book.ID] = len(bundle.Cookbooks) - 1
	}
	if err := books.Err(); err != nil {
		books.Close()
		writeError(w, 500, "storage_error")
		return
	}
	books.Close()
	rows, err := h.db.Query(`SELECT id,creator_name,source_recipe_id,title,description,ingredients_json,steps_json,servings,prep_time_minutes,cook_time_minutes,tags_json,visibility,edit_policy,created_at,updated_at,image_path FROM recipes WHERE owner_id=? AND deleted_at IS NULL ORDER BY id`, uid)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	recipeSet := map[string]bool{}
	recipeIndex := map[string]int{}
	for rows.Next() {
		var recipe portableRecipe
		var ingredients, steps, tags, imagePath string
		if err := rows.Scan(&recipe.ID, &recipe.CreatorName, &recipe.SourceRecipeID, &recipe.Title, &recipe.Description, &ingredients, &steps, &recipe.Servings, &recipe.PrepTime, &recipe.CookTime, &tags, &recipe.Visibility, &recipe.EditPolicy, &recipe.CreatedAt, &recipe.UpdatedAt, &imagePath); err != nil {
			rows.Close()
			writeError(w, 500, "storage_error")
			return
		}
		if json.Unmarshal([]byte(ingredients), &recipe.Ingredients) != nil || json.Unmarshal([]byte(steps), &recipe.Steps) != nil || json.Unmarshal([]byte(tags), &recipe.Tags) != nil {
			rows.Close()
			writeError(w, 500, "storage_error")
			return
		}
		if recipe.Ingredients == nil {
			recipe.Ingredients = []ingredient{}
		}
		if recipe.Steps == nil {
			recipe.Steps = []recipeStep{}
		}
		if recipe.Tags == nil {
			recipe.Tags = []string{}
		}
		recipe.CookbookIDs = []string{}
		if imagePath != "" {
			if !validStoredImageName(imagePath) {
				rows.Close()
				writeError(w, 500, "storage_error")
				return
			}
			recipe.ImageFile = imagePath
		}
		if len(bundle.Recipes) == maxPortableRecipes {
			rows.Close()
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
			return
		}
		encodedRecipe, err := json.Marshal(recipe)
		if err != nil || manifestSize+len(encodedRecipe)+1 > maxImportManifestBytes {
			rows.Close()
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
			return
		}
		manifestSize += len(encodedRecipe) + 1
		bundle.Recipes = append(bundle.Recipes, recipe)
		recipeSet[recipe.ID] = true
		recipeIndex[recipe.ID] = len(bundle.Recipes) - 1
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, 500, "storage_error")
		return
	}
	rows.Close()
	links, err := h.db.Query(`SELECT cr.cookbook_id,cr.recipe_id FROM cookbook_recipes cr JOIN cookbooks c ON c.id=cr.cookbook_id JOIN recipes r ON r.id=cr.recipe_id WHERE c.owner_id=? AND r.owner_id=? ORDER BY cr.cookbook_id,cr.recipe_id`, uid, uid)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	linkCount := 0
	for links.Next() {
		var bookID, recipeID string
		if err := links.Scan(&bookID, &recipeID); err != nil {
			links.Close()
			writeError(w, 500, "storage_error")
			return
		}
		if !bookSet[bookID] || !recipeSet[recipeID] {
			continue
		}
		linkCount++
		if linkCount > maxPortableRelationships {
			links.Close()
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
			return
		}
		bookPosition := bookIndex[bookID]
		recipePosition := recipeIndex[recipeID]
		encodedBookID, err := json.Marshal(bookID)
		if err != nil {
			links.Close()
			writeError(w, http.StatusInternalServerError, "storage_error")
			return
		}
		encodedRecipeID, err := json.Marshal(recipeID)
		if err != nil {
			links.Close()
			writeError(w, http.StatusInternalServerError, "storage_error")
			return
		}
		relationshipSize := len(encodedRecipeID) + len(encodedBookID)
		if len(bundle.Cookbooks[bookPosition].RecipeIDs) > 0 {
			relationshipSize++
		}
		if len(bundle.Recipes[recipePosition].CookbookIDs) > 0 {
			relationshipSize++
		}
		if manifestSize+relationshipSize > maxImportManifestBytes {
			links.Close()
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
			return
		}
		manifestSize += relationshipSize
		bundle.Cookbooks[bookPosition].RecipeIDs = append(bundle.Cookbooks[bookPosition].RecipeIDs, recipeID)
		bundle.Recipes[recipePosition].CookbookIDs = append(bundle.Recipes[recipePosition].CookbookIDs, bookID)
	}
	if err := links.Err(); err != nil {
		links.Close()
		writeError(w, 500, "storage_error")
		return
	}
	links.Close()
	courses, omittedCourseLinks, err := exportPortableCourses(r.Context(), h.db, uid, recipeSet, &manifestSize)
	if err != nil {
		if errors.Is(err, errPortableExportTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
		} else {
			writeError(w, http.StatusInternalServerError, "storage_error")
		}
		return
	}
	bundle.Courses = &courses
	bundle.OmittedCourseRecipeLinks = &omittedCourseLinks
	courseSet := make(map[string]bool, len(courses))
	for _, course := range courses {
		courseSet[course.ID] = true
	}
	if err := appendPortableAttributions(r.Context(), h.db, uid, &bundle, bookSet, recipeSet, courseSet, &manifestSize); err != nil {
		if errors.Is(err, errPortableExportTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
			return
		}
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	menus, menuAttributions, omittedMenuLinks, err := exportPortableMenus(r.Context(), h.db, uid, recipeSet, &manifestSize)
	if err != nil {
		if errors.Is(err, errPortableExportTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
		} else {
			writeError(w, http.StatusInternalServerError, "storage_error")
		}
		return
	}
	bundle.Menus = &menus
	bundle.OmittedMenuRecipeLinks = &omittedMenuLinks
	if len(menuAttributions) > maxPortableRelationships-len(bundle.Attributions) {
		writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
		return
	}
	bundle.Attributions = append(bundle.Attributions, menuAttributions...)
	bookmarkRows, err := h.db.Query(`SELECT id,target_kind,local_instance_id,local_recipe_id,remote_object_uri,created_at
		FROM recipe_bookmarks WHERE user_id=? ORDER BY created_at DESC,id`, uid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	bookmarkIDs := make([]string, 0)
	for bookmarkRows.Next() {
		var bookmark portableBookmark
		var bookmarkID string
		var localInstanceID, localRecipeID, remoteObjectURI sql.NullString
		if err := bookmarkRows.Scan(&bookmarkID, &bookmark.TargetKind, &localInstanceID, &localRecipeID, &remoteObjectURI, &bookmark.CreatedAt); err != nil {
			bookmarkRows.Close()
			writeError(w, http.StatusInternalServerError, "storage_error")
			return
		}
		if localInstanceID.Valid {
			bookmark.LocalInstanceID = localInstanceID.String
		}
		if localRecipeID.Valid {
			bookmark.LocalRecipeID = localRecipeID.String
		}
		if remoteObjectURI.Valid {
			bookmark.RemoteObjectURI = remoteObjectURI.String
		}
		if len(bundle.Bookmarks) >= maxRecipeBookmarksPerAccount {
			bookmarkRows.Close()
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
			return
		}
		if err := validatePortableBookmark(bookmark); err != nil {
			bookmarkRows.Close()
			writeError(w, http.StatusInternalServerError, "storage_error")
			return
		}
		encodedBookmark, err := json.Marshal(bookmark)
		if err != nil || manifestSize+len(encodedBookmark)+1 > maxImportManifestBytes {
			bookmarkRows.Close()
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
			return
		}
		manifestSize += len(encodedBookmark) + 1
		bundle.Bookmarks = append(bundle.Bookmarks, bookmark)
		bookmarkIDs = append(bookmarkIDs, bookmarkID)
	}
	if err := bookmarkRows.Err(); err != nil {
		bookmarkRows.Close()
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if err := bookmarkRows.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	snapshotRefs, snapshotFiles, err := collectPortableSnapshots(r.Context(), h.db, uid, bundle.Bookmarks, bookmarkIDs)
	if err != nil {
		switch {
		case errors.Is(err, errRemoteSnapshotRestricted):
			writeError(w, http.StatusConflict, "snapshot_restricted")
		case errors.Is(err, errRemoteSnapshotRemoved):
			writeError(w, http.StatusConflict, "snapshot_removed")
		case errors.Is(err, errPortableExportTooLarge), errors.Is(err, errRemoteSnapshotTooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
		default:
			writeError(w, http.StatusInternalServerError, "storage_error")
		}
		return
	}
	bundle.SnapshotEntries = &snapshotRefs
	bundle.snapshotFiles = snapshotFiles
	cookbookBookmarkRows, err := h.db.Query(`SELECT local_instance_id,local_cookbook_id,created_at
		FROM cookbook_bookmarks WHERE user_id=? ORDER BY created_at DESC,id`, uid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	cookbookBookmarks := make([]portableCookbookBookmark, 0)
	for cookbookBookmarkRows.Next() {
		var bookmark portableCookbookBookmark
		if err := cookbookBookmarkRows.Scan(&bookmark.LocalInstanceID, &bookmark.LocalCookbookID, &bookmark.CreatedAt); err != nil {
			cookbookBookmarkRows.Close()
			writeError(w, http.StatusInternalServerError, "storage_error")
			return
		}
		if len(cookbookBookmarks) >= maxPortableCookbookBookmarks {
			cookbookBookmarkRows.Close()
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
			return
		}
		if validatePortableCookbookBookmark(bookmark) != nil {
			cookbookBookmarkRows.Close()
			writeError(w, http.StatusInternalServerError, "storage_error")
			return
		}
		encodedBookmark, err := json.Marshal(bookmark)
		if err != nil || manifestSize+len(encodedBookmark)+1 > maxImportManifestBytes {
			cookbookBookmarkRows.Close()
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
			return
		}
		manifestSize += len(encodedBookmark) + 1
		cookbookBookmarks = append(cookbookBookmarks, bookmark)
	}
	if err := cookbookBookmarkRows.Err(); err != nil {
		cookbookBookmarkRows.Close()
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if err := cookbookBookmarkRows.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	bundle.CookbookBookmarks, err = json.Marshal(cookbookBookmarks)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	courseBookmarkRows, err := h.db.Query(`SELECT local_instance_id,local_course_id,created_at FROM course_bookmarks WHERE user_id=? ORDER BY created_at DESC,id`, uid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	courseBookmarks := make([]portableCourseBookmark, 0)
	for courseBookmarkRows.Next() {
		var bookmark portableCourseBookmark
		if err := courseBookmarkRows.Scan(&bookmark.LocalInstanceID, &bookmark.LocalCourseID, &bookmark.CreatedAt); err != nil {
			courseBookmarkRows.Close()
			writeError(w, 500, "storage_error")
			return
		}
		if len(courseBookmarks) >= maxPortableCourseBookmarks {
			courseBookmarkRows.Close()
			writeError(w, 413, "export_too_large")
			return
		}
		if validatePortableCourseBookmark(bookmark) != nil {
			courseBookmarkRows.Close()
			writeError(w, 500, "storage_error")
			return
		}
		encoded, err := json.Marshal(bookmark)
		if err != nil || manifestSize+len(encoded)+1 > maxImportManifestBytes {
			courseBookmarkRows.Close()
			writeError(w, 413, "export_too_large")
			return
		}
		manifestSize += len(encoded) + 1
		courseBookmarks = append(courseBookmarks, bookmark)
	}
	if err := courseBookmarkRows.Err(); err != nil {
		courseBookmarkRows.Close()
		writeError(w, 500, "storage_error")
		return
	}
	if err := courseBookmarkRows.Close(); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	bundle.CourseBookmarks, err = json.Marshal(courseBookmarks)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	mediaNames := map[string]bool{}
	for _, recipe := range bundle.Recipes {
		if recipe.ImageFile != "" {
			mediaNames[recipe.ImageFile] = true
		}
	}
	if len(mediaNames) > 0 && h.mediaDir == "" {
		writeError(w, 503, "media_unavailable")
		return
	}
	manifestBytes, err := json.Marshal(bundle)
	if err != nil || len(manifestBytes) > maxImportManifestBytes {
		writeError(w, 413, "export_too_large")
		return
	}
	mediaList := make([]string, 0, len(mediaNames))
	for name := range mediaNames {
		mediaList = append(mediaList, name)
	}
	// The archive is finished on disk first, so a failure is reported as an
	// error instead of a download that looks complete but isn't.
	archive, removeArchive, err := portableTempFile()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	defer removeArchive()
	if err := writePortableExportArchive(archive, manifestBytes, h.mediaDir, mediaList, snapshotFiles); err != nil {
		if errors.Is(err, errPortableExportTooLarge) {
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large")
		} else {
			writeError(w, http.StatusInternalServerError, "storage_error")
		}
		return
	}
	size, err := archive.Seek(0, io.SeekEnd)
	if err == nil {
		_, err = archive.Seek(0, io.SeekStart)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(portableTransferTimeout))
	w.Header().Set("Content-Disposition", "attachment; filename=cookbook-export.zip")
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	_, _ = io.Copy(w, archive)
}

// portableTempFile returns a private temporary file and a function that closes
// and deletes it.
func portableTempFile() (*os.File, func(), error) {
	file, err := os.CreateTemp("", "cookbook-portable-*")
	if err != nil {
		return nil, nil, err
	}
	return file, func() {
		_ = file.Close()
		_ = os.Remove(file.Name())
	}, nil
}

func appendPortableAttributions(ctx context.Context, db *sql.DB, userID string, bundle *portableBundle, books, recipes, courses map[string]bool, manifestSize *int) error {
	instanceID, err := currentLibraryInstanceID(ctx, db)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT CASE WHEN a.recipe_id IS NOT NULL THEN 'recipe' WHEN a.cookbook_id IS NOT NULL THEN 'cookbook' ELSE 'course' END,
		COALESCE(a.recipe_id,a.cookbook_id,a.course_id),a.subject_kind,a.creator_id,a.claim_source_instance_id,a.claim_creator_id,a.claim_name,a.role,a.provenance,
		p.user_id,p.visibility,p.public_name
		FROM content_attributions a
		LEFT JOIN recipes r ON r.id=a.recipe_id
		LEFT JOIN cookbooks c ON c.id=a.cookbook_id
		LEFT JOIN courses co ON co.id=a.course_id
		LEFT JOIN creator_profiles p ON p.creator_id=a.creator_id
		WHERE ((r.owner_id=? AND r.deleted_at IS NULL) OR c.owner_id=? OR co.owner_id=?)
		AND (a.subject_kind='external_claim' OR (a.subject_kind='local' AND (p.user_id=? OR p.visibility='instance')))
		ORDER BY CASE WHEN a.recipe_id IS NOT NULL THEN 0 WHEN a.cookbook_id IS NOT NULL THEN 1 ELSE 2 END,COALESCE(a.recipe_id,a.cookbook_id,a.course_id),a.id`, userID, userID, userID, userID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var targetKind, targetID, subjectKind, roleValue, provenance string
		var creatorID, sourceInstanceID, claimCreatorID, claimName, profileUserID, profileVisibility, profileName sql.NullString
		if err := rows.Scan(&targetKind, &targetID, &subjectKind, &creatorID, &sourceInstanceID, &claimCreatorID, &claimName, &roleValue, &provenance, &profileUserID, &profileVisibility, &profileName); err != nil {
			return err
		}
		if targetKind == "recipe" && !recipes[targetID] || targetKind == "cookbook" && !books[targetID] || targetKind == "course" && !courses[targetID] {
			continue
		}
		item := portableAttribution{TargetKind: targetKind, TargetID: targetID, Role: roleValue, Provenance: provenance}
		if subjectKind == "local" {
			// The SQL visibility predicate prevents private foreign identity fields
			// from entering the export at all. The owner may self-export privately.
			if !profileUserID.Valid || (profileUserID.String != userID && profileVisibility.String != "instance") {
				continue
			}
			item.SourceInstanceID = instanceID
			item.CreatorID = creatorID.String
			if profileName.Valid {
				item.NameClaim = profileName.String
			}
		} else if subjectKind == "external_claim" {
			item.SourceInstanceID = sourceInstanceID.String
			item.CreatorID = claimCreatorID.String
			if claimName.Valid {
				item.NameClaim = claimName.String
			}
		} else {
			return errors.New("invalid stored attribution subject")
		}
		if len(bundle.Attributions) >= maxPortableRelationships {
			return errPortableExportTooLarge
		}
		encoded, err := json.Marshal(item)
		if err != nil || *manifestSize+len(encoded)+1 > maxImportManifestBytes {
			return errPortableExportTooLarge
		}
		*manifestSize += len(encoded) + 1
		bundle.Attributions = append(bundle.Attributions, item)
	}
	return rows.Err()
}

func exportPortableCourses(ctx context.Context, db *sql.DB, userID string, includedRecipes map[string]bool, manifestSize *int) ([]portableCourse, int, error) {
	rows, err := db.QueryContext(ctx, `SELECT c.id,c.title,c.description,c.creator_name,c.visibility,l.id,l.title,l.content,l.position,l.recipe_id
		FROM courses c LEFT JOIN course_lessons l ON l.course_id=c.id
		WHERE c.owner_id=? ORDER BY c.id,l.position,l.id`, userID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	courses := make([]portableCourse, 0)
	lessonCount, omittedLinks := 0, 0
	var current *portableCourse
	flush := func() error {
		if current == nil {
			return nil
		}
		encoded, err := json.Marshal(current)
		if err != nil || *manifestSize+len(encoded)+1 > maxImportManifestBytes {
			return errPortableExportTooLarge
		}
		*manifestSize += len(encoded) + 1
		courses = append(courses, *current)
		return nil
	}
	for rows.Next() {
		var courseID, title, description, creatorName, visibility string
		var lessonID, lessonTitle, lessonContent, recipeID sql.NullString
		var position sql.NullInt64
		if err := rows.Scan(&courseID, &title, &description, &creatorName, &visibility, &lessonID, &lessonTitle, &lessonContent, &position, &recipeID); err != nil {
			return nil, 0, err
		}
		if current == nil || current.ID != courseID {
			if err := flush(); err != nil {
				return nil, 0, err
			}
			if len(courses) >= maxPortableCourses {
				return nil, 0, errPortableExportTooLarge
			}
			if !validPortableCourseID(courseID) || !utf8.ValidString(title) || !utf8.ValidString(description) || !validPortableCourseCreatorName(creatorName) || !validCourseFields(title, description, visibility) {
				return nil, 0, errors.New("invalid stored course")
			}
			current = &portableCourse{ID: courseID, Title: title, Description: description, CreatorName: &creatorName, Visibility: visibility, Lessons: []portableCourseLesson{}}
		}
		if !lessonID.Valid {
			continue
		}
		if !validPortableCourseID(lessonID.String) || !utf8.ValidString(lessonTitle.String) || !utf8.ValidString(lessonContent.String) || !validLessonFields(lessonTitle.String, lessonContent.String, int(position.Int64)) {
			return nil, 0, errors.New("invalid stored course lesson")
		}
		lessonCount++
		if lessonCount > maxPortableCourseLessons {
			return nil, 0, errPortableExportTooLarge
		}
		lesson := portableCourseLesson{ID: lessonID.String, Title: lessonTitle.String, Content: lessonContent.String, Position: int(position.Int64)}
		if recipeID.Valid && recipeID.String != "" {
			if includedRecipes[recipeID.String] {
				lesson.RecipeID = recipeID.String
			} else {
				omittedLinks++
			}
		}
		current.Lessons = append(current.Lessons, lesson)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	if err := flush(); err != nil {
		return nil, 0, err
	}
	return courses, omittedLinks, nil
}

func (h apiHandler) importData(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	preserveSnapshotHeader := r.Header.Get(portableSnapshotPreserveHeader)
	if preserveSnapshotHeader != "" && preserveSnapshotHeader != "true" && preserveSnapshotHeader != "false" {
		writeError(w, http.StatusBadRequest, "invalid_snapshot_import_option")
		return
	}
	preserveSnapshots := preserveSnapshotHeader == "true"
	upload, removeUpload, err := portableTempFile()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	defer removeUpload()
	transfer := http.NewResponseController(w)
	_ = transfer.SetReadDeadline(time.Now().Add(portableTransferTimeout))
	_ = transfer.SetWriteDeadline(time.Now().Add(portableTransferTimeout))
	size, err := io.Copy(upload, http.MaxBytesReader(w, r.Body, maxPortableArchiveBytes))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_import")
		return
	}
	bundle, media, err := decodePortableArchive(io.NewSectionReader(upload, 0, size))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_import")
		return
	}
	if err := validatePortableBundle(bundle); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_import")
		return
	}
	snapshotEntries, err := decodePortableSnapshotReferences(bundle)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_import")
		return
	}
	cookbookBookmarkItems, err := portableCookbookBookmarksFromBundle(bundle)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_import")
		return
	}
	courseBookmarkItems, err := portableCourseBookmarksFromBundle(bundle)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_import")
		return
	}
	for _, recipe := range bundle.Recipes {
		if recipe.ImageFile != "" {
			if _, ok := media[recipe.ImageFile]; !ok {
				writeError(w, 400, "invalid_import")
				return
			}
		}
	}
	if len(media) > 0 && h.mediaDir == "" {
		writeError(w, 503, "media_unavailable")
		return
	}
	storedMedia := map[string]string{}
	createdFiles := []string{}
	committed := false
	defer func() {
		if !committed {
			for _, path := range createdFiles {
				_ = os.Remove(path)
			}
		}
	}()
	if len(media) > 0 {
		if err := os.MkdirAll(h.mediaDir, 0700); err != nil {
			writeError(w, 500, "media_unavailable")
			return
		}
	}
	for original, entry := range media {
		ext := filepath.Ext(original)
		name := newID() + ext
		path := filepath.Join(h.mediaDir, name)
		createdFiles = append(createdFiles, path)
		content, err := readPortableEntry(entry, maxRecipeImageBytes)
		if err == nil {
			err = os.WriteFile(path, content, 0600)
		}
		if err != nil {
			writeError(w, 500, "media_unavailable")
			return
		}
		storedMedia[original] = name
	}
	uid := authenticatedUser(r)
	tx, err := h.db.Begin()
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback()
	bookmarkPlan, err := planPortableBookmarkImport(r.Context(), tx, uid, bundle.Bookmarks)
	if errors.Is(err, errPortableBookmarkLimitReached) {
		writeError(w, http.StatusConflict, "bookmark_limit_reached")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	cookbookBookmarkPlan, err := planPortableCookbookBookmarkImport(r.Context(), tx, uid, cookbookBookmarkItems)
	if errors.Is(err, errPortableCookbookBookmarkLimitReached) {
		writeError(w, http.StatusConflict, "cookbook_bookmark_limit_reached")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	courseBookmarkPlan, err := planPortableCourseBookmarkImport(r.Context(), tx, uid, courseBookmarkItems)
	if errors.Is(err, errPortableCourseBookmarkLimitReached) {
		writeError(w, http.StatusConflict, "course_bookmark_limit_reached")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	bookIDs := map[string]string{}
	for _, book := range bundle.Cookbooks {
		id := newID()
		bookIDs[book.ID] = id
		if _, err := tx.Exec(`INSERT INTO cookbooks(id,owner_id,title,description,visibility,created_at,updated_at) VALUES(?,?,?,?,?,?,?)`, id, uid, book.Title, book.Description, "private", timestamp(), timestamp()); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
	}
	recipeIDs := map[string]string{}
	for _, recipe := range bundle.Recipes {
		id := newID()
		recipeIDs[recipe.ID] = id
		imagePath := storedMedia[recipe.ImageFile]
		ingredients, _ := json.Marshal(recipe.Ingredients)
		steps, _ := json.Marshal(recipe.Steps)
		tags, _ := json.Marshal(recipe.Tags)
		creator := strings.TrimSpace(recipe.CreatorName)
		if creator == "" {
			creator = "Unknown creator"
		}
		if _, err := tx.Exec(`INSERT INTO recipes(id,owner_id,creator_name,source_recipe_id,title,description,ingredients_json,steps_json,servings,prep_time_minutes,cook_time_minutes,tags_json,image_path,visibility,edit_policy,version,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,1,?,?)`, id, uid, creator, recipe.SourceRecipeID, recipe.Title, recipe.Description, string(ingredients), string(steps), recipe.Servings, recipe.PrepTime, recipe.CookTime, string(tags), imagePath, "private", "owner_only", timestamp(), timestamp()); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		if err := insertDefaultRecipePublicationPolicy(r.Context(), tx, id); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
		if err := insertRecipeRevision(tx, id, 1, uid, recipe.Title, recipe.Description, ingredients, steps, recipe.Servings, recipe.PrepTime, recipe.CookTime, tags, "private", imagePath); err != nil {
			writeError(w, 500, "storage_error")
			return
		}
	}
	for _, book := range bundle.Cookbooks {
		for _, oldRecipeID := range book.RecipeIDs {
			rid := recipeIDs[oldRecipeID]
			if rid == "" {
				continue
			}
			if _, err := tx.Exec(`INSERT INTO cookbook_recipes(cookbook_id,recipe_id,added_by,created_at) VALUES(?,?,?,?)`, bookIDs[book.ID], rid, uid, timestamp()); err != nil {
				writeError(w, 500, "storage_error")
				return
			}
		}
	}
	importedCourseLessons := 0
	courseIDs := map[string]string{}
	if portableFormatHasCourses(bundle.Format) {
		for _, sourceCourse := range *bundle.Courses {
			courseID, now := newID(), timestamp()
			creatorName := ""
			if portableFormatVersion(bundle.Format) >= 9 {
				creatorName = *sourceCourse.CreatorName
			}
			if _, err := tx.Exec(`INSERT INTO courses(id,owner_id,title,description,creator_name,visibility,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, courseID, uid, sourceCourse.Title, sourceCourse.Description, creatorName, "private", now, now); err != nil {
				writeError(w, http.StatusInternalServerError, "storage_error")
				return
			}
			courseIDs[sourceCourse.ID] = courseID
			for index, sourceLesson := range sourceCourse.Lessons {
				recipeID := nullableString(recipeIDs[sourceLesson.RecipeID])
				lessonTime := timestamp()
				if _, err := tx.Exec(`INSERT INTO course_lessons(id,course_id,title,content,recipe_id,position,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)`, newID(), courseID, sourceLesson.Title, sourceLesson.Content, recipeID, index, lessonTime, lessonTime); err != nil {
					writeError(w, http.StatusInternalServerError, "storage_error")
					return
				}
				importedCourseLessons++
			}
		}
	}
	menuIDs := map[string]string{}
	if portableFormatVersion(bundle.Format) >= 10 {
		instanceID, err := currentLibraryInstanceID(r.Context(), tx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "storage_error")
			return
		}
		store := menus.Store{}
		for _, sourceMenu := range *bundle.Menus {
			menuID := newID()
			if _, err := store.Create(r.Context(), tx, menus.CreateInput{ID: menuID, OwnerID: uid, Title: sourceMenu.Title, Note: sourceMenu.Note, CreatorName: sourceMenu.CreatorName, Now: timestamp()}); err != nil {
				if errors.Is(err, menus.ErrLimit) {
					writeError(w, http.StatusConflict, "menu_limit_reached")
					return
				}
				writeError(w, http.StatusInternalServerError, "storage_error")
				return
			}
			menuIDs[sourceMenu.ID] = menuID
			for _, sourceEntry := range sourceMenu.Entries {
				recipeID := recipeIDs[sourceEntry.RecipeID]
				entry := menus.EntryInput{ID: newID(), MenuID: menuID, Label: sourceEntry.Label, Note: sourceEntry.Note, ServingNote: sourceEntry.ServingNote}
				if recipeID != "" {
					entry.LocalInstanceID, entry.LocalRecipeID = instanceID, recipeID
				}
				if err := store.AddEntry(r.Context(), tx, entry); err != nil {
					if errors.Is(err, menus.ErrLimit) {
						writeError(w, http.StatusConflict, "menu_limit_reached")
						return
					}
					writeError(w, http.StatusInternalServerError, "storage_error")
					return
				}
			}
		}
	}
	var importedBookmarkIDs map[portableBookmarkIdentity]string
	if portableFormatHasSnapshots(bundle.Format) {
		importedBookmarkIDs, err = insertPortableBookmarkImportWithIDs(r.Context(), tx, uid, bookmarkPlan)
	} else {
		err = insertPortableBookmarkImport(r.Context(), tx, uid, bookmarkPlan)
	}
	if err != nil {
		if errors.Is(err, errPortableBookmarkLimitReached) {
			writeError(w, http.StatusConflict, "bookmark_limit_reached")
			return
		}
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	snapshotCopies := 0
	if portableFormatHasSnapshots(bundle.Format) {
		for index, entry := range snapshotEntries {
			bookmark := bundle.Bookmarks[index]
			bookmarkID := importedBookmarkIDs[portableBookmarkKey(bookmark)]
			if bookmarkID == "" {
				writeError(w, http.StatusConflict, "snapshot_bookmark_conflict")
				return
			}
			if preserveSnapshots {
				if _, err := validatePortableSnapshotForImport(r.Context(), tx, uid, bookmarkID, bookmark, entry); err != nil {
					writePortableSnapshotImportError(w, err)
					return
				}
				snapshotCopies++
				continue
			}
			_, statusErr := readOwnedActiveSnapshotForExport(r.Context(), tx, uid, bookmarkID)
			switch {
			case errors.Is(statusErr, errRemoteSnapshotNotFound):
				// Explicit reference-only import leaves this unpinned bookmark unchanged.
			case statusErr == nil:
				writeError(w, http.StatusConflict, "snapshot_already_pinned")
				return
			case errors.Is(statusErr, errRemoteSnapshotRestricted):
				writeError(w, http.StatusConflict, "snapshot_restricted")
				return
			case errors.Is(statusErr, errRemoteSnapshotRemoved):
				writeError(w, http.StatusConflict, "snapshot_removed")
				return
			default:
				writePortableSnapshotImportError(w, statusErr)
				return
			}
		}
	}
	if err := insertPortableCookbookBookmarkImport(r.Context(), tx, uid, cookbookBookmarkPlan); err != nil {
		if errors.Is(err, errPortableCookbookBookmarkLimitReached) {
			writeError(w, http.StatusConflict, "cookbook_bookmark_limit_reached")
			return
		}
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if err := insertPortableCourseBookmarkImport(r.Context(), tx, uid, courseBookmarkPlan); err != nil {
		if errors.Is(err, errPortableCourseBookmarkLimitReached) {
			writeError(w, http.StatusConflict, "course_bookmark_limit_reached")
			return
		}
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if err := insertPortableAttributionImport(r.Context(), tx, bundle.Attributions, recipeIDs, bookIDs, courseIDs, menuIDs); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	committed = true
	result := map[string]int{"cookbooks": len(bundle.Cookbooks), "recipes": len(bundle.Recipes), "course_bookmarks": len(courseBookmarkPlan)}
	if portableFormatHasCourses(bundle.Format) {
		result["courses"] = len(*bundle.Courses)
		result["course_lessons"] = importedCourseLessons
		result["omitted_course_recipe_links"] = *bundle.OmittedCourseRecipeLinks
	}
	if portableFormatVersion(bundle.Format) >= 10 {
		result["menus"] = len(*bundle.Menus)
		result["omitted_menu_recipe_links"] = *bundle.OmittedMenuRecipeLinks
	}
	if portableFormatHasSnapshots(bundle.Format) {
		result["snapshot_copies"] = snapshotCopies
		result["snapshot_references"] = len(snapshotEntries) - snapshotCopies
	}
	writeJSON(w, http.StatusCreated, result)
}

func insertPortableAttributionImport(ctx context.Context, tx *sql.Tx, attributions []portableAttribution, recipeIDs, bookIDs, courseIDs, menuIDs map[string]string) error {
	for _, item := range attributions {
		var targetID string
		switch item.TargetKind {
		case "recipe":
			targetID = recipeIDs[item.TargetID]
		case "cookbook":
			targetID = bookIDs[item.TargetID]
		case "course":
			targetID = courseIDs[item.TargetID]
		case "menu":
			targetID = menuIDs[item.TargetID]
		default:
			return errors.New("invalid portable attribution target")
		}
		if targetID == "" {
			return errors.New("portable attribution target is missing")
		}
		if err := insertExternalAttribution(ctx, tx, item.TargetKind, targetID, item); err != nil {
			return err
		}
	}
	return nil
}

func portableBookmarkKey(bookmark portableBookmark) portableBookmarkIdentity {
	return portableBookmarkIdentity{
		kind: bookmark.TargetKind, instanceID: bookmark.LocalInstanceID,
		recipeID: bookmark.LocalRecipeID, objectURI: bookmark.RemoteObjectURI,
	}
}

func planPortableBookmarkImport(ctx context.Context, tx *sql.Tx, userID string, bookmarks []portableBookmark) ([]portableBookmark, error) {
	if len(bookmarks) == 0 {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT target_kind,local_instance_id,local_recipe_id,remote_object_uri
		FROM recipe_bookmarks WHERE user_id=?`, userID)
	if err != nil {
		return nil, err
	}
	existing := make(map[portableBookmarkIdentity]struct{})
	count := 0
	for rows.Next() {
		var bookmark portableBookmark
		var instanceID, recipeID, objectURI sql.NullString
		if err := rows.Scan(&bookmark.TargetKind, &instanceID, &recipeID, &objectURI); err != nil {
			rows.Close()
			return nil, err
		}
		if instanceID.Valid {
			bookmark.LocalInstanceID = instanceID.String
		}
		if recipeID.Valid {
			bookmark.LocalRecipeID = recipeID.String
		}
		if objectURI.Valid {
			bookmark.RemoteObjectURI = objectURI.String
		}
		existing[portableBookmarkKey(bookmark)] = struct{}{}
		count++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if count > maxRecipeBookmarksPerAccount {
		return nil, errPortableBookmarkLimitReached
	}
	planned := make([]portableBookmark, 0, len(bookmarks))
	for _, bookmark := range bookmarks {
		if err := validatePortableBookmark(bookmark); err != nil {
			return nil, err
		}
		key := portableBookmarkKey(bookmark)
		if _, found := existing[key]; found {
			continue
		}
		existing[key] = struct{}{}
		planned = append(planned, bookmark)
	}
	if count+len(planned) > maxRecipeBookmarksPerAccount {
		return nil, errPortableBookmarkLimitReached
	}
	return planned, nil
}

func insertPortableBookmarkImport(ctx context.Context, tx *sql.Tx, userID string, bookmarks []portableBookmark) error {
	_, err := insertPortableBookmarkImportWithIDs(ctx, tx, userID, bookmarks)
	return err
}

func insertPortableBookmarkImportWithIDs(ctx context.Context, tx *sql.Tx, userID string, bookmarks []portableBookmark) (map[portableBookmarkIdentity]string, error) {
	ids := make(map[portableBookmarkIdentity]string)
	rows, err := tx.QueryContext(ctx, `SELECT id,target_kind,local_instance_id,local_recipe_id,remote_object_uri FROM recipe_bookmarks WHERE user_id=?`, userID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id, kind string
		var instanceID, recipeID, objectURI sql.NullString
		if err := rows.Scan(&id, &kind, &instanceID, &recipeID, &objectURI); err != nil {
			rows.Close()
			return nil, err
		}
		bookmark := portableBookmark{TargetKind: kind}
		if instanceID.Valid {
			bookmark.LocalInstanceID = instanceID.String
		}
		if recipeID.Valid {
			bookmark.LocalRecipeID = recipeID.String
		}
		if objectURI.Valid {
			bookmark.RemoteObjectURI = objectURI.String
		}
		if kind == "remote" {
			ids[portableBookmarkKey(bookmark)] = id
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for _, bookmark := range bookmarks {
		id := newID()
		_, err := tx.ExecContext(ctx, `INSERT INTO recipe_bookmarks
			(id,user_id,target_kind,local_instance_id,local_recipe_id,remote_object_uri,created_at)
			VALUES(?,?,?,?,?,?,?)`, id, userID, bookmark.TargetKind,
			portableBookmarkNullable(bookmark.LocalInstanceID), portableBookmarkNullable(bookmark.LocalRecipeID),
			portableBookmarkNullable(bookmark.RemoteObjectURI), bookmark.CreatedAt)
		if err != nil {
			if strings.Contains(err.Error(), "recipe bookmark limit reached") {
				return nil, errPortableBookmarkLimitReached
			}
			return nil, err
		}
		if bookmark.TargetKind == "remote" {
			ids[portableBookmarkKey(bookmark)] = id
		}
	}
	return ids, nil
}

func portableCookbookBookmarkKey(bookmark portableCookbookBookmark) portableCookbookBookmarkIdentity {
	return portableCookbookBookmarkIdentity{instanceID: bookmark.LocalInstanceID, cookbookID: bookmark.LocalCookbookID}
}

func planPortableCookbookBookmarkImport(ctx context.Context, tx *sql.Tx, userID string, bookmarks []portableCookbookBookmark) ([]portableCookbookBookmark, error) {
	if len(bookmarks) == 0 {
		return nil, nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT local_instance_id,local_cookbook_id FROM cookbook_bookmarks WHERE user_id=?`, userID)
	if err != nil {
		return nil, err
	}
	existing := make(map[portableCookbookBookmarkIdentity]struct{})
	count := 0
	for rows.Next() {
		var bookmark portableCookbookBookmark
		if err := rows.Scan(&bookmark.LocalInstanceID, &bookmark.LocalCookbookID); err != nil {
			rows.Close()
			return nil, err
		}
		existing[portableCookbookBookmarkKey(bookmark)] = struct{}{}
		count++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if count > maxCookbookBookmarksPerAccount {
		return nil, errPortableCookbookBookmarkLimitReached
	}
	planned := make([]portableCookbookBookmark, 0, len(bookmarks))
	for _, bookmark := range bookmarks {
		if err := validatePortableCookbookBookmark(bookmark); err != nil {
			return nil, err
		}
		key := portableCookbookBookmarkKey(bookmark)
		if _, found := existing[key]; found {
			continue
		}
		existing[key] = struct{}{}
		planned = append(planned, bookmark)
	}
	if count+len(planned) > maxCookbookBookmarksPerAccount {
		return nil, errPortableCookbookBookmarkLimitReached
	}
	return planned, nil
}

func insertPortableCookbookBookmarkImport(ctx context.Context, tx *sql.Tx, userID string, bookmarks []portableCookbookBookmark) error {
	for _, bookmark := range bookmarks {
		_, err := tx.ExecContext(ctx, `INSERT INTO cookbook_bookmarks(id,user_id,local_instance_id,local_cookbook_id,created_at)
			VALUES(?,?,?,?,?)`, newID(), userID, bookmark.LocalInstanceID, bookmark.LocalCookbookID, bookmark.CreatedAt)
		if err != nil {
			if strings.Contains(err.Error(), "cookbook bookmark limit reached") {
				return errPortableCookbookBookmarkLimitReached
			}
			return err
		}
	}
	return nil
}

func portableBookmarkNullable(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func portableCookbookBookmarksFromBundle(bundle portableBundle) ([]portableCookbookBookmark, error) {
	if len(bundle.CookbookBookmarks) == 0 {
		return nil, nil
	}
	if bytes.Equal(bytes.TrimSpace(bundle.CookbookBookmarks), []byte("null")) {
		return nil, errors.New("cookbook bookmarks must be an array")
	}
	var bookmarks []portableCookbookBookmark
	decoder := json.NewDecoder(bytes.NewReader(bundle.CookbookBookmarks))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&bookmarks); err != nil || bookmarks == nil {
		return nil, errors.New("invalid cookbook bookmarks")
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing cookbook bookmark data")
	}
	if len(bookmarks) > maxPortableCookbookBookmarks {
		return nil, errors.New("too many cookbook bookmarks")
	}
	for _, bookmark := range bookmarks {
		if err := validatePortableCookbookBookmark(bookmark); err != nil {
			return nil, err
		}
	}
	return bookmarks, nil
}

func validatePortableBundle(bundle portableBundle) error {
	if portableFormatVersion(bundle.Format) == 0 ||
		len(bundle.Cookbooks) > 1000 || len(bundle.Recipes) > maxPortableRecipes || len(bundle.Bookmarks) > maxRecipeBookmarksPerAccount || (bundle.Courses != nil && len(*bundle.Courses) > maxPortableCourses) || (bundle.Menus != nil && len(*bundle.Menus) > maxPortableMenus) {
		return errors.New("unsupported or oversized import")
	}
	if portableFormatVersion(bundle.Format) >= 3 && bundle.Bookmarks == nil {
		return errors.New("versioned archive is missing bookmarks")
	}
	if portableFormatVersion(bundle.Format) < 3 && len(bundle.Bookmarks) != 0 {
		return errors.New("legacy archives cannot carry bookmarks")
	}
	if portableFormatVersion(bundle.Format) >= 4 && bundle.Attributions == nil {
		return errors.New("versioned archive is missing attributions")
	}
	if portableFormatVersion(bundle.Format) < 4 && len(bundle.Attributions) != 0 {
		return errors.New("legacy archives cannot carry attributions")
	}
	if _, err := portableCookbookBookmarksFromBundle(bundle); err != nil {
		return err
	}
	if portableFormatVersion(bundle.Format) >= 5 && bundle.CookbookBookmarks == nil {
		return errors.New("versioned archive is missing cookbook bookmarks")
	}
	if portableFormatVersion(bundle.Format) < 5 && bundle.CookbookBookmarks != nil {
		return errors.New("cookbook bookmarks are only supported by v5 through v10 archives")
	}
	if portableFormatVersion(bundle.Format) >= 6 && bundle.CourseBookmarks == nil {
		return errors.New("versioned archive is missing course bookmarks")
	}
	if portableFormatVersion(bundle.Format) < 6 && bundle.CourseBookmarks != nil {
		return errors.New("course bookmarks are only supported by v6 through v10 archives")
	}
	if portableFormatHasCourses(bundle.Format) {
		if bundle.Courses == nil || bundle.OmittedCourseRecipeLinks == nil || *bundle.OmittedCourseRecipeLinks < 0 {
			return errors.New("archive is missing course data or omitted-link count")
		}
	} else if bundle.Courses != nil || bundle.OmittedCourseRecipeLinks != nil {
		return errors.New("course data is only supported from v7 archives")
	}
	if portableFormatVersion(bundle.Format) >= 10 {
		if bundle.Menus == nil || bundle.OmittedMenuRecipeLinks == nil || *bundle.OmittedMenuRecipeLinks < 0 {
			return errors.New("v10 archive is missing menu data or omitted-link count")
		}
	} else if bundle.Menus != nil || bundle.OmittedMenuRecipeLinks != nil {
		return errors.New("menu data is only supported from v10 archives")
	}
	if portableFormatHasSnapshots(bundle.Format) {
		if bundle.SnapshotEntries == nil {
			return errors.New("v8 or later archive is missing snapshot entries")
		}
	} else if bundle.SnapshotEntries != nil {
		return errors.New("snapshot entries are only supported from v8 archives")
	}
	if _, err := portableCourseBookmarksFromBundle(bundle); err != nil {
		return err
	}
	for _, bookmark := range bundle.Bookmarks {
		if err := validatePortableBookmark(bookmark); err != nil {
			return err
		}
	}
	books, recipes := map[string]bool{}, map[string]bool{}
	for i := range bundle.Cookbooks {
		book := &bundle.Cookbooks[i]
		book.Title = strings.TrimSpace(book.Title)
		book.Description = strings.TrimSpace(book.Description)
		if book.ID == "" || len(book.ID) > 80 || books[book.ID] || book.Title == "" || len(book.Title) > 200 || len(book.Description) > 5000 || !validVisibility(visibility(book.Visibility)) {
			return errors.New("invalid cookbook")
		}
		books[book.ID] = true
	}
	imageRefs := map[string]bool{}
	recipeRelationshipCount := 0
	for i := range bundle.Recipes {
		r := &bundle.Recipes[i]
		if r.ImageFile != "" {
			if !validStoredImageName(r.ImageFile) || imageRefs[r.ImageFile] {
				return errors.New("invalid image reference")
			}
			imageRefs[r.ImageFile] = true
		}
		if r.ID == "" || len(r.ID) > 80 || recipes[r.ID] || len(r.CreatorName) > 200 || len(r.SourceRecipeID) > maxSourceRecipeBytes {
			return errors.New("invalid recipe")
		}
		input := recipeInput{
			Title: r.Title, Description: r.Description, Ingredients: r.Ingredients,
			Steps: r.Steps, Servings: r.Servings, PrepTime: r.PrepTime,
			CookTime: r.CookTime, Tags: r.Tags, Visibility: visibility(r.Visibility),
			EditPolicy: r.EditPolicy,
		}
		if err := input.validate(); err != nil {
			return errors.New("invalid recipe")
		}
		if portableFormatVersion(bundle.Format) < 11 && slices.ContainsFunc(input.Steps, func(step recipeStep) bool { return step.Minutes != 0 || step.HandsOff }) {
			return errors.New("step times are only supported from v11 archives")
		}
		r.Title = input.Title
		r.Description = input.Description
		r.Ingredients = input.Ingredients
		r.Steps = input.Steps
		r.Servings = input.Servings
		r.PrepTime = input.PrepTime
		r.CookTime = input.CookTime
		r.Tags = input.Tags
		r.Visibility = string(input.Visibility)
		r.EditPolicy = input.EditPolicy
		if len(r.CookbookIDs) > maxPortableRelationships-recipeRelationshipCount {
			return errors.New("too many recipe cookbook references")
		}
		recipeRelationshipCount += len(r.CookbookIDs)
		seenBooks := make(map[string]struct{}, len(r.CookbookIDs))
		for _, id := range r.CookbookIDs {
			if len(id) > 80 || !books[id] {
				return errors.New("unknown cookbook reference")
			}
			if _, exists := seenBooks[id]; exists {
				return errors.New("duplicate cookbook reference")
			}
			seenBooks[id] = struct{}{}
		}
		recipes[r.ID] = true
	}
	relationshipCount := 0
	recipeIDsByBook := make(map[string]map[string]struct{}, len(bundle.Cookbooks))
	for _, b := range bundle.Cookbooks {
		if len(b.RecipeIDs) > maxPortableRelationships-relationshipCount {
			return errors.New("too many cookbook recipe relationships")
		}
		seenRecipes := make(map[string]struct{}, len(b.RecipeIDs))
		for _, id := range b.RecipeIDs {
			if len(id) > 80 || !recipes[id] {
				return errors.New("unknown recipe reference")
			}
			if _, exists := seenRecipes[id]; exists {
				return errors.New("duplicate recipe reference")
			}
			seenRecipes[id] = struct{}{}
			relationshipCount++
		}
		recipeIDsByBook[b.ID] = seenRecipes
	}
	if portableFormatVersion(bundle.Format) >= 2 {
		if relationshipCount != recipeRelationshipCount {
			return errors.New("inconsistent cookbook relationships")
		}
		for _, recipe := range bundle.Recipes {
			for _, bookID := range recipe.CookbookIDs {
				if _, exists := recipeIDsByBook[bookID][recipe.ID]; !exists {
					return errors.New("inconsistent cookbook relationships")
				}
			}
		}
	}
	courseIDs := make(map[string]bool)
	if bundle.Courses != nil {
		for _, course := range *bundle.Courses {
			courseIDs[course.ID] = true
		}
	}
	menuIDs := make(map[string]bool)
	if bundle.Menus != nil {
		entryIDs := make(map[string]bool)
		totalEntries := 0
		omittedMenuLinks := 0
		for _, item := range *bundle.Menus {
			if !validLibraryInstanceID(item.ID) || menuIDs[item.ID] || menus.ValidateCreate(menus.CreateInput{ID: item.ID, OwnerID: "portable", Title: item.Title, Note: item.Note, CreatorName: item.CreatorName, Now: "portable"}) != nil || item.Entries == nil || len(item.Entries) > menus.MaxEntries {
				return errors.New("invalid portable menu")
			}
			menuIDs[item.ID] = true
			totalEntries += len(item.Entries)
			for position, entry := range item.Entries {
				if !validLibraryInstanceID(entry.ID) || entryIDs[entry.ID] || entry.Position != position || menus.ValidateEntry(menus.EntryInput{ID: entry.ID, MenuID: item.ID, LocalInstanceID: "", LocalRecipeID: "", Label: entry.Label, Note: entry.Note, ServingNote: entry.ServingNote}) != nil || entry.RecipeID != "" && (!recipes[entry.RecipeID] || entry.RecipeLinkOmitted) {
					return errors.New("invalid portable menu entry")
				}
				if entry.RecipeLinkOmitted {
					omittedMenuLinks++
				}
				entryIDs[entry.ID] = true
			}
		}
		if totalEntries > maxPortableRelationships {
			return errors.New("too many portable menu entries")
		}
		if *bundle.OmittedMenuRecipeLinks != omittedMenuLinks {
			return errors.New("invalid omitted menu recipe link count")
		}
	}
	if portableFormatVersion(bundle.Format) >= 4 {
		if len(bundle.Attributions) > maxPortableRelationships {
			return errors.New("too many attributions")
		}
		seen := make(map[string]struct{}, len(bundle.Attributions))
		for _, item := range bundle.Attributions {
			switch item.TargetKind {
			case "recipe", "cookbook":
			case "course":
				if portableFormatVersion(bundle.Format) < 9 {
					return errors.New("invalid attribution target kind")
				}
			case "menu":
				if portableFormatVersion(bundle.Format) < 10 {
					return errors.New("invalid attribution target kind")
				}
			default:
				return errors.New("invalid attribution target kind")
			}
			if item.TargetID == "" || len(item.TargetID) > 80 || (item.TargetKind == "recipe" && !recipes[item.TargetID]) || (item.TargetKind == "cookbook" && !books[item.TargetID]) || (item.TargetKind == "course" && !courseIDs[item.TargetID]) || (item.TargetKind == "menu" && !menuIDs[item.TargetID]) {
				return errors.New("unknown attribution target")
			}
			if !validLibraryInstanceID(item.SourceInstanceID) || !validLibraryInstanceID(item.CreatorID) {
				return errors.New("invalid attribution identity")
			}
			if item.Role != "creator" && item.Role != "contributor" && item.Role != "adapter" {
				return errors.New("invalid attribution role")
			}
			if !utf8.ValidString(item.Provenance) || strings.ContainsRune(item.Provenance, '\x00') || len(item.Provenance) < 1 || len(item.Provenance) > 128 {
				return errors.New("invalid attribution provenance")
			}
			if item.NameClaim != "" && (!utf8.ValidString(item.NameClaim) || strings.ContainsRune(item.NameClaim, '\x00') || utf8.RuneCountInString(item.NameClaim) > 80 || len(item.NameClaim) > 320) {
				return errors.New("invalid attribution name claim")
			}
			key := strings.Join([]string{item.TargetKind, item.TargetID, item.SourceInstanceID, item.CreatorID, item.Role}, "\x00")
			if _, ok := seen[key]; ok {
				return errors.New("duplicate attribution")
			}
			seen[key] = struct{}{}
		}
	}
	if portableFormatHasCourses(bundle.Format) {
		courseIDs := make(map[string]struct{}, len(*bundle.Courses))
		lessonIDs := make(map[string]struct{})
		totalLessons := 0
		for courseIndex := range *bundle.Courses {
			item := &(*bundle.Courses)[courseIndex]
			if !validPortableCourseID(item.ID) || !utf8.ValidString(item.Title) || !utf8.ValidString(item.Description) || !validCourseFields(item.Title, item.Description, item.Visibility) || item.Lessons == nil || portableFormatVersion(bundle.Format) >= 9 && (item.CreatorName == nil || !validPortableCourseCreatorName(*item.CreatorName)) {
				return errors.New("invalid portable course")
			}
			if _, exists := courseIDs[item.ID]; exists {
				return errors.New("duplicate portable course ID")
			}
			courseIDs[item.ID] = struct{}{}
			if len(item.Lessons) > maxPortableCourseLessons-totalLessons {
				return errors.New("too many portable course lessons")
			}
			totalLessons += len(item.Lessons)
			for _, lesson := range item.Lessons {
				if !validPortableCourseID(lesson.ID) || !utf8.ValidString(lesson.Title) || !utf8.ValidString(lesson.Content) || !validLessonFields(lesson.Title, lesson.Content, lesson.Position) {
					return errors.New("invalid portable course lesson")
				}
				if _, exists := lessonIDs[lesson.ID]; exists {
					return errors.New("duplicate portable course lesson ID")
				}
				lessonIDs[lesson.ID] = struct{}{}
				if lesson.RecipeID != "" && !recipes[lesson.RecipeID] {
					return errors.New("unknown portable course recipe reference")
				}
			}
		}
		if *bundle.OmittedCourseRecipeLinks > totalLessons {
			return errors.New("invalid omitted course recipe link count")
		}
	}
	_, err := validatePortableSnapshotReferences(bundle, bundle.snapshotFiles)
	return err
}

func validPortableCourseID(id string) bool {
	return id != "" && id == strings.TrimSpace(id) && len(id) <= 80 && !strings.ContainsRune(id, '\x00')
}

func validatePortableBookmark(bookmark portableBookmark) error {
	if _, err := time.Parse(time.RFC3339Nano, bookmark.CreatedAt); err != nil {
		return errors.New("invalid bookmark creation time")
	}
	switch bookmark.TargetKind {
	case "local":
		if !validLibraryInstanceID(bookmark.LocalInstanceID) || bookmark.LocalRecipeID == "" ||
			bookmark.LocalRecipeID != strings.TrimSpace(bookmark.LocalRecipeID) || len(bookmark.LocalRecipeID) > 200 || bookmark.RemoteObjectURI != "" {
			return errors.New("invalid local bookmark identity")
		}
	case "remote":
		if bookmark.LocalInstanceID != "" || bookmark.LocalRecipeID != "" {
			return errors.New("invalid remote bookmark identity")
		}
		if _, _, err := parseFederationRecipeObjectURI(bookmark.RemoteObjectURI); err != nil {
			return errors.New("invalid remote bookmark identity")
		}
	default:
		return errors.New("invalid bookmark target kind")
	}
	return nil
}

func validatePortableCookbookBookmark(bookmark portableCookbookBookmark) error {
	if _, err := time.Parse(time.RFC3339Nano, bookmark.CreatedAt); err != nil {
		return errors.New("invalid cookbook bookmark creation time")
	}
	if !validLibraryInstanceID(bookmark.LocalInstanceID) || bookmark.LocalCookbookID == "" ||
		bookmark.LocalCookbookID != strings.TrimSpace(bookmark.LocalCookbookID) || len(bookmark.LocalCookbookID) > 80 || strings.ContainsRune(bookmark.LocalCookbookID, '\x00') {
		return errors.New("invalid cookbook bookmark identity")
	}
	return nil
}

func portableCourseBookmarkKey(bookmark portableCourseBookmark) portableCourseBookmarkIdentity {
	return portableCourseBookmarkIdentity{instanceID: bookmark.LocalInstanceID, courseID: bookmark.LocalCourseID}
}

func planPortableCourseBookmarkImport(ctx context.Context, tx *sql.Tx, userID string, bookmarks []portableCourseBookmark) ([]portableCourseBookmark, error) {
	rows, err := tx.QueryContext(ctx, `SELECT local_instance_id,local_course_id FROM course_bookmarks WHERE user_id=?`, userID)
	if err != nil {
		return nil, err
	}
	existing := map[portableCourseBookmarkIdentity]struct{}{}
	count := 0
	for rows.Next() {
		var b portableCourseBookmark
		if err := rows.Scan(&b.LocalInstanceID, &b.LocalCourseID); err != nil {
			rows.Close()
			return nil, err
		}
		existing[portableCourseBookmarkKey(b)] = struct{}{}
		count++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	if count > maxCourseBookmarksPerAccount {
		return nil, errPortableCourseBookmarkLimitReached
	}
	planned := make([]portableCourseBookmark, 0, len(bookmarks))
	for _, b := range bookmarks {
		if err := validatePortableCourseBookmark(b); err != nil {
			return nil, err
		}
		key := portableCourseBookmarkKey(b)
		if _, ok := existing[key]; ok {
			continue
		}
		existing[key] = struct{}{}
		planned = append(planned, b)
	}
	if count+len(planned) > maxCourseBookmarksPerAccount {
		return nil, errPortableCourseBookmarkLimitReached
	}
	return planned, nil
}

func insertPortableCourseBookmarkImport(ctx context.Context, tx *sql.Tx, userID string, bookmarks []portableCourseBookmark) error {
	for _, b := range bookmarks {
		_, err := tx.ExecContext(ctx, `INSERT INTO course_bookmarks(id,user_id,local_instance_id,local_course_id,created_at) VALUES(?,?,?,?,?)`, newID(), userID, b.LocalInstanceID, b.LocalCourseID, b.CreatedAt)
		if err != nil {
			if strings.Contains(err.Error(), "course bookmark limit reached") {
				return errPortableCourseBookmarkLimitReached
			}
			return err
		}
	}
	return nil
}

func portableCourseBookmarksFromBundle(bundle portableBundle) ([]portableCourseBookmark, error) {
	if len(bundle.CourseBookmarks) == 0 {
		return nil, nil
	}
	if bytes.Equal(bytes.TrimSpace(bundle.CourseBookmarks), []byte("null")) {
		return nil, errors.New("course bookmarks must be an array")
	}
	var bookmarks []portableCourseBookmark
	decoder := json.NewDecoder(bytes.NewReader(bundle.CourseBookmarks))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&bookmarks); err != nil || bookmarks == nil {
		return nil, errors.New("invalid course bookmarks")
	}
	var extra any
	if !errors.Is(decoder.Decode(&extra), io.EOF) {
		return nil, errors.New("trailing course bookmark data")
	}
	if len(bookmarks) > maxPortableCourseBookmarks {
		return nil, errors.New("too many course bookmarks")
	}
	for _, b := range bookmarks {
		if err := validatePortableCourseBookmark(b); err != nil {
			return nil, err
		}
	}
	return bookmarks, nil
}

func validatePortableCourseBookmark(bookmark portableCourseBookmark) error {
	if _, err := time.Parse(time.RFC3339Nano, bookmark.CreatedAt); err != nil {
		return errors.New("invalid course bookmark creation time")
	}
	if !validLibraryInstanceID(bookmark.LocalInstanceID) || !validCourseBookmarkID(bookmark.LocalCourseID) {
		return errors.New("invalid course bookmark identity")
	}
	return nil
}

// portableSource is an uploaded export: a file on disk, or bytes in tests.
type portableSource interface {
	io.ReaderAt
	Size() int64
}

// directoryReader fails once more than remaining bytes have been read.
type directoryReader struct {
	io.ReaderAt
	remaining int64
}

func (r *directoryReader) ReadAt(data []byte, offset int64) (int, error) {
	if r.remaining < int64(len(data)) {
		return 0, errors.New("archive directory is too large")
	}
	r.remaining -= int64(len(data))
	return r.ReaderAt.ReadAt(data, offset)
}

func readPortableEntry(entry *zip.File, limit uint64) ([]byte, error) {
	if entry.UncompressedSize64 > limit {
		return nil, errors.New("archive entry too large")
	}
	reader, err := entry.Open()
	if err != nil {
		return nil, err
	}
	content, err := io.ReadAll(io.LimitReader(reader, int64(limit)+1))
	closeErr := reader.Close()
	if err != nil || closeErr != nil || uint64(len(content)) != entry.UncompressedSize64 {
		return nil, errors.New("invalid archive content")
	}
	return content, nil
}

// decodePortableArchive checks an export and returns its contents. Photos are
// checked one at a time and returned as entries still to be read from source.
func decodePortableArchive(source portableSource) (portableBundle, map[string]*zip.File, error) {
	if source.Size() > maxPortableArchiveBytes {
		return portableBundle{}, nil, errors.New("archive exceeds the size limit")
	}
	media := map[string]*zip.File{}
	input := &directoryReader{ReaderAt: source, remaining: maxPortableDirectoryBytes}
	archive, err := zip.NewReader(input, source.Size())
	input.remaining = math.MaxInt64
	if errors.Is(err, zip.ErrFormat) {
		if source.Size() > maxImportBytes {
			return portableBundle{}, nil, errors.New("manifest exceeds the size limit")
		}
		data, err := io.ReadAll(io.NewSectionReader(source, 0, source.Size()))
		if err != nil {
			return portableBundle{}, nil, err
		}
		if !utf8.Valid(data) {
			return portableBundle{}, nil, errors.New("manifest is not valid UTF-8")
		}
		var bundle portableBundle
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&bundle); err != nil {
			return portableBundle{}, nil, err
		}
		var extra any
		if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
			return portableBundle{}, nil, errors.New("trailing JSON data")
		}
		if err := validatePortableCourseFieldVersion(data, bundle.Format); err != nil {
			return portableBundle{}, nil, err
		}
		if err := validatePortableMenuFieldVersion(data, bundle.Format); err != nil {
			return portableBundle{}, nil, err
		}
		if bundle.Format != legacyPortableFormat {
			return portableBundle{}, nil, errors.New("expected a ZIP archive")
		}
		return bundle, media, nil
	}
	if err != nil {
		return portableBundle{}, nil, err
	}
	if len(archive.File) == 0 || len(archive.File) > maxPortableRecipes+maxPortableSnapshotEntries+1 {
		return portableBundle{}, nil, errors.New("invalid archive entry count")
	}
	var manifest []byte
	totalMediaBytes := uint64(0)
	totalUncompressedBytes := uint64(0)
	snapshotFiles := make(map[string][]byte)
	seenNames := make(map[string]struct{}, len(archive.File))
	for _, entry := range archive.File {
		if entry.FileInfo().IsDir() {
			return portableBundle{}, nil, errors.New("directories are not allowed")
		}
		if _, duplicate := seenNames[entry.Name]; duplicate {
			return portableBundle{}, nil, errors.New("duplicate archive entry")
		}
		seenNames[entry.Name] = struct{}{}
		total, limit := &totalUncompressedBytes, uint64(maxImportBytes)
		if strings.HasPrefix(entry.Name, "media/") {
			total, limit = &totalMediaBytes, uint64(maxPortableMediaBytes)
		}
		nextTotal, withinLimit := accumulatePortableArchiveSize(*total, entry.UncompressedSize64, limit)
		if !withinLimit {
			return portableBundle{}, nil, errors.New("archive contents exceed the size limit")
		}
		*total = nextTotal
	}
	for _, entry := range archive.File {
		limit := uint64(maxRecipeImageBytes)
		if entry.Name == "manifest.json" {
			limit = maxImportManifestBytes
		} else if strings.HasPrefix(entry.Name, "media/") {
			name := strings.TrimPrefix(entry.Name, "media/")
			if !validStoredImageName(name) || strings.Contains(name, "/") {
				return portableBundle{}, nil, errors.New("invalid media path")
			}
			if _, exists := media[name]; exists {
				return portableBundle{}, nil, errors.New("duplicate media file")
			}
		} else if validPortableSnapshotPath(entry.Name) {
			limit = maxPortableSnapshotEntryBytes
		} else {
			return portableBundle{}, nil, errors.New("unexpected archive path")
		}
		content, err := readPortableEntry(entry, limit)
		if err != nil {
			return portableBundle{}, nil, err
		}
		if entry.Name == "manifest.json" {
			manifest = content
			continue
		}
		if validPortableSnapshotPath(entry.Name) {
			snapshotFiles[entry.Name] = content
			continue
		}
		name := strings.TrimPrefix(entry.Name, "media/")
		config, format, err := image.DecodeConfig(bytes.NewReader(content))
		if err != nil || config.Width < 1 || config.Height < 1 || int64(config.Width)*int64(config.Height) > maxRecipeImagePixels {
			return portableBundle{}, nil, errors.New("invalid media image")
		}
		expected := map[string]string{".jpg": "jpeg", ".png": "png", ".webp": "webp"}[filepath.Ext(name)]
		if format != expected {
			return portableBundle{}, nil, errors.New("media extension does not match image type")
		}
		media[name] = entry
	}
	if manifest == nil {
		return portableBundle{}, nil, errors.New("manifest is missing")
	}
	if !utf8.Valid(manifest) {
		return portableBundle{}, nil, errors.New("manifest is not valid UTF-8")
	}
	var bundle portableBundle
	decoder := json.NewDecoder(bytes.NewReader(manifest))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&bundle); err != nil {
		return portableBundle{}, nil, err
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return portableBundle{}, nil, errors.New("trailing manifest data")
	}
	if err := validatePortableCourseFieldVersion(manifest, bundle.Format); err != nil {
		return portableBundle{}, nil, err
	}
	if err := validatePortableMenuFieldVersion(manifest, bundle.Format); err != nil {
		return portableBundle{}, nil, err
	}
	if portableFormatVersion(bundle.Format) < 2 {
		return portableBundle{}, nil, errors.New("unsupported archive version")
	}
	bundle.snapshotFiles = snapshotFiles
	refs := map[string]bool{}
	for _, recipe := range bundle.Recipes {
		if recipe.ImageFile != "" {
			refs[recipe.ImageFile] = true
		}
	}
	if len(refs) != len(media) {
		return portableBundle{}, nil, errors.New("media reference mismatch")
	}
	for name := range media {
		if !refs[name] {
			return portableBundle{}, nil, errors.New("unreferenced media")
		}
	}
	return bundle, media, nil
}
