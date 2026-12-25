package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

const maxRecipeBookmarksPerAccount = 10000

type RecipeBookmarkTarget struct {
	LocalRecipeID string `json:"local_recipe_id"`
}

type SaveRecipeBookmarkInput struct {
	Target RecipeBookmarkTarget `json:"target"`
}

type RecipeBookmarkView struct {
	ID           string                `json:"id"`
	Target       *RecipeBookmarkTarget `json:"target,omitempty"`
	Availability string                `json:"availability"`
	LocalRecipe  *recipe               `json:"local_recipe,omitempty"`
	CreatedAt    string                `json:"created_at"`
}

type RecipeBookmarkPage struct {
	Items  []RecipeBookmarkView `json:"items"`
	Total  int                  `json:"total"`
	Limit  int                  `json:"limit"`
	Offset int                  `json:"offset"`
}

type recipeBookmarkRecord struct {
	ID              string
	LocalInstanceID string
	LocalRecipeID   string
	CreatedAt       string
}

func currentLibraryInstanceID(ctx context.Context, queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}) (string, error) {
	var instanceID string
	if err := queryer.QueryRowContext(ctx, `SELECT instance_id FROM library_instance_identity WHERE singleton_id=1`).Scan(&instanceID); err != nil {
		return "", err
	}
	if !validLibraryInstanceID(instanceID) {
		return "", errors.New("invalid personal library instance identity")
	}
	return instanceID, nil
}

func validLibraryInstanceID(value string) bool {
	if len(value) != 32 {
		return false
	}
	for _, char := range value {
		if !((char >= '0' && char <= '9') || (char >= 'a' && char <= 'f')) {
			return false
		}
	}
	return true
}

func (h apiHandler) recipeBookmarks(w http.ResponseWriter, r *http.Request) {
	bookmarkID := r.PathValue("id")
	w.Header().Set("Cache-Control", "private, no-store")
	userID := authenticatedUser(r)
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if bookmarkID != "" {
		if r.Method != http.MethodDelete {
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
			return
		}
		h.deleteRecipeBookmark(w, r, userID, bookmarkID)
		return
	}
	switch r.Method {
	case http.MethodGet:
		h.listRecipeBookmarks(w, r, ContentActor{AccountID: userID})
	case http.MethodPost:
		h.saveRecipeBookmark(w, r, ContentActor{AccountID: userID})
	default:
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func (h apiHandler) recipeBookmarkStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	userID := authenticatedUser(r)
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	query := r.URL.Query()
	recipeIDs := query["local_recipe_id"]
	if len(query) != 1 || len(recipeIDs) != 1 || !validBookmarkRecipeID(recipeIDs[0]) {
		writeError(w, http.StatusBadRequest, "invalid_bookmark_target")
		return
	}
	recipeID := recipeIDs[0]

	tx, err := h.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	defer tx.Rollback()
	instanceID, err := currentLibraryInstanceID(r.Context(), tx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if _, ok := readRecipeToBookmark(w, r, tx, userID, recipeID); !ok {
		return
	}

	response := struct {
		Saved      bool   `json:"saved"`
		BookmarkID string `json:"bookmark_id,omitempty"`
	}{}
	response.BookmarkID, _, response.Saved, err = findRecipeBookmark(r.Context(), tx, userID, instanceID, recipeID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (h apiHandler) listRecipeBookmarks(w http.ResponseWriter, r *http.Request, actor ContentActor) {
	limit, offset, err := listPage(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_pagination")
		return
	}
	tx, err := h.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	defer tx.Rollback()
	instanceID, err := currentLibraryInstanceID(r.Context(), tx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	var total int
	if err := tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM recipe_bookmarks WHERE user_id=?`, actor.AccountID).Scan(&total); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	rows, err := tx.QueryContext(r.Context(), `SELECT id,local_instance_id,local_recipe_id,created_at
		FROM recipe_bookmarks WHERE user_id=? ORDER BY created_at DESC,id LIMIT ? OFFSET ?`, actor.AccountID, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	bookmarks := make([]recipeBookmarkRecord, 0, limit)
	for rows.Next() {
		var item recipeBookmarkRecord
		if err := rows.Scan(&item.ID, &item.LocalInstanceID, &item.LocalRecipeID, &item.CreatedAt); err != nil {
			rows.Close()
			writeError(w, http.StatusInternalServerError, "storage_error")
			return
		}
		bookmarks = append(bookmarks, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if err := rows.Close(); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	page := RecipeBookmarkPage{Items: make([]RecipeBookmarkView, 0, len(bookmarks)), Total: total, Limit: limit, Offset: offset}
	for _, bookmark := range bookmarks {
		view := RecipeBookmarkView{ID: bookmark.ID, Availability: "unavailable", CreatedAt: bookmark.CreatedAt}
		if bookmark.LocalInstanceID == instanceID {
			item, readErr := readRecipeDetail(r.Context(), tx, actor, bookmark.LocalRecipeID)
			if readErr == nil {
				view.Availability = "available"
				view.Target = &RecipeBookmarkTarget{LocalRecipeID: bookmark.LocalRecipeID}
				view.LocalRecipe = &item
			} else if !errors.Is(readErr, errRecipeDetailNotFound) && !errors.Is(readErr, errRecipeDetailDenied) {
				writeError(w, http.StatusInternalServerError, "storage_error")
				return
			}
		}
		page.Items = append(page.Items, view)
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h apiHandler) saveRecipeBookmark(w http.ResponseWriter, r *http.Request, actor ContentActor) {
	var input SaveRecipeBookmarkInput
	if !decodeJSON(w, r, &input) {
		return
	}
	recipeID := input.Target.LocalRecipeID
	if !validBookmarkRecipeID(recipeID) {
		writeError(w, http.StatusBadRequest, "invalid_bookmark_target")
		return
	}
	tx, err := h.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	defer tx.Rollback()
	instanceID, err := currentLibraryInstanceID(r.Context(), tx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	item, ok := readRecipeToBookmark(w, r, tx, actor.AccountID, recipeID)
	if !ok {
		return
	}

	bookmarkID, createdAt, found, err := findRecipeBookmark(r.Context(), tx, actor.AccountID, instanceID, recipeID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if found {
		if err := tx.Commit(); err != nil {
			writeError(w, http.StatusInternalServerError, "storage_error")
			return
		}
		writeJSON(w, http.StatusOK, recipeBookmarkView(bookmarkID, createdAt, item))
		return
	}
	var count int
	if err := tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM recipe_bookmarks WHERE user_id=?`, actor.AccountID).Scan(&count); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if count >= maxRecipeBookmarksPerAccount {
		writeError(w, http.StatusConflict, "bookmark_limit_reached")
		return
	}
	bookmarkID = newID()
	createdAt = timestamp()
	result, err := tx.ExecContext(r.Context(), `INSERT INTO recipe_bookmarks(id,user_id,local_instance_id,local_recipe_id,created_at)
		VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`, bookmarkID, actor.AccountID, instanceID, recipeID, createdAt)
	if err != nil {
		if strings.Contains(err.Error(), "recipe bookmark limit reached") {
			writeError(w, http.StatusConflict, "bookmark_limit_reached")
			return
		}
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if changed == 0 {
		bookmarkID, createdAt, found, err = findRecipeBookmark(r.Context(), tx, actor.AccountID, instanceID, recipeID)
		if err != nil || !found {
			writeError(w, http.StatusInternalServerError, "storage_error")
			return
		}
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	status := http.StatusCreated
	if changed == 0 {
		status = http.StatusOK
	}
	writeJSON(w, status, recipeBookmarkView(bookmarkID, createdAt, item))
}

func validBookmarkRecipeID(id string) bool {
	return id != "" && id == strings.TrimSpace(id) && len(id) <= 200
}

// readRecipeToBookmark answers the request itself when the account can't read
// the recipe.
func readRecipeToBookmark(w http.ResponseWriter, r *http.Request, tx *sql.Tx, accountID, recipeID string) (recipe, bool) {
	item, err := readRecipeDetail(r.Context(), tx, ContentActor{AccountID: accountID}, recipeID)
	if errors.Is(err, errRecipeDetailNotFound) || errors.Is(err, errRecipeDetailDenied) {
		writeError(w, http.StatusNotFound, "not_found")
		return recipe{}, false
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return recipe{}, false
	}
	return item, true
}

func findRecipeBookmark(ctx context.Context, queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, userID, instanceID, recipeID string) (id, createdAt string, found bool, err error) {
	err = queryer.QueryRowContext(ctx, `SELECT id,created_at FROM recipe_bookmarks
		WHERE user_id=? AND local_instance_id=? AND local_recipe_id=?`, userID, instanceID, recipeID).Scan(&id, &createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	return id, createdAt, err == nil, err
}

func recipeBookmarkView(id, createdAt string, item recipe) RecipeBookmarkView {
	return RecipeBookmarkView{
		ID: id, Target: &RecipeBookmarkTarget{LocalRecipeID: item.ID}, Availability: "available",
		LocalRecipe: &item, CreatedAt: createdAt,
	}
}

func (h apiHandler) deleteRecipeBookmark(w http.ResponseWriter, r *http.Request, userID, bookmarkID string) {
	tx, err := h.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(r.Context(), `DELETE FROM recipe_bookmarks WHERE id=? AND user_id=?`, bookmarkID, userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	changed, err := result.RowsAffected()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if changed != 1 {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
