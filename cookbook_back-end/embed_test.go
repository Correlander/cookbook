package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const embedTestPhoto = "0123456789abcdef0123456789abcdef.webp"

// phonePhoto is red on the left and blue on the right as stored, with the note
// that a phone adds to say how to turn it.
func phonePhoto(t *testing.T, width, height, orientation int) []byte {
	t.Helper()
	picture := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			picture.Set(x, y, color.RGBA{B: 255, A: 255})
			if x < width/2 {
				picture.Set(x, y, color.RGBA{R: 255, A: 255})
			}
		}
	}
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, picture, nil); err != nil {
		t.Fatal(err)
	}
	exif := []byte("Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00")
	exif = append(exif, byte(orientation), 0, 0, 0, 0, 0, 0)
	segment := binary.BigEndian.AppendUint16([]byte{0xFF, 0xD8, 0xFF, 0xE1}, uint16(len(exif)+2))
	return append(append(segment, exif...), encoded.Bytes()[2:]...)
}

func embedTestSite(t *testing.T) (http.Handler, func(string)) {
	t.Helper()
	db := publicRecipeDetailTestDB(t)
	mediaDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(mediaDir, embedTestPhoto), phonePhoto(t, 1200, 800, 6), 0600); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, `UPDATE recipes SET image_path=?`, embedTestPhoto)
	return handlerWithAuthConfig(db, testAuth(db), config{mediaDir: mediaDir}), func(query string) { mustExec(t, db, query) }
}

func TestEmbedsAreOffUntilTheSiteAllowsThemAndOnlyShowPublicRecipes(t *testing.T) {
	handler, change := embedTestSite(t)
	status := func(address, id string) int {
		return publicRecipeDetailRequest(handler, http.MethodGet, address+"?id="+id, nil).Code
	}
	expect := func(when, id string, want int) {
		t.Helper()
		for _, address := range []string{embedAddress, embedPhotoAddress} {
			if got := status(address, id); got != want {
				t.Errorf("%s: %s of %s = %d, want %d", when, address, id, got, want)
			}
		}
	}
	expect("before it is allowed", "public", http.StatusNotFound)
	change(`UPDATE instance_settings SET embeds_enabled=1`)
	expect("allowed", "public", http.StatusOK)
	for _, id := range []string{"private", "unlisted", "unpublished", "withdrawn", "deleted", "missing", ""} {
		expect("allowed", id, http.StatusNotFound)
	}
	hidden := publicRecipeDetailRequest(handler, http.MethodGet, embedAddress+"?id=private&full", nil).Body.String()
	if missing := publicRecipeDetailRequest(handler, http.MethodGet, embedAddress+"?id=missing", nil).Body.String(); hidden != missing {
		t.Errorf("a private recipe's embed differs from a missing one's:\n%s\n%s", hidden, missing)
	}
	change(`UPDATE instance_settings SET public_instance=0`)
	expect("on a private site", "public", http.StatusNotFound)
	change(`UPDATE instance_settings SET public_instance=1,embeds_enabled=0`)
	expect("after it is turned off", "public", http.StatusNotFound)
}

func TestEmbedIsASmallPageWithoutScriptsThatOtherSitesMayShowAndKeep(t *testing.T) {
	handler, change := embedTestSite(t)
	change(`UPDATE instance_settings SET embeds_enabled=1; UPDATE recipes SET title='<script>alert(1)</script> pie' WHERE id='public'`)
	card := publicRecipeDetailRequest(handler, http.MethodGet, embedAddress+"?id=public", nil)
	header := card.Header()
	if header.Get("X-Frame-Options") != "" || !strings.Contains(header.Get("Content-Security-Policy"), "frame-ancestors *") || !strings.Contains(header.Get("Content-Security-Policy"), "default-src 'none'") {
		t.Errorf("headers = %v", header)
	}
	if header.Get("Cache-Control") != embedCache || card.Body.Len() > 4096 {
		t.Errorf("cache=%q size=%d", header.Get("Cache-Control"), card.Body.Len())
	}
	body := card.Body.String()
	if strings.Contains(body, "<script") || !strings.Contains(body, "By Public Chef, 15 min, serves 2") || !strings.Contains(body, `/recipe?id=public" target="_blank"`) || strings.Contains(body, "tomato") {
		t.Errorf("card = %s", body)
	}
	full := publicRecipeDetailRequest(handler, http.MethodGet, embedAddress+"?id=public&full", nil).Body.String()
	for _, want := range []string{"Public description", "<li>tomato</li>", "<li>Cook</li>"} {
		if !strings.Contains(full, want) {
			t.Errorf("full recipe lacks %q: %s", want, full)
		}
	}
	page := publicRecipeDetailRequest(handler, http.MethodGet, "/api/public/recipes/public", nil)
	if page.Header().Get("X-Frame-Options") != "DENY" {
		t.Error("the rest of the site can be framed")
	}
}

func TestEmbedPhotoIsSmallUprightAndNotForOtherSitesPages(t *testing.T) {
	handler, change := embedTestSite(t)
	change(`UPDATE instance_settings SET embeds_enabled=1`)
	for range 2 {
		response := publicRecipeDetailRequest(handler, http.MethodGet, embedPhotoAddress+"?id=public", nil)
		photo := readWebP(t, response.Body.Bytes())
		// Turned a quarter clockwise, the red left side is at the top.
		if size := photo.Bounds().Size(); size != image.Pt(320, 480) {
			t.Fatalf("size = %v", size)
		}
		red, _, blue, _ := photo.At(160, 40).RGBA()
		if red < 0xC000 || blue > 0x4000 {
			t.Fatalf("top of the photo: red=%x blue=%x", red, blue)
		}
		if response.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" || response.Header().Get("Cache-Control") != embedCache {
			t.Fatalf("headers = %v", response.Header())
		}
	}
	original := publicRecipeDetailRequest(handler, http.MethodGet, "/api/recipes/public/image", nil)
	if original.Code != http.StatusOK || original.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" {
		t.Fatalf("original photo = %d %v", original.Code, original.Header())
	}
}

func TestOnlySiteManagersAllowEmbeds(t *testing.T) {
	db := testDatabase(t)
	mustExec(t, db, `INSERT INTO users(id,email,display_name,is_admin,created_at) VALUES('admin','a@example.test','Admin',1,'now'),('member','m@example.test','Member',0,'now')`)
	handler := handlerWithAuthConfig(db, testAuth(db), config{})
	for account, want := range map[string]int{"member": http.StatusForbidden, "admin": http.StatusOK} {
		token, _, err := issueSession(db, account)
		if err != nil {
			t.Fatal(err)
		}
		response := callAPI(handler, http.MethodPatch, "/api/admin/settings", map[string]bool{"embeds_enabled": true}, &http.Cookie{Name: sessionCookie, Value: token})
		if response.Code != want || strings.Contains(response.Body.String(), `"embeds_enabled":true`) != (want == http.StatusOK) {
			t.Errorf("%s = %d %s", account, response.Code, response.Body)
		}
	}
}
