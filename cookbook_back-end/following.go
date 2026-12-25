package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"log"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Following is a one-way subscription to a public cookbook on another Cookbook
// site. This site reads the other site's feed about once an hour and keeps a
// read-only copy. It shares no accounts, keys or messages with federation.
const (
	followCheckInterval  = time.Hour
	followWorkerPoll     = 5 * time.Minute
	followRequestTimeout = 30 * time.Second
	followNewsWindow     = 14 * 24 * time.Hour
	maxFollowedCookbooks = 100
	maxFollowFeedBytes   = cookbookFeedMaxBytes + 2<<20
)

var (
	errFollowAddress     = errors.New("not the address of a cookbook on a Cookbook site")
	errFollowNotOffered  = errors.New("the other site does not offer this cookbook")
	errFollowNotFound    = errors.New("followed cookbook not found")
	followedIDPattern    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)
	followedTitleMaximum = 200
)

type followedCookbook struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	SiteName    string `json:"site_name"`
	// SiteHost is the part another site cannot make up, so the page always
	// shows it next to the name the site gave itself.
	SiteHost           string                  `json:"site_host"`
	SourceURL          string                  `json:"source_url"`
	State              string                  `json:"state"`
	RecipeCount        int                     `json:"recipe_count"`
	OfferedRecipeCount int                     `json:"offered_recipe_count"`
	NewsCount          int                     `json:"news_count"`
	LastReadAt         string                  `json:"last_read_at"`
	Recipes            []followedRecipeSummary `json:"recipes,omitempty"`

	origin, cookbookID, etag string
}

type followedRecipeSummary struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	CreatorName string `json:"creator_name"`
	PrepTime    int    `json:"prep_time_minutes"`
	CookTime    int    `json:"cook_time_minutes"`
	StepCount   int    `json:"step_count"`
	Image       string `json:"image,omitempty"`
	// News is "new" or "changed" for two weeks after the feed brought it.
	News string `json:"news,omitempty"`
}

type followFeed struct {
	siteName, title, description, etag string
	offeredRecipeCount                 int
	recipes                            []publicRecipeDetail
	unchanged                          bool
}

// buildFollowClient reuses the federation transport, which only connects to
// public addresses over verified HTTPS and does not follow redirects.
func buildFollowClient() *http.Client {
	client := buildFederationDeliveryClient(nil)
	client.Timeout = followRequestTimeout
	if transport, ok := client.Transport.(*http.Transport); ok {
		transport.MaxConnsPerHost = 4
	}
	return client
}

// parseFollowAddress accepts the address of a cookbook page, as copied from a
// browser, and returns the site and the cookbook it names.
func parseFollowAddress(raw string) (origin, cookbookID string, err error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 2000 {
		return "", "", errFollowAddress
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil || (parsed.Path != "/cookbook" && parsed.Path != "/cookbook.html") {
		return "", "", errFollowAddress
	}
	origin, err = canonicalFederationOrigin(parsed.Scheme + "://" + parsed.Host)
	if err != nil {
		return "", "", errFollowAddress
	}
	cookbookID = parsed.Query().Get("id")
	if !followedIDPattern.MatchString(cookbookID) {
		return "", "", errFollowAddress
	}
	return origin, cookbookID, nil
}

func followGet(ctx context.Context, client *http.Client, address, etag string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "Cookbook")
	if etag != "" {
		request.Header.Set("If-None-Match", etag)
	}
	return client.Do(request)
}

func readFollowFeed(ctx context.Context, client *http.Client, origin, cookbookID, etag string) (followFeed, error) {
	response, err := followGet(ctx, client, origin+"/api/public/cookbooks/"+cookbookID+"/feed", etag)
	if err != nil {
		return followFeed{}, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotModified && etag != "" {
		return followFeed{unchanged: true}, nil
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxFollowFeedBytes+1))
	if err != nil {
		return followFeed{}, err
	}
	if len(body) > maxFollowFeedBytes || !utf8.Valid(body) {
		return followFeed{}, errors.New("cookbook feed is too large or not text")
	}
	if response.StatusCode == http.StatusNotFound {
		// Only Cookbook's own answer counts as "no longer offered". A 404 page
		// from a half-configured server must not erase what was followed.
		var answer struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &answer) == nil && answer.Error == "not_found" {
			return followFeed{}, errFollowNotOffered
		}
	}
	if response.StatusCode != http.StatusOK {
		return followFeed{}, fmt.Errorf("cookbook feed returned status %d", response.StatusCode)
	}
	feed, err := decodeFollowFeed(body, cookbookID)
	feed.etag = response.Header.Get("ETag")
	if len(feed.etag) > 200 {
		feed.etag = ""
	}
	return feed, err
}

func decodeFollowFeed(body []byte, cookbookID string) (followFeed, error) {
	var document cookbookFeed
	if err := json.Unmarshal(body, &document); err != nil {
		return followFeed{}, errors.New("cookbook feed is not readable")
	}
	title := strings.TrimSpace(document.Cookbook.Title)
	if document.Format != cookbookFeedFormat || document.Version != cookbookFeedVersion || document.Cookbook.ID != cookbookID ||
		title == "" || len(title) > followedTitleMaximum || len(document.Cookbook.Description) > 5000 || len(document.SiteName) > 500 ||
		len(document.Recipes) > cookbookFeedMaxRecipes || document.Cookbook.RecipeCount < 0 {
		return followFeed{}, errors.New("cookbook feed has an unsupported shape")
	}
	feed := followFeed{siteName: strings.TrimSpace(document.SiteName), title: title, description: document.Cookbook.Description, offeredRecipeCount: document.Cookbook.RecipeCount}
	seen := make(map[string]struct{}, len(document.Recipes))
	for _, raw := range document.Recipes {
		// One recipe this version can't show must not block the others.
		item, ok := decodeFollowedRecipe(raw)
		if _, duplicate := seen[item.ID]; !ok || duplicate {
			continue
		}
		seen[item.ID] = struct{}{}
		feed.recipes = append(feed.recipes, item)
	}
	return feed, nil
}

// decodeFollowedRecipe holds another site's recipe to the same limits as one
// written here.
func decodeFollowedRecipe(raw []byte) (publicRecipeDetail, bool) {
	var item publicRecipeDetail
	if json.Unmarshal(raw, &item) != nil || !followedIDPattern.MatchString(item.ID) || len(item.CreatorName) > 200 || item.Version < 0 {
		return publicRecipeDetail{}, false
	}
	input := recipeInput{Title: item.Title, Description: item.Description, Ingredients: item.Ingredients, Steps: item.Steps, Servings: item.Servings, PrepTime: item.PrepTime, CookTime: item.CookTime, Tags: item.Tags}
	if input.validate() != nil {
		return publicRecipeDetail{}, false
	}
	item.Title, item.Description, item.Tags = input.Title, input.Description, input.Tags
	if item.Ingredients == nil {
		item.Ingredients = []ingredient{}
	}
	if item.Steps == nil {
		item.Steps = []recipeStep{}
	}
	return item, true
}

// sameFollowedRecipe ignores bookkeeping, so that republishing a recipe without
// editing it does not mark it as changed.
func sameFollowedRecipe(before, after publicRecipeDetail) bool {
	for _, item := range []*publicRecipeDetail{&before, &after} {
		item.Version, item.CreatedAt, item.UpdatedAt = 0, "", ""
	}
	first, firstErr := json.Marshal(before)
	second, secondErr := json.Marshal(after)
	return firstErr == nil && secondErr == nil && bytes.Equal(first, second)
}

// saveFollowFeed replaces the kept copy with what the feed now offers. A recipe
// that has left the feed is deleted here too: its cook took it back.
func saveFollowFeed(ctx context.Context, tx *sql.Tx, followID string, feed followFeed, now int64) error {
	result, err := tx.ExecContext(ctx, `UPDATE followed_cookbooks SET site_name=?,title=?,description=?,offered_recipe_count=?,state='ok',etag=?,last_checked_at=?,last_read_at=? WHERE id=?`,
		feed.siteName, feed.title, feed.description, feed.offeredRecipeCount, feed.etag, now, now, followID)
	if err != nil {
		return err
	}
	if changed, err := result.RowsAffected(); err != nil || changed != 1 {
		return errors.Join(errFollowNotFound, err)
	}
	type keptRecipe struct {
		item                 publicRecipeDetail
		firstSeen, changedAt int64
	}
	kept := map[string]keptRecipe{}
	rows, err := tx.QueryContext(ctx, `SELECT recipe_id,recipe_json,first_seen_at,changed_at FROM followed_recipes WHERE follow_id=?`, followID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id, body string
		var recipe keptRecipe
		if err := rows.Scan(&id, &body, &recipe.firstSeen, &recipe.changedAt); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(body), &recipe.item); err != nil {
			return err
		}
		kept[id] = recipe
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM followed_recipes WHERE follow_id=?`, followID); err != nil {
		return err
	}
	for position, item := range feed.recipes {
		firstSeen, changedAt := now, now
		if before, exists := kept[item.ID]; exists {
			firstSeen = before.firstSeen
			if sameFollowedRecipe(before.item, item) {
				changedAt = before.changedAt
			}
		}
		body, err := json.Marshal(item)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO followed_recipes(follow_id,recipe_id,position,recipe_json,first_seen_at,changed_at) VALUES(?,?,?,?,?,?)`, followID, item.ID, position, string(body), firstSeen, changedAt); err != nil {
			return err
		}
	}
	return nil
}

// checkFollowedCookbook reads the other site before opening a transaction,
// because the database has a single connection.
func checkFollowedCookbook(ctx context.Context, db *sql.DB, client *http.Client, followID string, now time.Time) error {
	var origin, cookbookID, etag string
	err := db.QueryRowContext(ctx, `SELECT origin,cookbook_id,etag FROM followed_cookbooks WHERE id=?`, followID).Scan(&origin, &cookbookID, &etag)
	if errors.Is(err, sql.ErrNoRows) {
		return errFollowNotFound
	}
	if err != nil {
		return err
	}
	feed, readErr := readFollowFeed(ctx, client, origin, cookbookID, etag)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	switch {
	case errors.Is(readErr, errFollowNotOffered):
		if _, err := tx.ExecContext(ctx, `DELETE FROM followed_recipes WHERE follow_id=?`, followID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE followed_cookbooks SET state='withdrawn',etag='',description='',offered_recipe_count=0,last_checked_at=? WHERE id=?`, now.Unix(), followID)
	case readErr != nil:
		log.Printf("followed cookbook %s could not be read: %v", followID, readErr)
		_, err = tx.ExecContext(ctx, `UPDATE followed_cookbooks SET state='unreachable',last_checked_at=? WHERE id=?`, now.Unix(), followID)
	case feed.unchanged:
		_, err = tx.ExecContext(ctx, `UPDATE followed_cookbooks SET state='ok',last_checked_at=?,last_read_at=? WHERE id=?`, now.Unix(), now.Unix(), followID)
	default:
		err = saveFollowFeed(ctx, tx, followID, feed, now.Unix())
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func checkDueFollowedCookbooks(ctx context.Context, db *sql.DB, client *http.Client, now time.Time) error {
	rows, err := db.QueryContext(ctx, `SELECT id FROM followed_cookbooks WHERE last_checked_at<=? ORDER BY last_checked_at,id`, now.Add(-followCheckInterval).Unix())
	if err != nil {
		return err
	}
	defer rows.Close()
	due := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		due = append(due, id)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return err
	}
	var failures []error
	for _, id := range due {
		if err := checkFollowedCookbook(ctx, db, client, id, now); err != nil && !errors.Is(err, errFollowNotFound) {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func startFollowWorker(ctx context.Context, db *sql.DB, client *http.Client) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(followWorkerPoll)
		defer ticker.Stop()
		for {
			if err := checkDueFollowedCookbooks(ctx, db, client, time.Now()); err != nil && ctx.Err() == nil {
				log.Printf("followed cookbook check failed: %v", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return done
}

// following serves /api/following. Everyone signed in can read what the site
// follows. Only the people who manage the site's settings choose what that is.
func (h apiHandler) followedCookbooks(w http.ResponseWriter, r *http.Request) {
	canManage, err := canManageInstanceSettings(r.Context(), h.db, authenticatedUser(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	h.listFollowedCookbooks(w, r, canManage)
}

func (h apiHandler) followedCookbook(w http.ResponseWriter, r *http.Request) {
	item, err := readFollowedCookbook(r.Context(), h.db, r.PathValue("id"), time.Now())
	writeFollowResult(w, http.StatusOK, item, err)
}

func (h apiHandler) followedRecipe(w http.ResponseWriter, r *http.Request) {
	item, _, err := readFollowedRecipe(r.Context(), h.db, r.PathValue("id"), r.PathValue("recipe_id"))
	writeFollowResult(w, http.StatusOK, item, err)
}

func (h apiHandler) unfollowCookbook(w http.ResponseWriter, r *http.Request) {
	if !h.requireInstanceManager(w, r) {
		return
	}
	result, err := h.db.ExecContext(r.Context(), `DELETE FROM followed_cookbooks WHERE id=?`, r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if removed, _ := result.RowsAffected(); removed == 0 {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h apiHandler) checkFollowedCookbookNow(w http.ResponseWriter, r *http.Request) {
	if !h.requireInstanceManager(w, r) {
		return
	}
	id := r.PathValue("id")
	if err := checkFollowedCookbook(r.Context(), h.db, h.followClient, id, time.Now()); err != nil {
		writeFollowResult(w, 0, nil, err)
		return
	}
	item, err := readFollowedCookbook(r.Context(), h.db, id, time.Now())
	writeFollowResult(w, http.StatusOK, item, err)
}

func (h apiHandler) requireInstanceManager(w http.ResponseWriter, r *http.Request) bool {
	canManage, err := canManageInstanceSettings(r.Context(), h.db, authenticatedUser(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return false
	}
	if !canManage {
		writeError(w, http.StatusForbidden, "forbidden")
	}
	return canManage
}

func writeFollowResult(w http.ResponseWriter, status int, value any, err error) {
	switch {
	case errors.Is(err, errFollowNotFound):
		writeError(w, http.StatusNotFound, "not_found")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "storage_error")
	default:
		writeJSON(w, status, value)
	}
}

func (h apiHandler) followCookbook(w http.ResponseWriter, r *http.Request) {
	if !h.requireInstanceManager(w, r) {
		return
	}
	var input struct {
		Address string `json:"address"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	origin, cookbookID, err := parseFollowAddress(input.Address)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_cookbook_address")
		return
	}
	if origin == "https://"+strings.ToLower(r.Host) {
		writeError(w, http.StatusBadRequest, "own_site")
		return
	}
	var total, already int
	if err := h.db.QueryRowContext(r.Context(), `SELECT COUNT(*),COUNT(CASE WHEN origin=? AND cookbook_id=? THEN 1 END) FROM followed_cookbooks`, origin, cookbookID).Scan(&total, &already); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if already > 0 {
		writeError(w, http.StatusConflict, "already_following")
		return
	}
	if total >= maxFollowedCookbooks {
		writeError(w, http.StatusConflict, "too_many_followed")
		return
	}
	feed, err := readFollowFeed(r.Context(), h.followClient, origin, cookbookID, "")
	if errors.Is(err, errFollowNotOffered) {
		writeError(w, http.StatusUnprocessableEntity, "cookbook_not_offered")
		return
	}
	if err != nil {
		log.Printf("cookbook could not be followed: %v", err)
		writeError(w, http.StatusUnprocessableEntity, "site_unreadable")
		return
	}
	now := time.Now()
	id := newID()
	tx, err := h.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(r.Context(), `INSERT INTO followed_cookbooks(id,origin,cookbook_id,site_name,title,description,offered_recipe_count,state,etag,followed_at,last_checked_at,last_read_at) VALUES(?,?,?,'','','',0,'ok','',?,0,0) ON CONFLICT(origin,cookbook_id) DO NOTHING`, id, origin, cookbookID, now.Unix())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if added, _ := result.RowsAffected(); added == 0 {
		writeError(w, http.StatusConflict, "already_following")
		return
	}
	if err := saveFollowFeed(r.Context(), tx, id, feed, now.Unix()); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	item, err := readFollowedCookbook(r.Context(), h.db, id, now)
	writeFollowResult(w, http.StatusCreated, item, err)
}

// A recipe is news if it arrived, or last changed, after the cookbook was first
// followed and within the last two weeks.
const followedNewsPredicate = `(p.changed_at>f.followed_at AND p.changed_at>?)`

const followedCookbookColumns = `SELECT f.id,f.origin,f.cookbook_id,f.site_name,f.title,f.description,f.state,f.offered_recipe_count,f.last_read_at,
	(SELECT COUNT(*) FROM followed_recipes p WHERE p.follow_id=f.id),
	(SELECT COUNT(*) FROM followed_recipes p WHERE p.follow_id=f.id AND ` + followedNewsPredicate + `)
	FROM followed_cookbooks f`

func scanFollowedCookbook(row interface{ Scan(...any) error }) (followedCookbook, error) {
	var item followedCookbook
	var lastRead int64
	if err := row.Scan(&item.ID, &item.origin, &item.cookbookID, &item.SiteName, &item.Title, &item.Description, &item.State, &item.OfferedRecipeCount, &lastRead, &item.RecipeCount, &item.NewsCount); err != nil {
		return item, err
	}
	item.SiteHost = strings.TrimPrefix(item.origin, "https://")
	item.SourceURL = item.origin + "/cookbook?id=" + url.QueryEscape(item.cookbookID)
	item.LastReadAt = time.Unix(lastRead, 0).UTC().Format(time.RFC3339)
	return item, nil
}

func (h apiHandler) listFollowedCookbooks(w http.ResponseWriter, r *http.Request, canManage bool) {
	rows, err := h.db.QueryContext(r.Context(), followedCookbookColumns+` ORDER BY lower(f.title),f.id`, time.Now().Add(-followNewsWindow).Unix())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	defer rows.Close()
	items := []followedCookbook{}
	for rows.Next() {
		item, err := scanFollowedCookbook(rows)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "storage_error")
			return
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"can_manage": canManage, "cookbooks": items})
}

func readFollowedCookbook(ctx context.Context, db *sql.DB, id string, now time.Time) (followedCookbook, error) {
	newsSince := now.Add(-followNewsWindow).Unix()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return followedCookbook{}, err
	}
	defer tx.Rollback()
	item, err := scanFollowedCookbook(tx.QueryRowContext(ctx, followedCookbookColumns+` WHERE f.id=?`, newsSince, id))
	if errors.Is(err, sql.ErrNoRows) {
		return item, errFollowNotFound
	}
	if err != nil {
		return item, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT p.recipe_json,CASE WHEN NOT `+followedNewsPredicate+` THEN '' WHEN p.first_seen_at>f.followed_at AND p.first_seen_at>? THEN 'new' ELSE 'changed' END
		FROM followed_recipes p JOIN followed_cookbooks f ON f.id=p.follow_id WHERE p.follow_id=? ORDER BY p.position`, newsSince, newsSince, id)
	if err != nil {
		return item, err
	}
	defer rows.Close()
	for rows.Next() {
		var body, news string
		var kept publicRecipeDetail
		if err := rows.Scan(&body, &news); err != nil {
			return item, err
		}
		if err := json.Unmarshal([]byte(body), &kept); err != nil {
			return item, err
		}
		item.Recipes = append(item.Recipes, followedRecipeSummary{ID: kept.ID, Title: kept.Title, CreatorName: kept.CreatorName, PrepTime: kept.PrepTime, CookTime: kept.CookTime, StepCount: len(kept.Steps), Image: followedImagePath(id, kept), News: news})
	}
	return item, rows.Err()
}

// followedImagePath points the browser at this site, which fetches the photo.
// The page's security policy doesn't allow pictures from other sites, and this
// way the other site never sees who is looking.
func followedImagePath(followID string, item publicRecipeDetail) string {
	if item.Image == "" {
		return ""
	}
	return fmt.Sprintf("/api/following/%s/recipes/%s/image?v=%d", followID, item.ID, item.Version)
}

func readFollowedRecipe(ctx context.Context, db *sql.DB, followID, recipeID string) (publicRecipeDetail, string, error) {
	var item publicRecipeDetail
	var body, origin string
	err := db.QueryRowContext(ctx, `SELECT p.recipe_json,f.origin FROM followed_recipes p JOIN followed_cookbooks f ON f.id=p.follow_id WHERE p.follow_id=? AND p.recipe_id=?`, followID, recipeID).Scan(&body, &origin)
	if errors.Is(err, sql.ErrNoRows) {
		return item, "", errFollowNotFound
	}
	if err != nil {
		return item, "", err
	}
	if err := json.Unmarshal([]byte(body), &item); err != nil {
		return item, "", err
	}
	item.Image = followedImagePath(followID, item)
	return item, origin, nil
}

// copyFollowedRecipe gives the reader their own editable recipe. It keeps the
// cook's name and a link to the original, and stays when the site unfollows.
func (h apiHandler) copyFollowedRecipe(w http.ResponseWriter, r *http.Request) {
	followID, recipeID := r.PathValue("id"), r.PathValue("recipe_id")
	item, origin, err := readFollowedRecipe(r.Context(), h.db, followID, recipeID)
	if err != nil {
		writeFollowResult(w, 0, nil, err)
		return
	}
	tx, err := h.db.BeginTx(r.Context(), nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	defer tx.Rollback()
	userID := authenticatedUser(r)
	id, err := insertRecipeCopy(r.Context(), tx, userID, recipe{
		SourceRecipeID: origin + "/recipe?id=" + url.QueryEscape(recipeID),
		CreatorName:    item.CreatorName, Title: item.Title, Description: item.Description,
		Ingredients: item.Ingredients, Steps: item.Steps, Servings: item.Servings,
		PrepTime: item.PrepTime, CookTime: item.CookTime, Tags: item.Tags,
	}, nil)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	created, err := readRecipeDetail(r.Context(), tx, ContentActor{AccountID: userID}, id)
	if err == nil {
		err = tx.Commit()
	}
	writeFollowResult(w, http.StatusCreated, created, err)
}

func (h apiHandler) followedRecipeImage(w http.ResponseWriter, r *http.Request) {
	followID, recipeID := r.PathValue("id"), r.PathValue("recipe_id")
	item, origin, err := readFollowedRecipe(r.Context(), h.db, followID, recipeID)
	if err != nil {
		writeFollowResult(w, 0, nil, err)
		return
	}
	if item.Image == "" {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	response, err := followGet(r.Context(), h.followClient, origin+"/api/recipes/"+recipeID+"/image", "")
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, maxRecipeImageBytes+1))
	if err != nil || response.StatusCode != http.StatusOK || len(data) > maxRecipeImageBytes {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	// The other site's word for the file type is not trusted.
	_, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || (format != "jpeg" && format != "png" && format != "webp") {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	w.Header().Set("Content-Type", "image/"+format)
	// The photo is already public on its own site, and the address changes with
	// the recipe's version, so a day in this browser's cache saves refetching.
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Content-Disposition", "inline; filename=recipe-image")
	_, _ = w.Write(data)
}
