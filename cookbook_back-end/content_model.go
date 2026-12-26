package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type recipePolicyQueryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// RecipePublicReadFacts is the intersection of instance, recipe and local
// publication state needed by anonymous projections. It is deliberately
// queryable through both *sql.DB and *sql.Tx for read/use-case composition.
type RecipePublicReadFacts struct {
	InstancePublic   bool
	Visibility       visibility
	Deleted          bool
	PolicyExists     bool
	PublicationState RecipePublicationState
}

func (facts RecipePublicReadFacts) AnonymousEligible() bool {
	return facts.InstancePublic && facts.Visibility == visibilityPublic && !facts.Deleted &&
		facts.PolicyExists && facts.PublicationState == RecipePublicationPublished
}

func readRecipePublicReadFacts(ctx context.Context, queryer recipePolicyQueryer, recipeID string) (RecipePublicReadFacts, error) {
	var facts RecipePublicReadFacts
	var instancePublic, deleted int
	var publicationState sql.NullString
	err := queryer.QueryRowContext(ctx, `SELECT s.public_instance,r.visibility,r.deleted_at IS NOT NULL,p.publication_state
		FROM recipes r JOIN instance_settings s ON s.id=1
		LEFT JOIN recipe_publication_policy p ON p.recipe_id=r.id WHERE r.id=?`, recipeID).
		Scan(&instancePublic, &facts.Visibility, &deleted, &publicationState)
	if err != nil {
		return RecipePublicReadFacts{}, err
	}
	facts.InstancePublic = instancePublic == 1
	facts.Deleted = deleted == 1
	facts.PolicyExists = publicationState.Valid
	if publicationState.Valid {
		facts.PublicationState = RecipePublicationState(publicationState.String)
	}
	return facts, nil
}

type RecipePublicationState string

const (
	RecipePublicationUnpublished RecipePublicationState = "unpublished"
	RecipePublicationPublished   RecipePublicationState = "published"
	RecipePublicationWithdrawn   RecipePublicationState = "withdrawn"
)

type RecipePublicationPolicy struct {
	RecipeID         string
	PublicationState RecipePublicationState
	UpdatedBy        sql.NullString
	UpdatedAt        string
	PublishedAt      sql.NullString
}

func defaultRecipePublicationPolicy(recipeID string) RecipePublicationPolicy {
	return RecipePublicationPolicy{
		RecipeID:         recipeID,
		PublicationState: RecipePublicationUnpublished,
	}
}

func validateRecipePublicationPolicy(policy RecipePublicationPolicy) error {
	if policy.RecipeID == "" {
		return errors.New("recipe publication policy requires a recipe ID")
	}
	switch policy.PublicationState {
	case RecipePublicationUnpublished, RecipePublicationPublished, RecipePublicationWithdrawn:
	default:
		return fmt.Errorf("invalid recipe publication state %q", policy.PublicationState)
	}
	return nil
}

// insertDefaultRecipePublicationPolicy writes the safe policy alongside the
// newly created recipe in the caller's existing transaction.
func insertDefaultRecipePublicationPolicy(ctx context.Context, tx *sql.Tx, recipeID string) error {
	policy := defaultRecipePublicationPolicy(recipeID)
	if err := validateRecipePublicationPolicy(policy); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO recipe_publication_policy
		(recipe_id,publication_state,updated_by,updated_at,published_at)
		VALUES(?,?,?,?,?)`, policy.RecipeID, policy.PublicationState, nil, timestamp(), nil)
	if err != nil {
		return fmt.Errorf("insert default recipe publication policy: %w", err)
	}
	return nil
}
