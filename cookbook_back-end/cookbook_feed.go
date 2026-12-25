package main

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

// A cookbook feed is one document that another Cookbook site reads to follow a
// public cookbook, in the way a podcast app reads a podcast. It holds only what
// a signed-out visitor can already read here. Nothing is ever sent out: the
// following site asks, and making the cookbook or site private stops the feed.
const (
	cookbookFeedFormat     = "cookbook-feed"
	cookbookFeedVersion    = 1
	cookbookFeedMaxRecipes = 500
	cookbookFeedMaxBytes   = 8 << 20
)

type cookbookFeed struct {
	Format   string               `json:"format"`
	Version  int                  `json:"version"`
	SiteName string               `json:"site_name"`
	Cookbook cookbookFeedCookbook `json:"cookbook"`
	// Recipes are the most recently updated ones. Cookbook.RecipeCount is
	// larger than the list when a cookbook is too big for one feed.
	Recipes []json.RawMessage `json:"recipes"`
}

type cookbookFeedCookbook struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	RecipeCount int    `json:"recipe_count"`
}

type cookbookFeedHandler struct{ db *sql.DB }

func (h cookbookFeedHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	feed, err := h.read(r)
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	body, err := json.Marshal(feed)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	digest := sha256.Sum256(body)
	tag := hex.EncodeToString(digest[:])
	w.Header().Set("ETag", `"`+tag+`"`)
	// A proxy that compresses the feed may add a suffix to the tag, so look
	// for the digest rather than comparing the whole header.
	if strings.Contains(r.Header.Get("If-None-Match"), tag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(body)
}

func (h cookbookFeedHandler) read(r *http.Request) (cookbookFeed, error) {
	feed := cookbookFeed{Format: cookbookFeedFormat, Version: cookbookFeedVersion, Recipes: []json.RawMessage{}}
	tx, err := h.db.BeginTx(r.Context(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return feed, err
	}
	defer tx.Rollback()
	var createdAt, updatedAt string
	book := &feed.Cookbook
	if err := tx.QueryRowContext(r.Context(), publicCookbookByIDQuery, r.PathValue("id")).Scan(&book.ID, &book.Title, &book.Description, &book.RecipeCount, &createdAt, &updatedAt); err != nil {
		return feed, err
	}
	if err := tx.QueryRowContext(r.Context(), `SELECT site_name FROM instance_settings WHERE id=1`).Scan(&feed.SiteName); err != nil {
		return feed, err
	}
	recipes, err := readPublicCookbookRecipes(r.Context(), tx, book.ID, "", "", "r.updated_at DESC,r.id", cookbookFeedMaxRecipes, 0)
	if err != nil {
		return feed, err
	}
	size := 0
	for _, item := range recipes {
		encoded, err := json.Marshal(publicRecipeDetail{
			ID: item.ID, CreatorName: item.CreatorName, Title: item.Title,
			Description: item.Description, Ingredients: item.Ingredients, Steps: item.Steps,
			Servings: item.Servings, PrepTime: item.PrepTime, CookTime: item.CookTime,
			Tags: item.Tags, Version: item.Version, CreatedAt: item.CreatedAt,
			UpdatedAt: item.UpdatedAt, Image: item.Image,
		})
		if err != nil {
			return feed, err
		}
		if size += len(encoded); size > cookbookFeedMaxBytes {
			break
		}
		feed.Recipes = append(feed.Recipes, encoded)
	}
	return feed, tx.Commit()
}
