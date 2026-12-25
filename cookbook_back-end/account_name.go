package main

import (
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxDisplayNameBytes = 100

// accountDisplayName changes what this Cookbook calls the signed-in person.
// The name on their recipes is the separate creator profile.
func (h apiHandler) accountDisplayName(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	uid := authenticatedUser(r)
	if uid == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if r.Method != http.MethodPut {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	var input struct {
		DisplayName string `json:"display_name"`
	}
	if !decodeJSON(w, r, &input) {
		return
	}
	name := strings.TrimSpace(input.DisplayName)
	if name == "" || len(name) > maxDisplayNameBytes || !utf8.ValidString(name) || strings.ContainsFunc(name, unicode.IsControl) {
		writeError(w, http.StatusBadRequest, "invalid_display_name")
		return
	}
	if _, err := h.db.ExecContext(r.Context(), `UPDATE users SET display_name=? WHERE id=?`, name, uid); err != nil {
		writeError(w, http.StatusInternalServerError, "storage_error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"display_name": name})
}
