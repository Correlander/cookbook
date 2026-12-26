package main

import (
	"context"
	"database/sql"
	"testing"
)

func TestDefaultRecipePublicationPolicyIsPrivateAndConstrained(t *testing.T) {
	policy := defaultRecipePublicationPolicy("recipe")
	if policy.RecipeID != "recipe" || policy.PublicationState != RecipePublicationUnpublished || policy.UpdatedBy.Valid || policy.PublishedAt.Valid {
		t.Fatalf("default recipe publication policy = %#v", policy)
	}
	if err := validateRecipePublicationPolicy(policy); err != nil {
		t.Fatalf("default policy is invalid: %v", err)
	}

	for _, invalid := range []RecipePublicationPolicy{
		{PublicationState: RecipePublicationUnpublished},
		{RecipeID: "recipe", PublicationState: "scheduled"},
	} {
		if err := validateRecipePublicationPolicy(invalid); err == nil {
			t.Errorf("accepted invalid policy %#v", invalid)
		}
	}
}

func TestDefaultRecipePublicationPolicyPersistsInCallerTransaction(t *testing.T) {
	db := testDatabase(t)
	if _, err := db.Exec(`INSERT INTO users(id,email,display_name,created_at) VALUES('owner','owner@example.test','Owner','created');
INSERT INTO recipes(id,owner_id,creator_name,title,created_at,updated_at) VALUES('recipe','owner','Owner','Dish','created','updated')`); err != nil {
		t.Fatal(err)
	}
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := insertDefaultRecipePublicationPolicy(context.Background(), tx, "recipe"); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var state string
	var updatedBy, publishedAt sql.NullString
	if err := db.QueryRow(`SELECT publication_state,updated_by,published_at FROM recipe_publication_policy WHERE recipe_id='recipe'`).Scan(&state, &updatedBy, &publishedAt); err != nil {
		t.Fatal(err)
	}
	if state != string(RecipePublicationUnpublished) || updatedBy.Valid || publishedAt.Valid {
		t.Fatalf("persisted default policy state=%q updated_by=%v published_at=%v", state, updatedBy, publishedAt)
	}
	if _, err := db.Exec(`DELETE FROM recipe_publication_policy WHERE recipe_id='recipe'`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO recipe_publication_policy(recipe_id,publication_state,updated_at) VALUES('missing','unpublished','now')`); err == nil {
		t.Fatal("policy FK accepted a missing recipe")
	}
	if _, err := db.Exec(`INSERT INTO recipe_publication_policy(recipe_id,publication_state,updated_at) VALUES('recipe','scheduled','now')`); err == nil {
		t.Fatal("policy CHECK accepted an unknown publication state")
	}

}
