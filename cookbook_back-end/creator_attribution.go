package main

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

type creatorAttributionInput struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

// recipeCreateRequest keeps creator attribution create-only. Update and
// revision-restore payloads cannot mutate these identity/provenance facts.
type recipeCreateRequest struct {
	recipeCreateInput
	CreatorAttribution *creatorAttributionInput `json:"creator_attribution,omitempty"`
}

type portableAttribution struct {
	TargetKind       string `json:"target_kind"`
	TargetID         string `json:"target_id"`
	SourceInstanceID string `json:"source_instance_id"`
	CreatorID        string `json:"creator_id"`
	NameClaim        string `json:"name_claim,omitempty"`
	Role             string `json:"role"`
	Provenance       string `json:"provenance"`
}

func validateCreatorAttributionInput(input *creatorAttributionInput) error {
	if input == nil {
		return nil
	}
	switch input.Kind {
	case "local_profile", "unknown":
		if input.Name != "" {
			return errors.New("name is only valid for a name claim")
		}
	case "name_claim":
		name := strings.TrimSpace(input.Name)
		if !utf8.ValidString(name) || strings.ContainsRune(name, '\x00') || utf8.RuneCountInString(name) < 1 || utf8.RuneCountInString(name) > 80 || len(name) > 320 {
			return errors.New("invalid creator name claim")
		}
		input.Name = name
	default:
		return errors.New("invalid creator attribution kind")
	}
	return nil
}

func insertLocalAttribution(ctx context.Context, tx *sql.Tx, targetKind, targetID, creatorID, roleValue, provenance string) error {
	if targetKind != "recipe" && targetKind != "cookbook" && targetKind != "course" && targetKind != "menu" {
		return errors.New("invalid attribution target")
	}
	var recipeID, cookbookID, courseID, menuID any
	if targetKind == "recipe" {
		recipeID = targetID
	} else if targetKind == "cookbook" {
		cookbookID = targetID
	} else {
		switch targetKind {
		case "course":
			courseID = targetID
		case "menu":
			menuID = targetID
		default:
			return errors.New("invalid attribution target")
		}
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO content_attributions(id,recipe_id,cookbook_id,course_id,menu_id,subject_kind,creator_id,role,provenance,created_at)
		VALUES(?,?,?,?,?,'local',?,?,?,?)`, newID(), recipeID, cookbookID, courseID, menuID, creatorID, roleValue, provenance, timestamp())
	return err
}

func insertExternalAttribution(ctx context.Context, tx *sql.Tx, targetKind, targetID string, item portableAttribution) error {
	var recipeID, cookbookID, courseID, menuID any
	if targetKind == "recipe" {
		recipeID = targetID
	} else if targetKind == "cookbook" {
		cookbookID = targetID
	} else if targetKind == "course" {
		courseID = targetID
	} else if targetKind == "menu" {
		menuID = targetID
	} else {
		return errors.New("invalid attribution target")
	}
	var name any
	if item.NameClaim != "" {
		name = item.NameClaim
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO content_attributions(id,recipe_id,cookbook_id,course_id,menu_id,subject_kind,claim_source_instance_id,claim_creator_id,claim_name,role,provenance,created_at)
		VALUES(?,?,?,?,?,'external_claim',?,?,?,?,?,?)`, newID(), recipeID, cookbookID, courseID, menuID, item.SourceInstanceID, item.CreatorID, name, item.Role, item.Provenance, timestamp())
	return err
}
