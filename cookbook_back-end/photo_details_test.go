package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

const hiddenDetail = "Secret"

// A 4 by 2 WebP photo with EXIF and XMP details, held sideways.
const detailedWebP = "UklGRq4AAABXRUJQVlA4WAoAAAAMAAAAAwAAAQAAVlA4IDoAAACQAQCdASoEAAIAAsBMJagCdLoAA5gA/u5E37yGS/qSGzScNFXzaTO//ZiTX7i/60P/0xJr9xfqgAAARVhJRjQAAABNTQAqAAAACAACAQ8AAgAAAA0AAAAmARIAAwAAAAEABgAAAAAAAFNlY3JldENhbWVyYQAAWE1QIBIAAAA8eD5TZWNyZXRQbGFjZTwveD4="

func detailedPhotos(t *testing.T) map[string][]byte {
	t.Helper()
	jpegPart := func(marker byte, content string) []byte {
		return append(binary.BigEndian.AppendUint16([]byte{0xFF, marker}, uint16(len(content)+2)), content...)
	}
	jpegPhoto := phonePhoto(t, 40, 20, 6)
	jpegPhoto = slices.Insert(jpegPhoto, 2, slices.Concat(
		jpegPart(0xE1, "http://ns.adobe.com/xap/1.0/\x00SecretPlace"), jpegPart(0xED, "Photoshop 3.0\x00SecretCaption"),
		jpegPart(0xE2, "MPF\x00Secret"), jpegPart(0xE2, "ICC_PROFILE\x00\x01\x01colors"), jpegPart(0xFE, "SecretComment"))...)
	jpegPhoto = append(jpegPhoto, "a second picture with SecretPlace"...)

	picture := image.NewRGBA(image.Rect(0, 0, 4, 2))
	picture.Set(1, 1, color.RGBA{R: 255, A: 255})
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, picture); err != nil {
		t.Fatal(err)
	}
	pngPart := func(kind, content string) []byte {
		part := append(binary.BigEndian.AppendUint32(nil, uint32(len(content))), kind+content...)
		return binary.BigEndian.AppendUint32(part, crc32.ChecksumIEEE(part[4:]))
	}
	pngPhoto := slices.Insert(encoded.Bytes(), 33, slices.Concat(pngPart("tEXt", "SecretComment"), pngPart("eXIf", string(orientationNote(6))+"SecretPlace"))...)
	pngPhoto = append(pngPhoto, "SecretTrailer"...)

	webpPhoto, err := base64.StdEncoding.DecodeString(detailedWebP)
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{"jpeg": jpegPhoto, "png": pngPhoto, "webp": webpPhoto}
}

func pixelsOf(t *testing.T, data []byte) []byte {
	t.Helper()
	picture, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	var pixels []byte
	for y := range picture.Bounds().Dy() {
		for x := range picture.Bounds().Dx() {
			r, g, b, a := picture.At(x, y).RGBA()
			pixels = append(pixels, byte(r>>8), byte(g>>8), byte(b>>8), byte(a>>8))
		}
	}
	return pixels
}

func TestHiddenPhotoDetailsAreRemovedAndThePictureStays(t *testing.T) {
	for format, original := range detailedPhotos(t) {
		clean, err := withoutHiddenDetails(original, format)
		if err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		if !bytes.Contains(original, []byte(hiddenDetail)) || bytes.Contains(clean, []byte(hiddenDetail)) {
			t.Errorf("%s still has hidden details", format)
		}
		if !bytes.Equal(pixelsOf(t, original), pixelsOf(t, clean)) {
			t.Errorf("%s: the picture changed", format)
		}
		if again, err := withoutHiddenDetails(clean, format); err != nil || !bytes.Equal(again, clean) {
			t.Errorf("%s: cleaning twice gives a different file: %v", format, err)
		}
		switch format {
		case "jpeg":
			if photoOrientation(clean) != 6 || !bytes.Contains(clean, []byte("ICC_PROFILE")) {
				t.Error("jpeg lost which way up it goes, or its colors")
			}
		case "png":
			if !bytes.Contains(clean, append([]byte("eXIf"), orientationNote(6)...)) {
				t.Error("png lost which way up it goes")
			}
		case "webp":
			if !bytes.HasSuffix(clean, orientationNote(6)) || clean[20] != 0x08 || int(binary.LittleEndian.Uint32(clean[4:])) != len(clean)-8 {
				t.Errorf("webp lost which way up it goes: %x", clean)
			}
		}
		for length := range clean {
			_, _ = withoutHiddenDetails(clean[:length], format)
		}
		if _, err := withoutHiddenDetails(clean[:len(clean)-3], format); err == nil {
			t.Errorf("%s: a cut-off file was accepted", format)
		}
	}
}

func TestUploadedAndImportedPhotosAreStoredWithoutHiddenDetails(t *testing.T) {
	db, mediaDir := testDatabase(t), t.TempDir()
	mustExec(t, db, `INSERT INTO users(id,email,display_name,created_at) VALUES('owner','owner@example.test','Owner','now'),('relative','relative@example.test','Relative','now');
		INSERT INTO recipes(id,owner_id,creator_name,title,visibility,edit_policy,created_at,updated_at) VALUES('soup','owner','','Soup','private','owner_only','now','now')`)
	token, _, err := issueSession(db, "owner")
	if err != nil {
		t.Fatal(err)
	}
	photo := detailedPhotos(t)["jpeg"]
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	part, _ := form.CreateFormFile("image", "soup.jpg")
	_, _ = part.Write(photo)
	_ = form.Close()
	upload := httptest.NewRequest(http.MethodPut, "/api/recipes/soup/image", &body)
	upload.Header.Set("Content-Type", form.FormDataContentType())
	upload.Header.Set("Origin", "http://localhost:5173")
	upload.Host = "localhost:5173"
	upload.AddCookie(&http.Cookie{Name: sessionCookie, Value: token})
	response := httptest.NewRecorder()
	handlerWithAuthConfig(db, testAuth(db), config{mediaDir: mediaDir}).ServeHTTP(response, upload)
	if response.Code != http.StatusOK {
		t.Fatalf("upload = %d %s", response.Code, response.Body)
	}
	expectStoredPhotos := func(want int) {
		t.Helper()
		files, _ := filepath.Glob(filepath.Join(mediaDir, "*.jpg"))
		if len(files) != want {
			t.Fatalf("stored photos = %v, want %d", files, want)
		}
		for _, file := range files {
			if data, err := os.ReadFile(file); err != nil || bytes.Contains(data, []byte(hiddenDetail)) || photoOrientation(data) != 6 {
				t.Errorf("%s was stored with hidden details, or sideways: %v", file, err)
			}
		}
	}
	expectStoredPhotos(1)

	// An export from elsewhere may hold a photo that was never cleaned.
	api := apiHandler{db: db, mediaDir: mediaDir}
	export := httptest.NewRecorder()
	api.ServeHTTP(export, requestForUser(http.MethodGet, "/api/export", "owner"))
	archive, err := zip.NewReader(bytes.NewReader(export.Body.Bytes()), int64(export.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var changed bytes.Buffer
	writer := zip.NewWriter(&changed)
	for _, entry := range archive.File {
		content := photo
		if entry.Name == "manifest.json" {
			reader, err := entry.Open()
			if err != nil {
				t.Fatal(err)
			}
			content, _ = io.ReadAll(reader)
			_ = reader.Close()
		}
		copied, _ := writer.Create(entry.Name)
		_, _ = copied.Write(content)
	}
	_ = writer.Close()
	request := httptest.NewRequest(http.MethodPost, "/api/import", &changed)
	request = request.WithContext(context.WithValue(request.Context(), userContextKey{}, "relative"))
	imported := httptest.NewRecorder()
	api.ServeHTTP(imported, request)
	if imported.Code != http.StatusCreated {
		t.Fatalf("import = %d %s", imported.Code, imported.Body)
	}
	expectStoredPhotos(2)
}
