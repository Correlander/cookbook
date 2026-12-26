package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func buildPortableExportArchive(manifest []byte, mediaDir string, mediaNames []string) ([]byte, error) {
	var output bytes.Buffer
	err := writePortableExportArchive(&output, manifest, mediaDir, mediaNames)
	return output.Bytes(), err
}

func buildPortableExportArchiveWithLimits(manifest []byte, mediaDir string, mediaNames []string, archiveLimit, manifestLimit, decodedLimit int64) ([]byte, error) {
	var output bytes.Buffer
	err := writePortableExportArchiveWithLimits(&output, manifest, mediaDir, mediaNames, archiveLimit, manifestLimit, decodedLimit)
	return output.Bytes(), err
}

// A family's cookbook holds more photos than fit in memory comfortably: here
// 120 photos and more than 100 MB, both past the old limits.
func TestExportAndImportCarryEveryPhotoOfALargeCookbook(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	const photoCount = 120
	pixel, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNk+A8AAQUBAScY42YAAAAASUVORK5CYII=")
	if err != nil {
		t.Fatal(err)
	}
	random := rand.New(rand.NewSource(1))
	padding := make([]byte, 900<<10)
	random.Read(padding)
	db, mediaDir := testDatabase(t), t.TempDir()
	if _, err := db.Exec(`INSERT INTO users(id,email,display_name,created_at) VALUES('owner','owner@example.test','Owner','now'),('relative','relative@example.test','Relative','now')`); err != nil {
		t.Fatal(err)
	}
	photos := map[string][]byte{}
	for i := range photoCount {
		name := fmt.Sprintf("%032x.png", i+1)
		title := fmt.Sprintf("Dish %d", i)
		// The bulk is picture data, because anything else is removed on import.
		end := len(pixel) - 12
		bulk := binary.BigEndian.AppendUint32(bytes.Clone(pixel[:end]), uint32(len(padding)+1))
		bulk = append(append(append(bulk, "IDAT"...), padding...), byte(i), 0, 0, 0, 0)
		photos[title] = append(bulk, pixel[end:]...)
		if err := os.WriteFile(filepath.Join(mediaDir, name), photos[title], 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO recipes(id,owner_id,creator_name,title,visibility,edit_policy,image_path,created_at,updated_at) VALUES(?,'owner','',?,'private','owner_only',?,'now','now')`, fmt.Sprintf("recipe-%d", i), title, name); err != nil {
			t.Fatal(err)
		}
	}
	h := apiHandler{db: db, mediaDir: mediaDir}
	export := httptest.NewRecorder()
	h.ServeHTTP(export, requestForUser(http.MethodGet, "/api/export", "owner"))
	if export.Code != http.StatusOK || export.Header().Get("Content-Length") != fmt.Sprint(export.Body.Len()) {
		t.Fatalf("export status=%d length=%q body=%d bytes", export.Code, export.Header().Get("Content-Length"), export.Body.Len())
	}

	request := httptest.NewRequest(http.MethodPost, "/api/import", bytes.NewReader(export.Body.Bytes()))
	request = request.WithContext(context.WithValue(request.Context(), userContextKey{}, "relative"))
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("import status=%d body=%s", response.Code, response.Body)
	}
	rows, err := db.Query(`SELECT title,image_path FROM recipes WHERE owner_id='relative'`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	imported := 0
	for rows.Next() {
		var title, name string
		if err := rows.Scan(&title, &name); err != nil {
			t.Fatal(err)
		}
		content, err := os.ReadFile(filepath.Join(mediaDir, name))
		if err != nil || !bytes.Equal(content, photos[title]) {
			t.Fatalf("%s has the wrong photo: %v", title, err)
		}
		imported++
	}
	if err := rows.Err(); err != nil || imported != photoCount {
		t.Fatalf("imported %d recipes, err=%v", imported, err)
	}
	if left, _ := os.ReadDir(os.TempDir()); len(left) != 0 {
		t.Fatalf("temporary files left behind: %v", left)
	}
}

func TestImportRejectsAnArchiveWithAHugeFileList(t *testing.T) {
	var upload bytes.Buffer
	archive := zip.NewWriter(&upload)
	name := strings.Repeat("x", 250)
	for i := range 80_000 {
		if _, err := archive.CreateHeader(&zip.FileHeader{Name: fmt.Sprint(name, i), Method: zip.Store}); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := decodePortableArchive(bytes.NewReader(upload.Bytes())); err == nil || !strings.Contains(err.Error(), "directory is too large") {
		t.Fatalf("huge file list error=%v", err)
	}
}

// Without this the server's three-minute limit cuts off a large export on a
// slow connection.
func TestAuditedHandlersCanExtendTransferTime(t *testing.T) {
	result := make(chan error, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		result <- http.NewResponseController(&auditResponseWriter{ResponseWriter: w}).SetWriteDeadline(time.Now().Add(time.Minute))
	}))
	defer server.Close()
	response, err := http.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}
