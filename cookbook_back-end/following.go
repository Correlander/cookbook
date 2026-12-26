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
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// Following is a one-way subscription to what another Cookbook site shares with
// the public: everything, some of its cookbooks, or single recipes. This site
// reads the other site's catalogue about once an hour and keeps a read-only copy
// of what was chosen.
const (
	followCheckInterval  = time.Hour
	followWorkerPoll     = 5 * time.Minute
	followRequestTimeout = 30 * time.Second
	followNewsWindow     = 14 * 24 * time.Hour
	maxFollowedSites     = 100
	maxFollowChoices     = 5000
	maxCatalogueRead     = catalogueMaxBytes + 2<<20
	maxCataloguePages    = 10
	catalogueTimeout     = 2 * time.Minute
)

var (
	errFollowAddress   = errors.New("not the address of a Cookbook site")
	errFollowOwnSite   = errors.New("the address is this site's own")
	errNotOffered      = errors.New("the other site shares nothing with the public")
	errSiteUnreadable  = errors.New("the other site could not be read")
	errTooManyFollowed = errors.New("this site follows as many sites as it can")
	errFollowNotFound  = errors.New("followed site not found")
	followedIDPattern  = regexp.MustCompile(`^[A-Za-z0-9_-]{1,200}$`)
)

type followedSite struct {
	ID       string `json:"id"`
	SiteName string `json:"site_name"`
	// SiteHost is the part another site cannot make up, so the page always
	// shows it next to the name the site gave itself.
	SiteHost           string `json:"site_host"`
	State              string `json:"state"`
	Everything         bool   `json:"everything"`
	OfferedRecipeCount int    `json:"offered_recipe_count"`
	LastReadAt         string `json:"last_read_at"`
	followedCount
	Cookbooks []followedBook `json:"cookbooks"`
	// Others counts the recipes that are in none of Cookbooks.
	Others  followedCount           `json:"others"`
	Recipes []followedRecipeSummary `json:"recipes,omitempty"`
}

type followedCount struct {
	RecipeCount int `json:"recipe_count"`
	NewsCount   int `json:"news_count"`
}

func (c *followedCount) add(news string) {
	c.RecipeCount++
	if news != "" {
		c.NewsCount++
	}
}

type followedBook struct {
	catalogueBook
	followedCount
}

// followChoices is what this site's managers ticked.
type followChoices struct {
	Everything  bool     `json:"everything"`
	CookbookIDs []string `json:"cookbook_ids"`
	RecipeIDs   []string `json:"recipe_ids"`
}

type followedRecipeSummary struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	CreatorName string `json:"creator_name"`
	PrepTime    int    `json:"prep_time_minutes"`
	CookTime    int    `json:"cook_time_minutes"`
	StepCount   int    `json:"step_count"`
	Image       string `json:"image,omitempty"`
	// News is "new" or "changed" for two weeks after a check brought it.
	News        string   `json:"news,omitempty"`
	CookbookIDs []string `json:"cookbook_ids"`
}

// offeredCatalogue is another site's catalogue after checking it.
type offeredCatalogue struct {
	siteName, etag string
	// next is the place where the following page starts, or empty at the end.
	next      string
	books     []catalogueBook
	recipes   []offeredRecipe
	unchanged bool
}

type offeredRecipe struct {
	publicRecipeDetail
	bookIDs []string
}

func buildFollowClient() *http.Client {
	client := buildOutboundClient(nil)
	client.Timeout = followRequestTimeout
	if transport, ok := client.Transport.(*http.Transport); ok {
		transport.MaxConnsPerHost = 4
	}
	return client
}

// parseFollowAddress accepts the address of any page on another site, as copied
// from a browser. A cookbook's or recipe's own page also says which one is meant.
func parseFollowAddress(raw string) (origin string, meant followChoices, err error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > 2000 {
		return "", meant, errFollowAddress
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.User != nil {
		return "", meant, errFollowAddress
	}
	origin, err = canonicalSiteOrigin(parsed.Scheme + "://" + parsed.Host)
	if err != nil {
		return "", meant, errFollowAddress
	}
	if id := parsed.Query().Get("id"); followedIDPattern.MatchString(id) {
		switch strings.TrimSuffix(parsed.Path, ".html") {
		case "/cookbook":
			meant.CookbookIDs = []string{id}
		case "/recipe":
			meant.RecipeIDs = []string{id}
		}
	}
	return origin, meant, nil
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

// readOfferedCatalogue reads every page or fails. Half a list would look as if
// the other site had taken back everything in the other half.
func readOfferedCatalogue(ctx context.Context, client *http.Client, origin, etag string) (offeredCatalogue, error) {
	ctx, cancel := context.WithTimeout(ctx, catalogueTimeout)
	defer cancel()
	offered, err := readCataloguePage(ctx, client, origin+catalogueAddress, etag)
	if err != nil || offered.unchanged {
		return offered, err
	}
	seen := map[string]bool{}
	for _, item := range offered.recipes {
		seen[item.ID] = true
	}
	for pages := 1; offered.next != ""; pages++ {
		if pages == maxCataloguePages {
			return offeredCatalogue{}, errors.New("catalogue has too many pages")
		}
		page, err := readCataloguePage(ctx, client, origin+catalogueAddress+"?after="+url.QueryEscape(offered.next), "")
		if err != nil {
			return offeredCatalogue{}, err
		}
		for _, item := range page.recipes {
			if !seen[item.ID] {
				seen[item.ID] = true
				offered.recipes = append(offered.recipes, item)
			}
		}
		offered.next = page.next
		offered.etag = "" // The first page's tag says nothing about the others.
	}
	slices.SortStableFunc(offered.recipes, func(a, b offeredRecipe) int { return strings.Compare(b.UpdatedAt, a.UpdatedAt) })
	return offered, nil
}

func readCataloguePage(ctx context.Context, client *http.Client, address, etag string) (offeredCatalogue, error) {
	response, err := followGet(ctx, client, address, etag)
	if err != nil {
		return offeredCatalogue{}, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusNotModified && etag != "" {
		return offeredCatalogue{unchanged: true}, nil
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, maxCatalogueRead+1))
	if err != nil {
		return offeredCatalogue{}, err
	}
	if len(body) > maxCatalogueRead || !utf8.Valid(body) {
		return offeredCatalogue{}, errors.New("catalogue is too large or not text")
	}
	if response.StatusCode == http.StatusNotFound {
		// Only Cookbook's own answer counts as "no longer shared". A 404 page
		// from a half-configured server must not erase what was followed.
		var answer struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &answer) == nil && answer.Error == "not_found" {
			return offeredCatalogue{}, errNotOffered
		}
	}
	if response.StatusCode != http.StatusOK {
		return offeredCatalogue{}, fmt.Errorf("catalogue returned status %d", response.StatusCode)
	}
	offered, err := decodeCatalogue(body)
	offered.etag = response.Header.Get("ETag")
	if len(offered.etag) > 200 {
		offered.etag = ""
	}
	return offered, err
}

func decodeCatalogue(body []byte) (offeredCatalogue, error) {
	var list catalogue
	if err := json.Unmarshal(body, &list); err != nil {
		return offeredCatalogue{}, errors.New("catalogue is not readable")
	}
	// Any other JSON Feed lacks the list of cookbooks.
	if list.Version != catalogueVersion || list.Cookbook.Cookbooks == nil || len(list.Title) > 500 || len(list.Items) > catalogueMaxRecipes {
		return offeredCatalogue{}, errors.New("catalogue has an unsupported shape")
	}
	offered := offeredCatalogue{siteName: strings.TrimSpace(list.Title)}
	if list.NextURL != "" {
		// Only the place is taken from the address, so that a site can't send
		// this one somewhere else.
		next, err := url.Parse(list.NextURL)
		if err != nil || next.Query().Get("after") == "" {
			return offeredCatalogue{}, errors.New("catalogue names a next page that can't be read")
		}
		offered.next = next.Query().Get("after")
	}
	seenBooks := map[string]bool{}
	for _, book := range list.Cookbook.Cookbooks {
		book.Title = strings.TrimSpace(book.Title)
		if seenBooks[book.ID] || !followedIDPattern.MatchString(book.ID) || book.Title == "" || len(book.Title) > 200 || len(book.Description) > 5000 {
			continue
		}
		seenBooks[book.ID] = true
		offered.books = append(offered.books, book)
	}
	seenRecipes := map[string]bool{}
	for _, raw := range list.Items {
		// One recipe this version can't show must not block the others.
		item, ok := decodeOfferedRecipe(raw)
		if !ok || seenRecipes[item.ID] {
			continue
		}
		seenRecipes[item.ID] = true
		offered.recipes = append(offered.recipes, item)
	}
	return offered, nil
}

// decodeOfferedRecipe holds another site's recipe to the same limits as one
// written here.
func decodeOfferedRecipe(raw []byte) (offeredRecipe, bool) {
	var entry catalogueItem
	if json.Unmarshal(raw, &entry) != nil {
		return offeredRecipe{}, false
	}
	item, ok := readSchemaRecipe(entry.Cookbook.Recipe)
	item.ID, item.Version, item.Tags = entry.Cookbook.RecipeID, entry.Cookbook.Version, entry.Tags
	if !ok || !followedIDPattern.MatchString(item.ID) || len(item.CreatorName) > maxCreatorNameBytes || item.Version < 0 {
		return offeredRecipe{}, false
	}
	if entry.Image != "" {
		// Only whether there is a photo matters. Its address is worked out here.
		item.Image = "/api/recipes/" + item.ID + "/image"
	}
	input := recipeInput{Title: item.Title, Description: item.Description, Ingredients: item.Ingredients, Steps: item.Steps, Servings: item.Servings, PrepTime: item.PrepTime, CookTime: item.CookTime, Tags: item.Tags}
	if input.validate() != nil {
		return offeredRecipe{}, false
	}
	item.Title, item.Description, item.Tags = input.Title, input.Description, input.Tags
	if item.Ingredients == nil {
		item.Ingredients = []ingredient{}
	}
	if item.Steps == nil {
		item.Steps = []recipeStep{}
	}
	return offeredRecipe{publicRecipeDetail: item, bookIDs: entry.Cookbook.CookbookIDs}, true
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

// chosen returns the cookbooks and recipes to keep. A recipe's bookIDs are cut
// down to the cookbooks that were chosen.
func (c followChoices) chosen(offered offeredCatalogue) ([]catalogueBook, []offeredRecipe) {
	books, recipes := []catalogueBook{}, []offeredRecipe{}
	keptBooks := map[string]bool{}
	for _, book := range offered.books {
		if c.Everything || slices.Contains(c.CookbookIDs, book.ID) {
			keptBooks[book.ID] = true
			books = append(books, book)
		}
	}
	single := map[string]bool{}
	for _, id := range c.RecipeIDs {
		single[id] = true
	}
	for _, item := range offered.recipes {
		inBooks := []string{}
		for _, id := range item.bookIDs {
			if keptBooks[id] && !slices.Contains(inBooks, id) {
				inBooks = append(inBooks, id)
			}
		}
		if c.Everything || len(inBooks) > 0 || single[item.ID] {
			item.bookIDs = inBooks
			recipes = append(recipes, item)
		}
	}
	return books, recipes
}

func readFollowChoices(ctx context.Context, queryer contentQueryer, siteID string) (followChoices, error) {
	choices := followChoices{CookbookIDs: []string{}, RecipeIDs: []string{}}
	rows, err := queryer.QueryContext(ctx, `SELECT 'everything','' FROM followed_sites WHERE id=? AND everything=1 UNION ALL SELECT kind,item_id FROM followed_choices WHERE site_id=?`, siteID, siteID)
	if err != nil {
		return choices, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, id string
		if err := rows.Scan(&kind, &id); err != nil {
			return choices, err
		}
		switch kind {
		case "everything":
			choices.Everything = true
		case "cookbook":
			choices.CookbookIDs = append(choices.CookbookIDs, id)
		case "recipe":
			choices.RecipeIDs = append(choices.RecipeIDs, id)
		}
	}
	return choices, rows.Err()
}

type keptRecipe struct {
	item                 publicRecipeDetail
	firstSeen, changedAt int64
}

func readKeptRecipes(ctx context.Context, tx *sql.Tx, siteID string) (map[string]keptRecipe, error) {
	rows, err := tx.QueryContext(ctx, `SELECT recipe_id,recipe_json,first_seen_at,changed_at FROM followed_recipes WHERE site_id=?`, siteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	kept := map[string]keptRecipe{}
	for rows.Next() {
		var id, body string
		var recipe keptRecipe
		if err := rows.Scan(&id, &body, &recipe.firstSeen, &recipe.changedAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(body), &recipe.item); err != nil {
			return nil, err
		}
		kept[id] = recipe
	}
	return kept, rows.Err()
}

// saveCatalogue replaces the kept copy with what the other site now offers of
// the chosen things. A recipe that is no longer offered is deleted here too: its
// cook took it back. Recipes that weren't here before get the time arrivedAt,
// which is 0 when they came by choosing them, because that isn't news.
func saveCatalogue(ctx context.Context, tx *sql.Tx, siteID string, offered offeredCatalogue, now, arrivedAt int64) error {
	result, err := tx.ExecContext(ctx, `UPDATE followed_sites SET site_name=?,offered_recipe_count=?,state='ok',etag=?,last_checked_at=?,last_read_at=? WHERE id=?`,
		offered.siteName, len(offered.recipes), offered.etag, now, now, siteID)
	if err != nil {
		return err
	}
	if changed, err := result.RowsAffected(); err != nil || changed != 1 {
		return errors.Join(errFollowNotFound, err)
	}
	// The choices are read here, not before asking the other site, because they
	// may have been changed in between.
	choices, err := readFollowChoices(ctx, tx, siteID)
	if err != nil {
		return err
	}
	kept, err := readKeptRecipes(ctx, tx, siteID)
	if err != nil {
		return err
	}
	if err := clearFollowedCopy(ctx, tx, siteID); err != nil {
		return err
	}
	books, recipes := choices.chosen(offered)
	for position, book := range books {
		if _, err := tx.ExecContext(ctx, `INSERT INTO followed_cookbooks(site_id,cookbook_id,position,title,description) VALUES(?,?,?,?,?)`, siteID, book.ID, position, book.Title, book.Description); err != nil {
			return err
		}
	}
	for position, item := range recipes {
		firstSeen, changedAt := arrivedAt, arrivedAt
		if before, exists := kept[item.ID]; exists {
			firstSeen, changedAt = before.firstSeen, now
			if sameFollowedRecipe(before.item, item.publicRecipeDetail) {
				changedAt = before.changedAt
			}
		}
		body, bodyErr := json.Marshal(item.publicRecipeDetail)
		bookIDs, booksErr := json.Marshal(item.bookIDs)
		if err := errors.Join(bodyErr, booksErr); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO followed_recipes(site_id,recipe_id,position,recipe_json,cookbook_ids_json,first_seen_at,changed_at) VALUES(?,?,?,?,?,?,?)`, siteID, item.ID, position, string(body), string(bookIDs), firstSeen, changedAt); err != nil {
			return err
		}
	}
	return nil
}

func clearFollowedCopy(ctx context.Context, tx *sql.Tx, siteID string) error {
	_, recipesErr := tx.ExecContext(ctx, `DELETE FROM followed_recipes WHERE site_id=?`, siteID)
	_, booksErr := tx.ExecContext(ctx, `DELETE FROM followed_cookbooks WHERE site_id=?`, siteID)
	return errors.Join(recipesErr, booksErr)
}

// checkFollowedSite reads the other site before opening a transaction, because
// the database has a single connection.
func checkFollowedSite(ctx context.Context, db *sql.DB, client *http.Client, siteID string, now time.Time) error {
	var origin, etag string
	err := db.QueryRowContext(ctx, `SELECT origin,etag FROM followed_sites WHERE id=?`, siteID).Scan(&origin, &etag)
	if errors.Is(err, sql.ErrNoRows) {
		return errFollowNotFound
	}
	if err != nil {
		return err
	}
	offered, readErr := readOfferedCatalogue(ctx, client, origin, etag)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	switch {
	case errors.Is(readErr, errNotOffered):
		if err := clearFollowedCopy(ctx, tx, siteID); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE followed_sites SET state='withdrawn',etag='',offered_recipe_count=0,last_checked_at=? WHERE id=?`, now.Unix(), siteID)
	case readErr != nil:
		log.Printf("followed site %s could not be read: %v", siteID, readErr)
		_, err = tx.ExecContext(ctx, `UPDATE followed_sites SET state='unreachable',last_checked_at=? WHERE id=?`, now.Unix(), siteID)
	case offered.unchanged:
		_, err = tx.ExecContext(ctx, `UPDATE followed_sites SET state='ok',last_checked_at=?,last_read_at=? WHERE id=?`, now.Unix(), now.Unix(), siteID)
	default:
		err = saveCatalogue(ctx, tx, siteID, offered, now.Unix(), now.Unix())
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func checkDueFollowedSites(ctx context.Context, db *sql.DB, client *http.Client, now time.Time) error {
	rows, err := db.QueryContext(ctx, `SELECT id FROM followed_sites WHERE last_checked_at<=? ORDER BY last_checked_at,id`, now.Add(-followCheckInterval).Unix())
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
		if err := checkFollowedSite(ctx, db, client, id, now); err != nil && !errors.Is(err, errFollowNotFound) {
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
			if err := checkDueFollowedSites(ctx, db, client, time.Now()); err != nil && ctx.Err() == nil {
				log.Printf("check of followed sites failed: %v", err)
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

// followedSites and the handlers below serve /api/following. Everyone signed in
// can read what the site follows. Only the people who manage the site's settings
// choose what that is.
func (h apiHandler) followedSites(w http.ResponseWriter, r *http.Request) {
	canManage, err := canManageInstanceSettings(r.Context(), h.db, authenticatedUser(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	sites, err := listFollowedSites(r.Context(), h.db, time.Now())
	writeFollowResult(w, http.StatusOK, map[string]any{"can_manage": canManage, "sites": sites}, err)
}

func (h apiHandler) followedSite(w http.ResponseWriter, r *http.Request) {
	site, err := readFollowedSite(r.Context(), h.db, r.PathValue("id"), time.Now())
	writeFollowResult(w, http.StatusOK, site, err)
}

func (h apiHandler) followedRecipe(w http.ResponseWriter, r *http.Request) {
	item, _, err := readFollowedRecipe(r.Context(), h.db, r.PathValue("id"), r.PathValue("recipe_id"))
	writeFollowResult(w, http.StatusOK, item, err)
}

func (h apiHandler) unfollowSite(w http.ResponseWriter, r *http.Request) {
	if !h.requireInstanceManager(w, r) {
		return
	}
	result, err := h.db.ExecContext(r.Context(), `DELETE FROM followed_sites WHERE id=?`, r.PathValue("id"))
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

func (h apiHandler) checkFollowedSiteNow(w http.ResponseWriter, r *http.Request) {
	if !h.requireInstanceManager(w, r) {
		return
	}
	id := r.PathValue("id")
	if err := checkFollowedSite(r.Context(), h.db, h.followClient, id, time.Now()); err != nil {
		writeFollowResult(w, 0, nil, err)
		return
	}
	site, err := readFollowedSite(r.Context(), h.db, id, time.Now())
	writeFollowResult(w, http.StatusOK, site, err)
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
	case errors.Is(err, errFollowAddress):
		writeError(w, http.StatusBadRequest, "invalid_site_address")
	case errors.Is(err, errFollowOwnSite):
		writeError(w, http.StatusBadRequest, "own_site")
	case errors.Is(err, errNotOffered):
		writeError(w, http.StatusUnprocessableEntity, "not_offered")
	case errors.Is(err, errSiteUnreadable):
		log.Printf("site could not be followed: %v", err)
		writeError(w, http.StatusUnprocessableEntity, "site_unreadable")
	case errors.Is(err, errTooManyFollowed):
		writeError(w, http.StatusConflict, "too_many_followed")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "storage_error")
	default:
		writeJSON(w, status, value)
	}
}

// siteOffer is another site's catalogue as the choosing screen shows it.
type siteOffer struct {
	SiteName string `json:"site_name"`
	SiteHost string `json:"site_host"`
	// FollowID is empty while this site follows nothing there.
	FollowID  string               `json:"follow_id"`
	Choices   followChoices        `json:"choices"`
	Cookbooks []catalogueBook      `json:"cookbooks"`
	Recipes   []offerRecipeSummary `json:"recipes"`
}

type offerRecipeSummary struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	CreatorName string   `json:"creator_name"`
	PrepTime    int      `json:"prep_time_minutes"`
	CookTime    int      `json:"cook_time_minutes"`
	CookbookIDs []string `json:"cookbook_ids"`
}

// askSite reads the catalogue of the site at an address that someone typed.
func (h apiHandler) askSite(r *http.Request, address string) (string, followChoices, offeredCatalogue, error) {
	origin, meant, err := parseFollowAddress(address)
	if err != nil {
		return "", meant, offeredCatalogue{}, err
	}
	if origin == "https://"+strings.ToLower(r.Host) {
		return "", meant, offeredCatalogue{}, errFollowOwnSite
	}
	offered, err := readOfferedCatalogue(r.Context(), h.followClient, origin, "")
	if err != nil && !errors.Is(err, errNotOffered) {
		err = errors.Join(errSiteUnreadable, err)
	}
	return origin, meant, offered, err
}

// lookAtSite shows what another site shares, with what is followed already
// ticked, and the cookbook or recipe whose address was given ticked too.
func (h apiHandler) lookAtSite(w http.ResponseWriter, r *http.Request) {
	if !h.requireInstanceManager(w, r) {
		return
	}
	var input struct {
		Address string `json:"address"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	origin, meant, offered, err := h.askSite(r, input.Address)
	if err != nil {
		writeFollowResult(w, 0, nil, err)
		return
	}
	offer := siteOffer{
		SiteName: offered.siteName, SiteHost: strings.TrimPrefix(origin, "https://"),
		Cookbooks: append([]catalogueBook{}, offered.books...), Recipes: []offerRecipeSummary{},
	}
	if err := h.db.QueryRowContext(r.Context(), `SELECT id FROM followed_sites WHERE origin=?`, origin).Scan(&offer.FollowID); err != nil && !errors.Is(err, sql.ErrNoRows) {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	offer.Choices, err = readFollowChoices(r.Context(), h.db, offer.FollowID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	for _, book := range offered.books {
		if slices.Contains(meant.CookbookIDs, book.ID) && !slices.Contains(offer.Choices.CookbookIDs, book.ID) {
			offer.Choices.CookbookIDs = append(offer.Choices.CookbookIDs, book.ID)
		}
	}
	for _, item := range offered.recipes {
		if slices.Contains(meant.RecipeIDs, item.ID) && !slices.Contains(offer.Choices.RecipeIDs, item.ID) {
			offer.Choices.RecipeIDs = append(offer.Choices.RecipeIDs, item.ID)
		}
		offer.Recipes = append(offer.Recipes, offerRecipeSummary{ID: item.ID, Title: item.Title, CreatorName: item.CreatorName, PrepTime: item.PrepTime, CookTime: item.CookTime, CookbookIDs: append([]string{}, item.bookIDs...)})
	}
	writeJSON(w, http.StatusOK, offer)
}

// chooseFollowed starts following a site, or changes what is followed there.
func (h apiHandler) chooseFollowed(w http.ResponseWriter, r *http.Request) {
	if !h.requireInstanceManager(w, r) {
		return
	}
	var input struct {
		Address string `json:"address"`
		followChoices
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	choices := input.followChoices
	if !choices.valid() {
		writeError(w, http.StatusBadRequest, "nothing_chosen")
		return
	}
	origin, _, offered, err := h.askSite(r, input.Address)
	if err != nil {
		writeFollowResult(w, 0, nil, err)
		return
	}
	now := time.Now()
	id, err := saveFollowChoices(r.Context(), h.db, origin, choices, offered, now)
	if err != nil {
		writeFollowResult(w, 0, nil, err)
		return
	}
	site, err := readFollowedSite(r.Context(), h.db, id, now)
	writeFollowResult(w, http.StatusOK, site, err)
}

func (c followChoices) valid() bool {
	ids := slices.Concat(c.CookbookIDs, c.RecipeIDs)
	if len(ids) > maxFollowChoices || (len(ids) == 0 && !c.Everything) {
		return false
	}
	return !slices.ContainsFunc(ids, func(id string) bool { return !followedIDPattern.MatchString(id) })
}

func saveFollowChoices(ctx context.Context, db *sql.DB, origin string, choices followChoices, offered offeredCatalogue, now time.Time) (string, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var id string
	if err := tx.QueryRowContext(ctx, `INSERT INTO followed_sites(id,origin,site_name,everything,offered_recipe_count,state,etag,last_checked_at,last_read_at) VALUES(?,?,'',?,0,'ok','',0,0)
		ON CONFLICT(origin) DO UPDATE SET everything=excluded.everything RETURNING id`, newID(), origin, choices.Everything).Scan(&id); err != nil {
		return "", err
	}
	var total int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM followed_sites`).Scan(&total); err != nil {
		return "", err
	}
	if total > maxFollowedSites {
		return "", errTooManyFollowed
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM followed_choices WHERE site_id=?`, id); err != nil {
		return "", err
	}
	if !choices.Everything {
		for kind, ids := range map[string][]string{"cookbook": choices.CookbookIDs, "recipe": choices.RecipeIDs} {
			for _, itemID := range ids {
				if _, err := tx.ExecContext(ctx, `INSERT INTO followed_choices(site_id,kind,item_id) VALUES(?,?,?) ON CONFLICT DO NOTHING`, id, kind, itemID); err != nil {
					return "", err
				}
			}
		}
	}
	if err := saveCatalogue(ctx, tx, id, offered, now.Unix(), 0); err != nil {
		return "", err
	}
	return id, tx.Commit()
}

// followedNews says whether a recipe is new or changed in the last two weeks.
const followedNews = `CASE WHEN p.first_seen_at>? THEN 'new' WHEN p.changed_at>? THEN 'changed' ELSE '' END`

func listFollowedSites(ctx context.Context, db *sql.DB, now time.Time) ([]*followedSite, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return queryFollowedSites(ctx, tx, "", now)
}

func readFollowedSite(ctx context.Context, db *sql.DB, id string, now time.Time) (*followedSite, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	sites, err := queryFollowedSites(ctx, tx, id, now)
	if err != nil {
		return nil, err
	}
	if len(sites) == 0 {
		return nil, errFollowNotFound
	}
	return sites[0], addFollowedRecipes(ctx, tx, sites[0], now)
}

// queryFollowedSites reads one site, or all of them when id is empty, with
// their cookbooks and counts.
func queryFollowedSites(ctx context.Context, tx *sql.Tx, id string, now time.Time) ([]*followedSite, error) {
	sites, byID := []*followedSite{}, map[string]*followedSite{}
	rows, err := tx.QueryContext(ctx, `SELECT id,origin,site_name,state,everything,offered_recipe_count,last_read_at FROM followed_sites WHERE ?='' OR id=? ORDER BY lower(site_name),origin`, id, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		site := &followedSite{Cookbooks: []followedBook{}}
		var origin string
		var lastRead int64
		if err := rows.Scan(&site.ID, &origin, &site.SiteName, &site.State, &site.Everything, &site.OfferedRecipeCount, &lastRead); err != nil {
			return nil, err
		}
		site.SiteHost = strings.TrimPrefix(origin, "https://")
		site.LastReadAt = time.Unix(lastRead, 0).UTC().Format(time.RFC3339)
		sites, byID[site.ID] = append(sites, site), site
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	books, err := tx.QueryContext(ctx, `SELECT site_id,cookbook_id,title,description FROM followed_cookbooks WHERE ?='' OR site_id=? ORDER BY site_id,position`, id, id)
	if err != nil {
		return nil, err
	}
	defer books.Close()
	for books.Next() {
		var siteID string
		var book followedBook
		if err := books.Scan(&siteID, &book.ID, &book.Title, &book.Description); err != nil {
			return nil, err
		}
		byID[siteID].Cookbooks = append(byID[siteID].Cookbooks, book)
	}
	if err := books.Err(); err != nil {
		return nil, err
	}

	newsSince := now.Add(-followNewsWindow).Unix()
	recipes, err := tx.QueryContext(ctx, `SELECT p.site_id,p.cookbook_ids_json,`+followedNews+` FROM followed_recipes p WHERE ?='' OR p.site_id=?`, newsSince, newsSince, id, id)
	if err != nil {
		return nil, err
	}
	defer recipes.Close()
	for recipes.Next() {
		var siteID, encoded, news string
		var bookIDs []string
		if err := recipes.Scan(&siteID, &encoded, &news); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(encoded), &bookIDs); err != nil {
			return nil, err
		}
		site := byID[siteID]
		site.add(news)
		if len(bookIDs) == 0 {
			site.Others.add(news)
		}
		for index := range site.Cookbooks {
			if slices.Contains(bookIDs, site.Cookbooks[index].ID) {
				site.Cookbooks[index].add(news)
			}
		}
	}
	return sites, recipes.Err()
}

func addFollowedRecipes(ctx context.Context, tx *sql.Tx, site *followedSite, now time.Time) error {
	newsSince := now.Add(-followNewsWindow).Unix()
	rows, err := tx.QueryContext(ctx, `SELECT p.recipe_json,p.cookbook_ids_json,`+followedNews+` FROM followed_recipes p WHERE p.site_id=? ORDER BY p.position`, newsSince, newsSince, site.ID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var body, bookIDs, news string
		var kept publicRecipeDetail
		if err := rows.Scan(&body, &bookIDs, &news); err != nil {
			return err
		}
		summary := followedRecipeSummary{News: news}
		if err := errors.Join(json.Unmarshal([]byte(body), &kept), json.Unmarshal([]byte(bookIDs), &summary.CookbookIDs)); err != nil {
			return err
		}
		summary.ID, summary.Title, summary.CreatorName = kept.ID, kept.Title, kept.CreatorName
		summary.PrepTime, summary.CookTime, summary.StepCount = kept.PrepTime, kept.CookTime, len(kept.Steps)
		summary.Image = followedImagePath(site.ID, kept)
		site.Recipes = append(site.Recipes, summary)
	}
	return rows.Err()
}

// followedImagePath points the browser at this site, which fetches the photo.
// The page's security policy doesn't allow pictures from other sites, and this
// way the other site never sees who is looking.
func followedImagePath(siteID string, item publicRecipeDetail) string {
	if item.Image == "" {
		return ""
	}
	return fmt.Sprintf("/api/following/%s/recipes/%s/image?v=%d", siteID, item.ID, item.Version)
}

func readFollowedRecipe(ctx context.Context, db *sql.DB, siteID, recipeID string) (publicRecipeDetail, string, error) {
	var item publicRecipeDetail
	var body, origin string
	err := db.QueryRowContext(ctx, `SELECT p.recipe_json,f.origin FROM followed_recipes p JOIN followed_sites f ON f.id=p.site_id WHERE p.site_id=? AND p.recipe_id=?`, siteID, recipeID).Scan(&body, &origin)
	if errors.Is(err, sql.ErrNoRows) {
		return item, "", errFollowNotFound
	}
	if err != nil {
		return item, "", err
	}
	if err := json.Unmarshal([]byte(body), &item); err != nil {
		return item, "", err
	}
	item.Image = followedImagePath(siteID, item)
	return item, origin, nil
}

// copyFollowedRecipe gives the reader their own editable recipe. It keeps the
// cook's name and a link to the original, and stays when the site unfollows.
func (h apiHandler) copyFollowedRecipe(w http.ResponseWriter, r *http.Request) {
	siteID, recipeID := r.PathValue("id"), r.PathValue("recipe_id")
	item, origin, err := readFollowedRecipe(r.Context(), h.db, siteID, recipeID)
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
		SourceRecipeID: recipePageURL(origin, recipeID),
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
	siteID, recipeID := r.PathValue("id"), r.PathValue("recipe_id")
	item, origin, err := readFollowedRecipe(r.Context(), h.db, siteID, recipeID)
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
