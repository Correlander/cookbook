package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

// The catalogue is one list of everything this site shares with the public, in
// the standard JSON Feed form (https://jsonfeed.org/version/1.1), so feed
// readers and other programs can use it. Each entry carries the same schema.org
// recipe as the recipe's own page. Other Cookbook sites read it to choose what
// to follow and to keep that up to date.
//
// It holds only what a signed-out visitor can already read here. Nothing is
// ever sent out: the other site asks.
//
// A long list comes in pages, each naming the next. Someone who reads them all
// has every public recipe, so a recipe that is in none of them isn't public. The
// pages follow the order in which recipes were made, which never changes, so
// that editing a recipe can't move it past someone who is halfway through.
const (
	catalogueAddress    = "/api/public/catalogue"
	catalogueVersion    = "https://jsonfeed.org/version/1.1"
	catalogueMaxRecipes = 2000
	catalogueMaxBytes   = 8 << 20
)

type catalogue struct {
	Version     string            `json:"version"`
	Title       string            `json:"title"`
	HomePageURL string            `json:"home_page_url"`
	FeedURL     string            `json:"feed_url"`
	NextURL     string            `json:"next_url,omitempty"`
	Cookbook    catalogueSite     `json:"_cookbook"`
	Items       []json.RawMessage `json:"items"`
}

// JSON Feed asks that additions of our own start with an underscore.
type catalogueSite struct {
	Cookbooks []catalogueBook `json:"cookbooks"`
}

type catalogueBook struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

type catalogueItem struct {
	ID        string              `json:"id"`
	URL       string              `json:"url"`
	Title     string              `json:"title"`
	Text      string              `json:"content_text"`
	Image     string              `json:"image,omitempty"`
	Published string              `json:"date_published"`
	Modified  string              `json:"date_modified"`
	Authors   []catalogueAuthor   `json:"authors,omitempty"`
	Tags      []string            `json:"tags"`
	Cookbook  catalogueItemExtras `json:"_cookbook"`
}

type catalogueAuthor struct {
	Name string `json:"name"`
}

type catalogueItemExtras struct {
	RecipeID    string       `json:"recipe_id"`
	Version     int          `json:"version"`
	CookbookIDs []string     `json:"cookbook_ids"`
	Recipe      schemaRecipe `json:"recipe"`
}

const catalogueBooksQuery = `SELECT c.id,c.title,c.description FROM cookbooks c JOIN instance_settings s ON s.id=1
	WHERE s.public_instance=1 AND c.visibility='public' ORDER BY lower(c.title),c.id`

// A recipe can also be in cookbooks that aren't public. Those are left out.
const catalogueRecipesQuery = `SELECT r.id,` + recipeCookName + `,r.title,r.description,r.ingredients_json,r.steps_json,r.servings,r.prep_time_minutes,r.cook_time_minutes,r.tags_json,r.version,r.created_at,r.updated_at,r.image_path,
	(SELECT json_group_array(c.id) FROM cookbook_recipes cr JOIN cookbooks c ON c.id=cr.cookbook_id WHERE cr.recipe_id=r.id AND c.visibility='public')
	FROM recipes r JOIN recipe_publication_policy p ON p.recipe_id=r.id JOIN instance_settings s ON s.id=1
	WHERE s.public_instance=1 AND r.deleted_at IS NULL AND r.visibility='public' AND p.publication_state='published'
	AND (?='' OR (r.created_at,r.id)<(?,?))
	ORDER BY r.created_at DESC,r.id DESC LIMIT ?`

type catalogueHandler struct {
	db     *sql.DB
	origin string
}

func (h catalogueHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	list, err := readCatalogue(r.Context(), h.db, h.origin, r.URL.Query().Get("after"))
	if errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	body, err := json.Marshal(list)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	digest := sha256.Sum256(body)
	tag := hex.EncodeToString(digest[:])
	w.Header().Set("ETag", `"`+tag+`"`)
	// A proxy that compresses the list may add a suffix to the tag, so look
	// for the digest rather than comparing the whole header.
	if strings.Contains(r.Header.Get("If-None-Match"), tag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/feed+json; charset=utf-8")
	_, _ = w.Write(body)
}

// readCatalogue reads one page: the first, or the one after the place that the
// page before it named. It returns sql.ErrNoRows when the site isn't public.
func readCatalogue(ctx context.Context, db *sql.DB, origin, after string) (catalogue, error) {
	list := catalogue{
		Version: catalogueVersion, HomePageURL: origin, FeedURL: origin + catalogueAddress,
		Cookbook: catalogueSite{Cookbooks: []catalogueBook{}}, Items: []json.RawMessage{},
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return list, err
	}
	defer tx.Rollback()
	if err := tx.QueryRowContext(ctx, `SELECT site_name FROM instance_settings WHERE id=1 AND public_instance=1`).Scan(&list.Title); err != nil {
		return list, err
	}
	if err := addCatalogueBooks(ctx, tx, &list); err != nil {
		return list, err
	}
	if err := addCatalogueRecipes(ctx, tx, &list, origin, after); err != nil {
		return list, err
	}
	return list, tx.Commit()
}

func addCatalogueBooks(ctx context.Context, tx *sql.Tx, list *catalogue) error {
	rows, err := tx.QueryContext(ctx, catalogueBooksQuery)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var book catalogueBook
		if err := rows.Scan(&book.ID, &book.Title, &book.Description); err != nil {
			return err
		}
		list.Cookbook.Cookbooks = append(list.Cookbook.Cookbooks, book)
	}
	return rows.Err()
}

func addCatalogueRecipes(ctx context.Context, tx *sql.Tx, list *catalogue, origin, after string) error {
	afterID, afterCreated, _ := strings.Cut(after, " ")
	rows, err := tx.QueryContext(ctx, catalogueRecipesQuery, afterID, afterCreated, afterID, catalogueMaxRecipes+1)
	if err != nil {
		return err
	}
	defer rows.Close()
	size, last := 0, ""
	for rows.Next() {
		var item publicRecipeDetail
		var ingredients, steps, tags, imagePath, books string
		if err := rows.Scan(&item.ID, &item.CreatorName, &item.Title, &item.Description, &ingredients, &steps, &item.Servings, &item.PrepTime, &item.CookTime, &tags, &item.Version, &item.CreatedAt, &item.UpdatedAt, &imagePath, &books); err != nil {
			return err
		}
		var bookIDs []string
		if err := errors.Join(json.Unmarshal([]byte(ingredients), &item.Ingredients), json.Unmarshal([]byte(steps), &item.Steps), json.Unmarshal([]byte(tags), &item.Tags), json.Unmarshal([]byte(books), &bookIDs)); err != nil {
			return err
		}
		if imagePath != "" {
			item.Image = "/api/recipes/" + item.ID + "/image"
		}
		encoded, err := json.Marshal(catalogueItemFrom(item, bookIDs, origin))
		if err != nil {
			return err
		}
		size += len(encoded)
		if len(list.Items) == catalogueMaxRecipes || (size > catalogueMaxBytes && len(list.Items) > 0) {
			list.NextURL = origin + catalogueAddress + "?after=" + url.QueryEscape(last)
			break
		}
		list.Items = append(list.Items, encoded)
		last = item.ID + " " + item.CreatedAt
	}
	return rows.Err()
}

func catalogueItemFrom(item publicRecipeDetail, bookIDs []string, origin string) catalogueItem {
	described := schemaRecipeFrom(item, origin)
	text := item.Description
	if text == "" {
		text = item.Title
	}
	var authors []catalogueAuthor
	if item.CreatorName != "" {
		authors = []catalogueAuthor{{Name: item.CreatorName}}
	}
	return catalogueItem{
		ID: described.URL, URL: described.URL, Title: item.Title, Text: text, Image: described.Image,
		Published: item.CreatedAt, Modified: item.UpdatedAt,
		Authors: authors, Tags: item.Tags,
		Cookbook: catalogueItemExtras{RecipeID: item.ID, Version: item.Version, CookbookIDs: bookIDs, Recipe: described},
	}
}

func recipePageURL(origin, recipeID string) string {
	return origin + "/recipe?id=" + url.QueryEscape(recipeID)
}
