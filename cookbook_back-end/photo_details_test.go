package main

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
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

// screenProfile is a color profile as a Mac puts in a screenshot: besides the
// colors, it names the screen, with its serial number, and when it was made.
func screenProfile() []byte {
	tags := []struct{ name, value string }{
		{"desc", "desc\x00\x00\x00\x00\x00\x00\x00\x0dSecretScreen\x00" + string(make([]byte, 78))},
		{"mmod", "mmod\x00\x00\x00\x00SecretSerial"},
		{"rXYZ", "XYZ \x00\x00\x00\x00\x00\x00\x83\xdf\x00\x00\x3d\xbf\xff\xff\xff\xbb"},
		{"gXYZ", "XYZ \x00\x00\x00\x00\x00\x00\x4a\xbf\x00\x00\xb1\x37\x00\x00\x0a\xb9"},
		{"bXYZ", "XYZ \x00\x00\x00\x00\x00\x00\x28\x38\x00\x00\x11\x0b\x00\x00\xc8\xb9"},
		{"wtpt", "XYZ \x00\x00\x00\x00\x00\x00\xf6\xd6\x00\x01\x00\x00\x00\x00\xd3\x2d"},
		{"rTRC", "curv\x00\x00\x00\x00\x00\x00\x00\x01\x02\x33"},
		{"gTRC", "curv\x00\x00\x00\x00\x00\x00\x00\x01\x02\x33"},
		{"bTRC", "curv\x00\x00\x00\x00\x00\x00\x00\x01\x02\x33"},
	}
	profile := make([]byte, 128)
	copy(profile[8:], "\x02\x10\x00\x00mntrRGB XYZ SecretDate12acspAPPL\x00\x00\x00\x00SecretMk")
	copy(profile[68:], "\x00\x00\xf6\xd6\x00\x01\x00\x00\x00\x00\xd3\x2d")
	profile = binary.BigEndian.AppendUint32(profile, uint32(len(tags)))
	var values []byte
	for _, tag := range tags {
		profile = binary.BigEndian.AppendUint32(append(profile, tag.name...), uint32(132+12*len(tags)+len(values)))
		profile = binary.BigEndian.AppendUint32(profile, uint32(len(tag.value)))
		values = append(values, tag.value...)
		values = append(values, make([]byte, -len(values)&3)...)
	}
	profile = append(profile, values...)
	binary.BigEndian.PutUint32(profile, uint32(len(profile)))
	return profile
}

func packPNGProfile(name string, profile []byte) string {
	var packed bytes.Buffer
	packed.WriteString(name + "\x00\x00")
	writer := zlib.NewWriter(&packed)
	_, _ = writer.Write(profile)
	_ = writer.Close()
	return packed.String()
}

func detailedPhotos(t testing.TB) map[string][]byte {
	t.Helper()
	jpegPart := func(marker byte, content string) []byte {
		return append(binary.BigEndian.AppendUint16([]byte{0xFF, marker}, uint16(len(content)+2)), content...)
	}
	jpegPhoto := phonePhoto(t, 40, 20, 6)
	profile := screenProfile()
	jpegPhoto = slices.Insert(jpegPhoto, 2, slices.Concat(
		jpegPart(0xE0, "JFIF\x00\x01\x02\x01\x00\x48\x00\x48\x02\x01Secret"), jpegPart(0xE0, "JFXX\x00\x10Secret"),
		jpegPart(0xE1, "http://ns.adobe.com/xap/1.0/\x00SecretPlace"), jpegPart(0xED, "Photoshop 3.0\x00SecretCaption"),
		jpegPart(0xE2, "MPF\x00Secret"), jpegPart(0xE2, "ICC_PROFILE\x00\x01\x02"+string(profile[:200])),
		jpegPart(0xE2, "ICC_PROFILE\x00\x02\x02"+string(profile[200:])), jpegPart(0xFE, "SecretComment"),
		// Adobe's note, saying that the colors are stored the usual way.
		jpegPart(0xEE, "Adobe\x00\x64\x00\x00\x00\x00\x01Secret"))...)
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
	pngPhoto := slices.Insert(encoded.Bytes(), 33, slices.Concat(pngPart("iCCP", packPNGProfile("SecretScreen", profile)),
		pngPart("acTL", "\x00\x00\x00\x02\x00\x00\x00\x00"), pngPart("tEXt", "SecretComment"))...)
	// Some programs put the note about which way up it goes after the picture.
	pngPhoto = slices.Insert(pngPhoto, len(pngPhoto)-12, slices.Concat(
		pngPart("fdAT", "SecretFrame"), pngPart("eXIf", string(orientationNote(6))+"SecretPlace"))...)
	pngPhoto = append(pngPhoto, "SecretTrailer"...)

	webpPhoto, err := base64.StdEncoding.DecodeString(detailedWebP)
	if err != nil {
		t.Fatal(err)
	}
	webpPhoto[20] |= 0x20 // It has a color profile.
	webpPhoto = slices.Insert(webpPhoto, 30, append(binary.LittleEndian.AppendUint32([]byte("ICCP"), uint32(len(profile))), profile...)...)
	binary.LittleEndian.PutUint32(webpPhoto[4:], uint32(len(webpPhoto)-8))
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
	profile := plainColorProfile(screenProfile())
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
			if photoOrientation(clean) != 6 || !bytes.Contains(clean, append([]byte("ICC_PROFILE\x00\x01\x01"), profile...)) {
				t.Error("jpeg lost which way up it goes, or its colors")
			}
			if !bytes.HasPrefix(clean, []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00\x01\x02\x01\x00\x48\x00\x48\x00\x00\xff\xe1")) {
				t.Errorf("jpeg has a thumbnail, or its parts are out of order: %x", clean[:24])
			}
		case "png":
			// Browsers only turn the photo when the note comes before the picture.
			note := bytes.Index(clean, append([]byte("eXIf"), orientationNote(6)...))
			if note < 0 || note > bytes.Index(clean, []byte("IDAT")) {
				t.Error("png lost which way up it goes")
			}
			// The profile is compressed, so a search for the hidden detail misses it.
			if !bytes.Contains(clean, []byte("iCCP"+packPNGProfile("Colors", profile))) || bytes.Contains(clean, []byte("fdAT")) {
				t.Error("png lost its colors, or kept further frames")
			}
		case "webp":
			if !bytes.HasSuffix(clean, orientationNote(6)) || clean[20] != 0x28 || !bytes.Contains(clean, profile) || int(binary.LittleEndian.Uint32(clean[4:])) != len(clean)-8 {
				t.Errorf("webp lost which way up it goes: %x", clean)
			}
		}
		if _, err := withoutHiddenDetails(clean[:len(clean)-3], format); err == nil {
			t.Errorf("%s: a cut-off file was accepted", format)
		}
	}
}

func TestAnimatedWebPIsRefused(t *testing.T) {
	photo := detailedPhotos(t)["webp"]
	photo[20] |= 0x02
	if _, err := withoutHiddenDetails(photo, "webp"); !errors.Is(err, errPhotoMoves) {
		t.Errorf("an animated photo gave %v", err)
	}
}

func TestColorProfilesThatCannotBeRewrittenAreLeftOut(t *testing.T) {
	printer := screenProfile()
	copy(printer[16:], "CMYK")
	outside := screenProfile()
	binary.BigEndian.PutUint32(outside[136:], 0xFFFFFFF0)
	for name, profile := range map[string][]byte{"printer": printer, "damaged": outside, "cut off": screenProfile()[:140], "empty": nil} {
		if got := plainColorProfile(profile); got != nil {
			t.Errorf("%s profile became %x", name, got)
		}
	}
}

// Whatever a file holds, cleaning must not crash, and a cleaned file must stay
// the same when it is cleaned again, as happens when an export is imported.
func FuzzHiddenPhotoDetails(f *testing.F) {
	for format, photo := range detailedPhotos(f) {
		f.Add(photo, format)
		for length := 0; length < len(photo); length += 7 {
			f.Add(photo[:length], format)
		}
	}
	f.Fuzz(func(t *testing.T, photo []byte, format string) {
		clean, err := withoutHiddenDetails(photo, format)
		if err != nil {
			return
		}
		if again, err := withoutHiddenDetails(clean, format); err != nil || !bytes.Equal(again, clean) {
			t.Errorf("cleaning twice gives a different file: %v", err)
		}
	})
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
