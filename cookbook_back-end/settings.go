package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	anonymousHomePresetLibraryFirst   = "library_first"
	anonymousHomePresetDiscoveryFirst = "discovery_first"
	defaultAnonymousHomePreset        = anonymousHomePresetLibraryFirst
	defaultSiteName                   = "Cookbook"
	defaultPalette                    = "garden"
)

type instanceSettings struct {
	PublicInstance      bool   `json:"public_instance"`
	CoursesEnabled      bool   `json:"courses_enabled"`
	EmbedsEnabled       bool   `json:"embeds_enabled"`
	ShareLinksEnabled   bool   `json:"share_links_enabled"`
	RegistrationPolicy  string `json:"registration_policy"`
	RevisionRetention   int    `json:"revision_retention_days"`
	AuditRetention      int    `json:"audit_retention_days"`
	AnonymousHomePreset string `json:"anonymous_home_preset"`
	SiteName            string `json:"site_name"`
	Palette             string `json:"palette"`
	PublicCookbooks     int    `json:"public_cookbooks"`
	PublicRecipes       int    `json:"public_recipes"`
	PublicCourses       int    `json:"public_courses"`
}

func (h apiHandler) instanceSettings(w http.ResponseWriter, r *http.Request) {
	canManage, err := canManageInstanceSettings(r.Context(), h.db, authenticatedUser(r))
	if errors.Is(err, ErrOwnerAccountNotFound) || (err == nil && !canManage) {
		writeError(w, http.StatusForbidden, "forbidden")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	switch r.Method {
	case http.MethodGet:
		settings, err := readInstanceSettings(h.db)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "storage_error")
			return
		}
		writeJSON(w, http.StatusOK, settings)
	case http.MethodPatch:
		var input struct {
			PublicInstance      *bool           `json:"public_instance"`
			CoursesEnabled      *bool           `json:"courses_enabled"`
			EmbedsEnabled       *bool           `json:"embeds_enabled"`
			ShareLinksEnabled   *bool           `json:"share_links_enabled"`
			RegistrationPolicy  *string         `json:"registration_policy"`
			RevisionRetention   *int            `json:"revision_retention_days"`
			AuditRetention      *int            `json:"audit_retention_days"`
			AnonymousHomePreset json.RawMessage `json:"anonymous_home_preset"`
			SiteName            json.RawMessage `json:"site_name"`
			Palette             json.RawMessage `json:"palette"`
			ConfirmPublication  bool            `json:"confirm_publication"`
		}
		if !decodeJSON(w, r, &input) {
			return
		}
		var anonymousHomePreset *string
		if input.AnonymousHomePreset != nil {
			var value any
			if err := json.Unmarshal(input.AnonymousHomePreset, &value); err != nil {
				writeError(w, http.StatusBadRequest, "invalid_anonymous_home_preset")
				return
			}
			preset, ok := value.(string)
			if !ok || !validAnonymousHomePreset(preset) {
				writeError(w, http.StatusBadRequest, "invalid_anonymous_home_preset")
				return
			}
			anonymousHomePreset = &preset
		}
		siteName, err := parseOptionalSiteName(input.SiteName)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_site_name")
			return
		}
		palette, err := parseOptionalPalette(input.Palette)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_palette")
			return
		}
		if input.PublicInstance == nil && input.CoursesEnabled == nil && input.EmbedsEnabled == nil && input.ShareLinksEnabled == nil && input.RegistrationPolicy == nil && input.RevisionRetention == nil && input.AuditRetention == nil && input.AnonymousHomePreset == nil && input.SiteName == nil && input.Palette == nil {
			writeError(w, http.StatusBadRequest, "empty_settings_update")
			return
		}
		if input.RegistrationPolicy != nil && *input.RegistrationPolicy != "open" && *input.RegistrationPolicy != "invite_only" && *input.RegistrationPolicy != "disabled" {
			writeError(w, http.StatusBadRequest, "invalid_registration_policy")
			return
		}
		if input.RevisionRetention != nil && !validRetentionDays(*input.RevisionRetention) {
			writeError(w, http.StatusBadRequest, "invalid_revision_retention")
			return
		}
		if input.AuditRetention != nil && !validRetentionDays(*input.AuditRetention) {
			writeError(w, http.StatusBadRequest, "invalid_audit_retention")
			return
		}
		settings, err := updateInstanceSettings(h.db, instanceSettingsChange{
			publicInstance: input.PublicInstance, coursesEnabled: input.CoursesEnabled, embedsEnabled: input.EmbedsEnabled,
			shareLinksEnabled:  input.ShareLinksEnabled,
			registrationPolicy: input.RegistrationPolicy, revisionRetention: input.RevisionRetention,
			auditRetention: input.AuditRetention, confirmPublication: input.ConfirmPublication,
			anonymousHomePreset: anonymousHomePreset, siteName: siteName, palette: palette,
		})
		if errors.Is(err, errPublicationConfirmationRequired) {
			writeError(w, http.StatusConflict, "publication_confirmation_required")
			return
		}
		if writePublisherProfileError(w, err) {
			return
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "storage_error")
			return
		}
		if input.RevisionRetention != nil || input.AuditRetention != nil {
			if err := purgeExpiredHistory(h.db); err != nil {
				log.Printf("history retention cleanup failed after settings update: %v", err)
			}
			if err := cleanupOrphanedMedia(h.db, h.mediaDir); err != nil {
				log.Printf("media cleanup failed after settings update: %v", err)
			}
		}
		writeJSON(w, http.StatusOK, settings)
	default:
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func readInstanceSettings(db *sql.DB) (instanceSettings, error) {
	var current instanceSettings
	var public int
	var courses int
	if err := db.QueryRow(`SELECT public_instance,courses_enabled,embeds_enabled,share_links_enabled,registration_policy,revision_retention_days,audit_retention_days,anonymous_home_preset,site_name,palette FROM instance_settings WHERE id=1`).Scan(&public, &courses, &current.EmbedsEnabled, &current.ShareLinksEnabled, &current.RegistrationPolicy, &current.RevisionRetention, &current.AuditRetention, &current.AnonymousHomePreset, &current.SiteName, &current.Palette); err != nil {
		return current, err
	}
	current.PublicInstance = public == 1
	current.CoursesEnabled = courses == 1
	if err := db.QueryRow(`SELECT COUNT(*) FROM cookbooks WHERE visibility='public'`).Scan(&current.PublicCookbooks); err != nil {
		return current, err
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM recipes WHERE visibility='public' AND deleted_at IS NULL`).Scan(&current.PublicRecipes); err != nil {
		return current, err
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM courses WHERE visibility='public'`).Scan(&current.PublicCourses); err != nil {
		return current, err
	}
	return current, nil
}

var errPublicationConfirmationRequired = errors.New("public content requires administrator confirmation")

// instanceSettingsChange holds the settings to change; nil leaves one as it is.
type instanceSettingsChange struct {
	publicInstance, coursesEnabled         *bool
	embedsEnabled, shareLinksEnabled       *bool
	registrationPolicy                     *string
	revisionRetention, auditRetention      *int
	anonymousHomePreset, siteName, palette *string
	// confirmPublication agrees to show content that is already marked public.
	confirmPublication bool
}

func updateInstanceSettings(db *sql.DB, change instanceSettingsChange) (instanceSettings, error) {
	if change.anonymousHomePreset != nil && !validAnonymousHomePreset(*change.anonymousHomePreset) {
		return instanceSettings{}, errors.New("invalid anonymous homepage preset")
	}
	if change.siteName != nil && !validSiteName(*change.siteName) {
		return instanceSettings{}, errors.New("invalid site name")
	}
	if change.palette != nil && !validPalette(*change.palette) {
		return instanceSettings{}, errors.New("invalid palette")
	}
	tx, err := db.Begin()
	if err != nil {
		return instanceSettings{}, err
	}
	defer tx.Rollback()

	var wasPublic int
	var courses int
	var registrationPolicyConfigured int
	var currentPolicy string
	var currentRevisionRetention, currentAuditRetention int
	var currentAnonymousHomePreset string
	var currentSiteName, currentPalette string
	if err := tx.QueryRow(`SELECT public_instance,courses_enabled,registration_policy,registration_policy_configured,revision_retention_days,audit_retention_days,anonymous_home_preset,site_name,palette FROM instance_settings WHERE id=1`).Scan(&wasPublic, &courses, &currentPolicy, &registrationPolicyConfigured, &currentRevisionRetention, &currentAuditRetention, &currentAnonymousHomePreset, &currentSiteName, &currentPalette); err != nil {
		return instanceSettings{}, err
	}
	wasCoursesEnabled := courses == 1
	public := wasPublic == 1
	if change.coursesEnabled != nil {
		if *change.coursesEnabled {
			courses = 1
		} else {
			courses = 0
		}
	}
	if change.publicInstance != nil {
		public = *change.publicInstance
	}
	if wasPublic == 0 && public {
		var publicResources int
		if err := tx.QueryRow(`SELECT (SELECT COUNT(*) FROM cookbooks WHERE visibility='public') + (SELECT COUNT(*) FROM recipes WHERE visibility='public' AND deleted_at IS NULL) + (SELECT COUNT(*) FROM courses WHERE visibility='public')`).Scan(&publicResources); err != nil {
			return instanceSettings{}, err
		}
		if publicResources > 0 && !change.confirmPublication {
			return instanceSettings{}, errPublicationConfirmationRequired
		}
	}
	if !wasCoursesEnabled && courses == 1 {
		var publicCourses int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM courses WHERE visibility='public'`).Scan(&publicCourses); err != nil {
			return instanceSettings{}, err
		}
		if publicCourses > 0 && public && !change.confirmPublication {
			return instanceSettings{}, errPublicationConfirmationRequired
		}
	}
	if public {
		ownerQueries := make([]string, 0, 3)
		if wasPublic == 0 {
			ownerQueries = append(ownerQueries,
				`SELECT DISTINCT owner_id FROM cookbooks WHERE visibility='public'`,
				`SELECT DISTINCT r.owner_id FROM recipes r JOIN recipe_publication_policy p ON p.recipe_id=r.id
					WHERE r.visibility='public' AND r.deleted_at IS NULL AND p.publication_state='published'`,
			)
		}
		if courses == 1 && (wasPublic == 0 || !wasCoursesEnabled) {
			ownerQueries = append(ownerQueries, `SELECT DISTINCT owner_id FROM courses WHERE visibility='public'`)
		}
		for _, ownerQuery := range ownerQueries {
			if err := requirePublisherProfilesForOwners(context.Background(), tx, ownerQuery); err != nil {
				return instanceSettings{}, err
			}
		}
	}
	if change.registrationPolicy != nil {
		currentPolicy = *change.registrationPolicy
	}
	if change.revisionRetention != nil {
		currentRevisionRetention = *change.revisionRetention
	}
	if change.auditRetention != nil {
		currentAuditRetention = *change.auditRetention
	}
	if change.anonymousHomePreset != nil {
		currentAnonymousHomePreset = *change.anonymousHomePreset
	}
	if change.siteName != nil {
		currentSiteName = *change.siteName
	}
	if change.palette != nil {
		currentPalette = *change.palette
	}
	if change.publicInstance != nil || change.coursesEnabled != nil || change.registrationPolicy != nil || change.revisionRetention != nil || change.auditRetention != nil {
		registrationPolicyConfigured = 1
	}
	publicValue := 0
	if public {
		publicValue = 1
	}
	if _, err := tx.Exec(`UPDATE instance_settings SET public_instance=?,courses_enabled=?,registration_policy=?,registration_policy_configured=?,revision_retention_days=?,audit_retention_days=?,anonymous_home_preset=?,site_name=?,palette=? WHERE id=1`, publicValue, courses, currentPolicy, registrationPolicyConfigured, currentRevisionRetention, currentAuditRetention, currentAnonymousHomePreset, currentSiteName, currentPalette); err != nil {
		return instanceSettings{}, err
	}
	if change.embedsEnabled != nil {
		if _, err := tx.Exec(`UPDATE instance_settings SET embeds_enabled=? WHERE id=1`, *change.embedsEnabled); err != nil {
			return instanceSettings{}, err
		}
	}
	if change.shareLinksEnabled != nil {
		if _, err := tx.Exec(`UPDATE instance_settings SET share_links_enabled=? WHERE id=1`, *change.shareLinksEnabled); err != nil {
			return instanceSettings{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return instanceSettings{}, err
	}
	return readInstanceSettings(db)
}

func parseOptionalSiteName(raw json.RawMessage) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, err
	}
	value = strings.TrimSpace(value)
	if !validSiteName(value) {
		return nil, errors.New("invalid site name")
	}
	return &value, nil
}

func parseOptionalPalette(raw json.RawMessage) (*string, error) {
	if raw == nil {
		return nil, nil
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil || !validPalette(value) {
		return nil, errors.New("invalid palette")
	}
	return &value, nil
}

func validAnonymousHomePreset(value string) bool {
	return value == anonymousHomePresetLibraryFirst || value == anonymousHomePresetDiscoveryFirst
}

func validPalette(value string) bool {
	return value == defaultPalette || value == "plum"
}

func validSiteName(value string) bool {
	length := utf8.RuneCountInString(value)
	if length < 1 || length > 48 {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

func validRetentionDays(days int) bool {
	switch days {
	case 0, 7, 30, 90, 365:
		return true
	default:
		return false
	}
}
