package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// maxSourceRecipeBytes fits a recipe ID or the address of a recipe on another
// site, which is a host name of up to 253 bytes and an ID of up to 200.
const maxSourceRecipeBytes = 500

func (h apiHandler) forkRecipe(w http.ResponseWriter, r *http.Request) {
	recipeID := r.PathValue("id")
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	userID := authenticatedUser(r)
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var source recipe
	var ingredients, steps, tags, imagePath string
	err := h.db.QueryRow(`SELECT r.id,r.owner_id,`+recipeCookName+`,r.title,r.description,r.ingredients_json,r.steps_json,r.servings,r.prep_time_minutes,r.cook_time_minutes,r.tags_json,r.visibility,r.version,r.created_at,r.updated_at,r.image_path FROM recipes r WHERE r.id=? AND r.deleted_at IS NULL`, recipeID).Scan(&source.ID, &source.OwnerID, &source.CreatorName, &source.Title, &source.Description, &ingredients, &steps, &source.Servings, &source.PrepTime, &source.CookTime, &tags, &source.Visibility, &source.Version, &source.CreatedAt, &source.UpdatedAt, &imagePath)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if !h.canReadRecipe(r.Context(), recipeID, userID) {
		writeError(w, 404, "not_found")
		return
	}
	if json.Unmarshal([]byte(ingredients), &source.Ingredients) != nil || json.Unmarshal([]byte(steps), &source.Steps) != nil || json.Unmarshal([]byte(tags), &source.Tags) != nil {
		writeError(w, 500, "storage_error")
		return
	}
	var input struct {
		CookbookIDs []string `json:"cookbook_ids"`
	}
	if r.ContentLength != 0 && !decodeJSON(w, r, &input) {
		return
	}
	if len(input.CookbookIDs) > 50 {
		writeError(w, 400, "invalid_recipe")
		return
	}
	for _, bookID := range input.CookbookIDs {
		if allowed, err := canAddRecipesToCookbook(r.Context(), h.db, bookID, userID); err != nil || !allowed {
			writeError(w, 403, "forbidden")
			return
		}
	}
	source.SourceRecipeID = source.ID
	source.Title += " (copy)"
	tx, err := h.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	defer tx.Rollback()
	id, err := insertRecipeCopy(r.Context(), tx, userID, source, input.CookbookIDs)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	profile, err := ensureCreatorProfile(r.Context(), tx, userID)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err := insertLocalAttribution(r.Context(), tx, "recipe", id, profile.ID, "adapter", "adapter_source"); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	created, err := readRecipeDetail(r.Context(), tx, ContentActor{AccountID: userID}, id)
	if err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, 500, "storage_error")
		return
	}
	recordAuditBestEffort(h.db, userID, "fork", "recipe", recipeID, http.StatusCreated)
	writeJSON(w, http.StatusCreated, created)
}

// insertRecipeCopy gives the account its own private, unpublished recipe with
// the source's content and creator name. source.SourceRecipeID says where it
// came from: a recipe ID here, or the address of a recipe on another site. The
// caller has already checked access to the source and the cookbooks.
func insertRecipeCopy(ctx context.Context, tx *sql.Tx, userID string, source recipe, cookbookIDs []string) (string, error) {
	id, now := newID(), timestamp()
	title := strings.TrimSpace(source.Title)
	if characters := []rune(title); len(characters) > maxTitleCharacters {
		title = string(characters[:maxTitleCharacters])
	}
	ingredientJSON, ingredientErr := json.Marshal(source.Ingredients)
	stepJSON, stepErr := json.Marshal(source.Steps)
	tagJSON, tagErr := json.Marshal(source.Tags)
	if err := errors.Join(ingredientErr, stepErr, tagErr); err != nil {
		return "", err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO recipes(id,owner_id,creator_name,source_recipe_id,title,description,ingredients_json,steps_json,servings,prep_time_minutes,cook_time_minutes,tags_json,visibility,edit_policy,version,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,1,?,?)`, id, userID, source.CreatorName, source.SourceRecipeID, title, source.Description, string(ingredientJSON), string(stepJSON), source.Servings, source.PrepTime, source.CookTime, string(tagJSON), visibilityPrivate, "owner_only", now, now); err != nil {
		return "", err
	}
	if err := insertDefaultRecipePublicationPolicy(ctx, tx, id); err != nil {
		return "", err
	}
	if err := insertRecipeRevision(tx, id, 1, userID, title, source.Description, ingredientJSON, stepJSON, source.Servings, source.PrepTime, source.CookTime, tagJSON, visibilityPrivate, ""); err != nil {
		return "", err
	}
	for _, bookID := range cookbookIDs {
		if _, err := tx.ExecContext(ctx, `INSERT INTO cookbook_recipes(cookbook_id,recipe_id,added_by,created_at) VALUES(?,?,?,?)`, bookID, id, userID, now); err != nil {
			return "", err
		}
	}
	return id, nil
}
