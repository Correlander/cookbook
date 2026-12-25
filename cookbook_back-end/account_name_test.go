package main

import (
	"net/http"
	"strings"
	"testing"
)

func TestAccountDisplayNameChangesOnlyTheSignedInAccount(t *testing.T) {
	db := testDatabase(t)
	if _, err := db.Exec(`INSERT INTO users(id,email,display_name,is_admin,created_at) VALUES
		('adam','adam@example.test','adam',0,'now'),
		('rose','rose@example.test','Rose',1,'now')`); err != nil {
		t.Fatal(err)
	}
	h := apiHandler{db: db}
	const path = "/api/account/display-name"
	name := func(id string) (value string) {
		t.Helper()
		if err := db.QueryRow(`SELECT display_name FROM users WHERE id=?`, id).Scan(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}

	if response := callCreatorProfileAPI(t, h, http.MethodPut, path, "adam", map[string]string{"display_name": "  Adam Baker "}); response.Code != http.StatusOK {
		t.Fatalf("rename status=%d body=%s", response.Code, response.Body)
	}
	if name("adam") != "Adam Baker" || name("rose") != "Rose" {
		t.Fatalf("names after rename: adam=%q rose=%q", name("adam"), name("rose"))
	}
	for _, invalid := range []string{"", "   ", "line\nbreak", strings.Repeat("a", 101)} {
		if response := callCreatorProfileAPI(t, h, http.MethodPut, path, "adam", map[string]string{"display_name": invalid}); response.Code != http.StatusBadRequest {
			t.Fatalf("name %q status=%d, want 400", invalid, response.Code)
		}
	}
	if response := callCreatorProfileAPI(t, h, http.MethodPut, path, "", map[string]string{"display_name": "Nobody"}); response.Code != http.StatusUnauthorized {
		t.Fatalf("signed-out status=%d, want 401", response.Code)
	}
	if name("adam") != "Adam Baker" {
		t.Fatalf("rejected change was saved: %q", name("adam"))
	}
}
