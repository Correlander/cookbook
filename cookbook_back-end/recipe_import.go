package main

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Copying a recipe from a website reads the page once and fills in the recipe
// form. Nothing is saved here: the person checks the form and saves it like any
// other recipe. recipe_page_read.go turns the page into a recipe.
const (
	importTimeout         = 15 * time.Second
	importMaxRedirects    = 5
	importMaxPageBytes    = 4 << 20
	importMaxHeaderBytes  = 64 << 10
	importsPerMinute      = 10
	importsAtOnce         = 8
	importsAtOnceByPerson = 2
)

var (
	errImportAddress    = errors.New("not the address of a public HTTPS page")
	errImportRefused    = errors.New("the website refused to show the page")
	errImportNoPage     = errors.New("the website has no page at this address")
	errImportTooLarge   = errors.New("the page is too large")
	errImportUnreadable = errors.New("the page could not be read")
	errImportNoRecipe   = errors.New("the page describes no recipe")
)

type recipeImport struct {
	// SourceAddress is where the page was found in the end, after redirects.
	SourceAddress string           `json:"source_address"`
	Recipes       []importedRecipe `json:"recipes"`
}

// buildImportClient follows redirects, which websites use all the time, but
// holds every new address to the same rules as the one that was typed in.
func buildImportClient() *http.Client {
	client := buildOutboundClient(nil)
	client.Timeout = importTimeout
	if transport, ok := client.Transport.(*http.Transport); ok {
		transport.MaxResponseHeaderBytes = importMaxHeaderBytes
		transport.MaxConnsPerHost = importsAtOnce
	}
	client.CheckRedirect = func(next *http.Request, before []*http.Request) error {
		if len(before) > importMaxRedirects {
			return errors.New("too many redirects")
		}
		next.Header.Del("Referer")
		return checkPageAddress(next.URL)
	}
	return client
}

func checkPageAddress(address *url.URL) error {
	if address.User != nil || address.Opaque != "" {
		return errImportAddress
	}
	if _, err := canonicalSiteOrigin(address.Scheme + "://" + address.Host); err != nil {
		return errors.Join(errImportAddress, err)
	}
	return nil
}

// parsePageAddress accepts what people copy from a browser or type by hand. An
// http address is tried over HTTPS, never as it is.
func parsePageAddress(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	address, err := url.Parse(raw)
	if err != nil {
		return "", errImportAddress
	}
	if address.Scheme == "http" {
		address.Scheme = "https"
	}
	if err := checkPageAddress(address); err != nil {
		return "", err
	}
	return pageAddress(address)
}

func pageAddress(address *url.URL) (string, error) {
	kept := *address
	kept.Fragment, kept.RawFragment = "", ""
	if written := kept.String(); len(written) <= maxSourceRecipeBytes {
		return written, nil
	}
	return "", errImportAddress
}

func fetchRecipePage(ctx context.Context, client *http.Client, address string) (recipeImport, error) {
	response, err := followGet(ctx, client, address, "")
	if err != nil {
		if errors.Is(err, errImportAddress) {
			// The page exists, but it sends people somewhere this server won't go.
			return recipeImport{}, errImportUnreadable
		}
		return recipeImport{}, errors.Join(errImportUnreadable, err)
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusGone:
		return recipeImport{}, errImportNoPage
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusTooManyRequests, http.StatusUnavailableForLegalReasons:
		return recipeImport{}, errImportRefused
	default:
		return recipeImport{}, errImportUnreadable
	}
	// The transport has already unpacked a compressed page, so this limits what
	// it unpacks to.
	page, err := io.ReadAll(io.LimitReader(response.Body, importMaxPageBytes+1))
	if err != nil {
		return recipeImport{}, errors.Join(errImportUnreadable, err)
	}
	if len(page) > importMaxPageBytes {
		return recipeImport{}, errImportTooLarge
	}
	found := recipeImport{Recipes: readRecipePage(page)}
	if len(found.Recipes) == 0 {
		return recipeImport{}, errImportNoRecipe
	}
	found.SourceAddress, err = pageAddress(response.Request.URL)
	if err != nil {
		// A redirect made the address too long to keep. The one that was typed
		// in leads to the same page.
		found.SourceAddress = address
	}
	return found, nil
}

// importTurns limits how many pages are read at the same time, so that slow
// websites can't tie up the server.
type importTurns struct {
	mu       sync.Mutex
	all      int
	byPerson map[string]int
}

func (t *importTurns) take(person string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.all >= importsAtOnce || t.byPerson[person] >= importsAtOnceByPerson {
		return false
	}
	if t.byPerson == nil {
		t.byPerson = map[string]int{}
	}
	t.all++
	t.byPerson[person]++
	return true
}

func (t *importTurns) giveBack(person string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.all--
	if t.byPerson[person]--; t.byPerson[person] == 0 {
		delete(t.byPerson, person)
	}
}

func (h apiHandler) importRecipe(w http.ResponseWriter, r *http.Request) {
	userID := authenticatedUser(r)
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var input struct {
		Address string `json:"address"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	address, err := parsePageAddress(input.Address)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_page_address")
		return
	}
	allowed, err := allowAuthSubjectContext(r.Context(), h.db, "recipe-import", userID, importsPerMinute, time.Minute)
	if writeAuthRateLimitError(w, err) {
		return
	}
	if !allowed || !h.importTurns.take(userID) {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "rate_limited")
		return
	}
	defer h.importTurns.giveBack(userID)
	found, err := fetchRecipePage(r.Context(), h.importClient, address)
	switch {
	case err == nil:
		// Nothing changed, so there is nothing to put in the audit log.
		markTransactionalAuditSuccess(r)
		w.Header().Set("Cache-Control", "private, no-store")
		writeJSON(w, http.StatusOK, found)
	case errors.Is(err, errImportNoRecipe):
		writeError(w, http.StatusUnprocessableEntity, "no_recipe_found")
	case errors.Is(err, errImportRefused):
		writeError(w, http.StatusUnprocessableEntity, "page_refused")
	case errors.Is(err, errImportNoPage):
		writeError(w, http.StatusUnprocessableEntity, "page_not_found")
	case errors.Is(err, errImportTooLarge):
		writeError(w, http.StatusUnprocessableEntity, "page_too_large")
	default:
		log.Printf("recipe page could not be read: %v", err)
		writeError(w, http.StatusUnprocessableEntity, "page_unreadable")
	}
}
