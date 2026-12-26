package main

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
)

type LibraryRecipeCookbookContext struct {
	ID             string `json:"id"`
	MembershipRole string `json:"membership_role,omitempty"`
}

type LibraryRecipeItem struct {
	Availability     string                         `json:"availability"`
	BookmarkID       string                         `json:"bookmark_id,omitempty"`
	Relationships    []string                       `json:"relationships"`
	MembershipRole   string                         `json:"membership_role,omitempty"`
	InOwnedCookbook  bool                           `json:"in_owned_cookbook,omitempty"`
	CookbookContexts []LibraryRecipeCookbookContext `json:"cookbook_contexts,omitempty"`
	Recipe           *recipe                        `json:"recipe,omitempty"`
	CreatedAt        string                         `json:"created_at,omitempty"`
	localRecipeID    string
}

type LibraryRecipePage struct {
	Items  []LibraryRecipeItem `json:"items"`
	Total  int                 `json:"total"`
	Limit  int                 `json:"limit"`
	Offset int                 `json:"offset"`
}

func libraryRecipeEntriesQuery(actorID, instanceID, query string) (string, []any) {
	sqlQuery := `WITH candidate AS (
		SELECT r.id,r.updated_at,
			EXISTS(SELECT 1 FROM cookbook_memberships m JOIN cookbook_recipes cr ON cr.cookbook_id=m.cookbook_id WHERE cr.recipe_id=r.id AND m.user_id=?) AS is_shared,
			COALESCE((SELECT m.role FROM cookbook_memberships m JOIN cookbook_recipes cr ON cr.cookbook_id=m.cookbook_id WHERE cr.recipe_id=r.id AND m.user_id=? ORDER BY CASE m.role WHEN 'editor' THEN 0 ELSE 1 END,m.cookbook_id LIMIT 1),'') AS member_role,
			EXISTS(SELECT 1 FROM cookbook_recipes cr JOIN cookbooks c ON c.id=cr.cookbook_id WHERE cr.recipe_id=r.id AND c.owner_id=?) AS in_owned_cookbook,
			(r.owner_id=?) AS is_owned,
			(SELECT b.id FROM recipe_bookmarks b WHERE b.user_id=? AND b.local_instance_id=? AND b.local_recipe_id=r.id) AS bookmark_id
		FROM recipes r JOIN instance_settings s ON s.id=1
		WHERE r.deleted_at IS NULL AND (r.owner_id=? OR EXISTS(SELECT 1 FROM cookbook_memberships m JOIN cookbook_recipes cr ON cr.cookbook_id=m.cookbook_id WHERE cr.recipe_id=r.id AND m.user_id=?) OR EXISTS(SELECT 1 FROM cookbook_recipes cr JOIN cookbooks c ON c.id=cr.cookbook_id WHERE cr.recipe_id=r.id AND c.owner_id=?) OR EXISTS(SELECT 1 FROM recipe_bookmarks b WHERE b.user_id=? AND b.local_instance_id=? AND b.local_recipe_id=r.id)) AND ` + recipeActorReadPredicate + `
			AND ` + recipeSearchPredicate + `
	), entries AS (
		SELECT 'local:'||c.id AS entry_key,c.id AS local_recipe_id,COALESCE(c.bookmark_id,'') AS bookmark_id,'available' AS availability,c.updated_at AS sort_at,'' AS created_at,c.is_shared,c.member_role,c.in_owned_cookbook,(c.bookmark_id IS NOT NULL) AS is_saved,c.is_owned FROM candidate c
		UNION ALL
		SELECT 'bookmark:'||b.id,'',b.id,'unavailable',b.created_at,b.created_at,0,'',0,1,0
		FROM recipe_bookmarks b WHERE b.user_id=? AND ?='' AND (b.local_instance_id<>? OR NOT EXISTS(SELECT 1 FROM candidate c WHERE c.id=b.local_recipe_id AND b.local_instance_id=?))
	)`
	args := []any{actorID, actorID, actorID, actorID, actorID, instanceID, actorID, actorID, actorID, actorID, instanceID, actorID, actorID, query, query,
		actorID, query, instanceID, instanceID}
	return sqlQuery, args
}

func scanLibraryRecipeItem(rows *sql.Rows) (LibraryRecipeItem, error) {
	item := LibraryRecipeItem{Relationships: []string{}}
	var shared, inOwned, saved, owned bool
	if err := rows.Scan(&item.localRecipeID, &item.BookmarkID, &item.Availability, &item.CreatedAt, &shared, &item.MembershipRole, &inOwned, &saved, &owned); err != nil {
		return LibraryRecipeItem{}, err
	}
	item.InOwnedCookbook = inOwned
	for _, relationship := range []struct {
		name  string
		holds bool
	}{{"owned", owned}, {"shared", shared}, {"in_owned_cookbook", inOwned}, {"saved", saved}} {
		if relationship.holds {
			item.Relationships = append(item.Relationships, relationship.name)
		}
	}
	return item, nil
}

func (h apiHandler) libraryRecipes(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	actorID := authenticatedUser(r)
	if actorID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if len(query) > 200 {
		writeError(w, http.StatusBadRequest, "invalid_query")
		return
	}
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
	page, err := libraryRecipePage(r.Context(), tx, actorID, instanceID, query, limit, offset)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	if err := tx.Commit(); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func libraryRecipePage(ctx context.Context, tx *sql.Tx, actorID, instanceID, query string, limit, offset int) (LibraryRecipePage, error) {
	base, args := libraryRecipeEntriesQuery(actorID, instanceID, query)
	page := LibraryRecipePage{Items: make([]LibraryRecipeItem, 0, limit), Limit: limit, Offset: offset}
	if err := tx.QueryRowContext(ctx, base+` SELECT COUNT(*) FROM entries`, args...).Scan(&page.Total); err != nil {
		return LibraryRecipePage{}, err
	}
	rows, err := tx.QueryContext(ctx, base+` SELECT local_recipe_id,bookmark_id,availability,created_at,is_shared,member_role,in_owned_cookbook,is_saved,is_owned FROM entries ORDER BY sort_at DESC,entry_key LIMIT ? OFFSET ?`, append(args, limit, offset)...)
	if err != nil {
		return LibraryRecipePage{}, err
	}
	defer rows.Close()
	recipeIDs := make([]string, 0, limit)
	for rows.Next() {
		item, err := scanLibraryRecipeItem(rows)
		if err != nil {
			return LibraryRecipePage{}, err
		}
		page.Items = append(page.Items, item)
		if item.localRecipeID != "" {
			recipeIDs = append(recipeIDs, item.localRecipeID)
		}
	}
	if err := rows.Err(); err != nil {
		return LibraryRecipePage{}, err
	}
	// The transaction has one connection, so finish this read before the next.
	if err := rows.Close(); err != nil {
		return LibraryRecipePage{}, err
	}
	recipes, cookbookContexts, err := readRecipeDetails(ctx, tx, ContentActor{AccountID: actorID}, recipeIDs)
	if err != nil {
		return LibraryRecipePage{}, err
	}
	for index := range page.Items {
		item := &page.Items[index]
		if item.localRecipeID == "" {
			continue
		}
		found, ok := recipes[item.localRecipeID]
		if !ok {
			return LibraryRecipePage{}, errors.New("a listed recipe could not be read")
		}
		item.Recipe = &found
		item.CookbookContexts = cookbookContexts[item.localRecipeID]
	}
	return page, nil
}
