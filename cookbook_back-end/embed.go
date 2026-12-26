package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"html/template"
	"image"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// An embed shows one public recipe inside a page on another website. It is off
// until the site's managers turn it on. The page is small, has no scripts, and
// may be kept for an hour by a reader's browser and by any cache in front of
// this site, so a popular blog post doesn't bring the site down. A withdrawn
// recipe can therefore stay visible for up to an hour to people who loaded it.
const (
	embedAddress      = "/api/public/embed"
	embedPhotoAddress = "/api/public/embed-photo"
	embedCache        = "public, max-age=3600"
	embedMissingCache = "public, max-age=300"
	maxKeptPhotos     = 200
)

type embedHandler struct {
	db     *sql.DB
	origin string
}

const embedStyle = `*{box-sizing:border-box}body{margin:0;font:15px/1.5 Arial,sans-serif;color:#243b32}
main{display:flex;flex-wrap:wrap;gap:16px;padding:16px;background:#fbf9f2;border:1px solid #d9d3c5;border-radius:6px}
img{width:150px;height:150px;object-fit:cover;border-radius:4px}main>div{flex:1 1 0;min-width:0;overflow-wrap:anywhere}
h1{margin:0 0 4px;font:500 22px/1.2 Georgia,serif}h2{margin:18px 0 6px;font:500 18px Georgia,serif}p{margin:0 0 8px}
.about{color:#526258}ul,ol{margin:0;padding-left:20px}li{margin-bottom:6px}a{color:#214b3c;font-weight:700}section{flex-basis:100%}
@media(max-width:420px){img{width:96px;height:96px}h1{font-size:19px}}`

var embedPage = template.Must(template.New("embed").Funcs(template.FuncMap{"line": ingredientLine}).Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><meta name="robots" content="noindex">
<title>{{if .Recipe}}{{.Recipe.Title}}{{else}}Recipe unavailable{{end}}</title><style>` + embedStyle + `</style></head><body><main>
{{- with .Recipe}}
{{if $.Photo}}<img src="{{$.Photo}}" alt="" width="150" height="150">{{end}}
<div><h1>{{.Title}}</h1><p class="about">{{$.About}}</p>
{{if and $.Full .Description}}<p>{{.Description}}</p>{{end}}
<a href="{{$.Link}}" target="_blank" rel="noopener">See it on {{$.Host}}</a></div>
{{if $.Full}}<section>{{if .Ingredients}}<h2>Ingredients</h2><ul>{{range .Ingredients}}<li>{{line .}}</li>{{end}}</ul>{{end}}
{{if .Steps}}<h2>Steps</h2><ol>{{range .Steps}}<li>{{.Text}}</li>{{end}}</ol>{{end}}</section>{{end}}
{{- else}}<p>This recipe isn’t shown here at the moment.</p>{{end}}
</main></body></html>
`))

var embedPolicy = func() string {
	digest := sha256.Sum256([]byte(embedStyle))
	return "default-src 'none'; img-src 'self'; style-src 'sha256-" + base64.StdEncoding.EncodeToString(digest[:]) + "'; base-uri 'none'; form-action 'none'; frame-ancestors *"
}()

type embedView struct {
	Recipe                   *publicRecipeDetail
	Full                     bool
	Photo, About, Link, Host string
}

func (h embedHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	recipeID := r.URL.Query().Get("id")
	item, err := readEmbeddableRecipe(r, h.db, recipeID)
	view := embedView{Full: r.URL.Query().Has("full")}
	status, cache := http.StatusOK, embedCache
	switch {
	case errors.Is(err, errRecipeDetailNotFound):
		status, cache = http.StatusNotFound, embedMissingCache
	case err != nil:
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	default:
		view.Recipe = &item
		view.About = aboutRecipe(item)
		view.Link = recipePageURL(h.origin, item.ID)
		_, view.Host, _ = strings.Cut(h.origin, "://")
		if item.Image != "" {
			// The version changes the address when the photo changes.
			view.Photo = fmt.Sprintf("%s?id=%s&v=%d", embedPhotoAddress, url.QueryEscape(item.ID), item.Version)
		}
	}
	var page bytes.Buffer
	if err := embedPage.Execute(&page, view); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	w.Header().Del("X-Frame-Options")
	w.Header().Set("Content-Security-Policy", embedPolicy)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", cache)
	w.WriteHeader(status)
	_, _ = w.Write(page.Bytes())
}

// readEmbeddableRecipe gives one answer, errRecipeDetailNotFound, whether
// embeds are off, the recipe isn't public or there is no such recipe.
func readEmbeddableRecipe(r *http.Request, db *sql.DB, recipeID string) (publicRecipeDetail, error) {
	var allowed bool
	if err := db.QueryRowContext(r.Context(), `SELECT embeds_enabled FROM instance_settings WHERE id=1`).Scan(&allowed); err != nil {
		return publicRecipeDetail{}, err
	}
	if !allowed || !validPublicRecipeDetailID(recipeID) {
		return publicRecipeDetail{}, errRecipeDetailNotFound
	}
	item, err := readPublicRecipe(r.Context(), db, recipeID)
	if errors.Is(err, errRecipeDetailDenied) {
		err = errRecipeDetailNotFound
	}
	return item, err
}

func aboutRecipe(item publicRecipeDetail) string {
	var parts []string
	if item.CreatorName != "" {
		parts = append(parts, "By "+item.CreatorName)
	}
	if minutes := item.PrepTime + item.CookTime; minutes >= 60 && minutes%60 != 0 {
		parts = append(parts, fmt.Sprintf("%d hr %d min", minutes/60, minutes%60))
	} else if minutes >= 60 {
		parts = append(parts, fmt.Sprintf("%d hr", minutes/60))
	} else if minutes > 0 {
		parts = append(parts, fmt.Sprintf("%d min", minutes))
	}
	if item.Servings > 0 {
		parts = append(parts, fmt.Sprintf("serves %d", item.Servings))
	}
	return strings.Join(parts, ", ")
}

// embedPhotoHandler serves a recipe's photo shrunk to a few dozen kilobytes.
// Shrunk photos are kept in memory, and made one at a time, because opening a
// large photo takes a lot of it.
type embedPhotoHandler struct {
	db       *sql.DB
	mediaDir string
	mu       sync.Mutex
	kept     map[string][]byte
}

func (h *embedPhotoHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	recipeID := r.URL.Query().Get("id")
	item, err := readEmbeddableRecipe(r, h.db, recipeID)
	if err != nil && !errors.Is(err, errRecipeDetailNotFound) {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	var name string
	if err == nil && item.Image != "" {
		err = h.db.QueryRowContext(r.Context(), `SELECT image_path FROM recipes WHERE id=?`, recipeID).Scan(&name)
	}
	if err != nil || !validStoredImageName(name) {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	photo, err := h.shrunk(name)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", embedCache)
	keepPhotoOnThisSite(w)
	_, _ = w.Write(photo)
}

func (h *embedPhotoHandler) shrunk(name string) ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if photo, ok := h.kept[name]; ok {
		return photo, nil
	}
	data, err := os.ReadFile(filepath.Join(h.mediaDir, name))
	if err != nil {
		return nil, err
	}
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if int64(config.Width)*int64(config.Height) > maxRecipeImagePixels {
		return nil, errors.New("photo is too large to shrink")
	}
	photo, err := shrinkPhoto(data)
	if err != nil {
		return nil, err
	}
	if h.kept == nil || len(h.kept) >= maxKeptPhotos {
		h.kept = map[string][]byte{}
	}
	h.kept[name] = photo
	return photo, nil
}

// keepPhotoOnThisSite tells browsers not to show a photo in another website's
// own page, so nobody can use this site as free photo hosting. An embed still
// works, because the photo is then in a page from this site.
func keepPhotoOnThisSite(w http.ResponseWriter) {
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
}
