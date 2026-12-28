package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
)

// A private link lets anyone who has it read one recipe without an account. It
// says nothing about visibility or publication: the recipe stays out of every
// list, and its ordinary address still answers "not found" to outsiders.
//
// The link's secret comes after the "#" in its address. Browsers keep that part
// to themselves, so it doesn't reach server logs or other sites. The page sends
// it in the Authorization header. Only its hash is stored, so a link can be
// shown just once, when it is made.
const (
	sharedRecipeAddress = "/api/public/shared-recipe"
	sharedPhotoAddress  = "/api/public/shared-recipe/photo"
)

type recipeShareLink struct {
	// Allowed says whether the site's managers let private links work.
	Allowed bool `json:"allowed"`
	// CreatedAt is empty when the recipe has no link.
	CreatedAt string `json:"created_at,omitempty"`
	// Token is only in the reply that makes the link.
	Token string `json:"token,omitempty"`
}

// recipeShareLink shows, makes or stops a recipe's private link. Only the
// recipe's owner may, and a recipe has at most one: making another stops the
// one before.
func (h apiHandler) recipeShareLink(w http.ResponseWriter, r *http.Request) {
	recipeID := r.PathValue("id")
	tx, err := h.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	defer tx.Rollback()
	var link recipeShareLink
	err = tx.QueryRowContext(r.Context(), `SELECT s.share_links_enabled,COALESCE(l.created_at,'')
		FROM recipes r JOIN instance_settings s ON s.id=1 LEFT JOIN recipe_share_links l ON l.recipe_id=r.id
		WHERE r.id=? AND r.owner_id=? AND r.deleted_at IS NULL`, recipeID, authenticatedUser(r)).Scan(&link.Allowed, &link.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	switch r.Method {
	case http.MethodPost:
		if !link.Allowed {
			writeError(w, http.StatusConflict, "share_links_disabled")
			return
		}
		link.Token, link.CreatedAt = rand.Text(), timestamp()
		_, err = tx.ExecContext(r.Context(), `INSERT INTO recipe_share_links(recipe_id,token_hash,created_at) VALUES(?,?,?)
			ON CONFLICT(recipe_id) DO UPDATE SET token_hash=excluded.token_hash,created_at=excluded.created_at`, recipeID, shareTokenHash(link.Token), link.CreatedAt)
	case http.MethodDelete:
		link.CreatedAt = ""
		err = deleteRecipeShareLink(r.Context(), tx, recipeID)
	}
	if err == nil {
		err = tx.Commit()
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	writeJSON(w, http.StatusOK, link)
}

func deleteRecipeShareLink(ctx context.Context, tx *sql.Tx, recipeID string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM recipe_share_links WHERE recipe_id=?`, recipeID)
	return err
}

func shareTokenHash(token string) string {
	return hex.EncodeToString(sha256Bytes([]byte(token)))
}

// sharedRecipeHandler answers whoever holds a private link, signed in or not.
// Every refusal looks the same, so it doesn't tell why a link doesn't work.
type sharedRecipeHandler struct {
	db       *sql.DB
	mediaDir string
}

func (h sharedRecipeHandler) recipe(w http.ResponseWriter, r *http.Request) {
	item, _, err := h.read(r)
	if errors.Is(err, errRecipeDetailNotFound) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h sharedRecipeHandler) photo(w http.ResponseWriter, r *http.Request) {
	_, imagePath, err := h.read(r)
	if err != nil && !errors.Is(err, errRecipeDetailNotFound) {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if err != nil || imagePath == "" {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	serveStoredPhoto(w, r, h.mediaDir, imagePath)
}

// read finds the one recipe that the request's link opens. The link stands in
// for its owner's permission to read, and the reply holds only what a public
// recipe would show.
func (h sharedRecipeHandler) read(r *http.Request) (publicRecipeDetail, string, error) {
	token, found := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !found {
		return publicRecipeDetail{}, "", errRecipeDetailNotFound
	}
	tx, err := h.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return publicRecipeDetail{}, "", err
	}
	defer tx.Rollback()
	var recipeID, ownerID, imagePath string
	err = tx.QueryRowContext(r.Context(), `SELECT r.id,r.owner_id,r.image_path
		FROM recipe_share_links l JOIN recipes r ON r.id=l.recipe_id JOIN instance_settings s ON s.id=1
		WHERE l.token_hash=? AND s.share_links_enabled=1 AND r.deleted_at IS NULL`, shareTokenHash(token)).Scan(&recipeID, &ownerID, &imagePath)
	if errors.Is(err, sql.ErrNoRows) {
		return publicRecipeDetail{}, "", errRecipeDetailNotFound
	}
	if err != nil {
		return publicRecipeDetail{}, "", err
	}
	detail, err := readRecipeDetail(r.Context(), tx, ContentActor{AccountID: ownerID}, recipeID)
	if err != nil {
		return publicRecipeDetail{}, "", err
	}
	item := publicRecipeFrom(detail)
	if item.Image != "" {
		item.Image = sharedPhotoAddress
	}
	return item, imagePath, tx.Commit()
}
