package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// smallWebP is a photo of two by two pixels, as Cookbook stores them.
const smallWebP = "UklGRjwAAABXRUJQVlA4IDAAAADwAQCdASoCAAIAAUAmJaACdLoB+AAETAAA/u7T3/5SrwWN0ef/VofLQ+Wh+3YAAAA="

// iphoneHEIC is a flat picture in the format and the wider range of colors
// (Display P3) that iPhones use. Its color in standard values is 216, 81, 49.
const iphoneHEIC = "AAAAHGZ0eXBoZWljAAAAAG1pZjFoZWljbWlhZgAAA35tZXRhAAAAAAAAACFoZGxyAAAAAAAAAABwaWN0AAAAAAAAAAAAAAAAAAAAAA5waXRtAAAAAAABAAAAImlsb2MAAAAAREAAAQABAAAAAAOiAAEAAAAAAAAAHgAAACNpaW5mAAAAAAABAAAAFWluZmUCAAAAAAEAAGh2YzEAAAAC/mlwcnAAAALeaXBjbwAAAHZodmNDAQNwAAAAAAAAAAAAHvAA/P34+AAADwMgAAEAGEABDAH//wNwAAADAJAAAAMAAAMAHroCQCEAAQAqQgEBA3AAAAMAkAAAAwAAAwAeoCCBBZbq5Ka5uAhoMCAAAAMAIAAAAwAhIgABAAZEAcFzwIkAAAAUaXNwZQAAAAAAAABAAAAAQAAAAChjbGFwAAAAQAAAAAEAAAAwAAAAAQAAAAAAAAAC////8AAAAAIAAAIUY29scnByb2YAAAIIAAAAAAQwAABtbnRyUkdCIFhZWiAH4AABAAEAAAAAAABhY3NwAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAQAA9tYAAQAAAADTLQAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAlkZXNjAAAA8AAAAGRyWFlaAAABVAAAABRnWFlaAAABaAAAABRiWFlaAAABfAAAABR3dHB0AAABkAAAABRyVFJDAAABpAAAAChnVFJDAAABpAAAAChiVFJDAAABpAAAAChjcHJ0AAABzAAAADxtbHVjAAAAAAAAAAEAAAAMZW5VUwAAAEYAAAAcAEQAaQBzAHAAbABhAHkAIABQADMAIABHAGEAbQB1AHQAIAB3AGkAdABoACAAcwBSAEcAQgAgAFQAcgBhAG4AcwBmAGUAcgAAWFlaIAAAAAAAAIPeAAA9vv///7tYWVogAAAAAAAASr4AALE2AAAKuVhZWiAAAAAAAAAoOwAAEQwAAMjNWFlaIAAAAAAAAPbWAAEAAAAA0y1wYXJhAAAAAAAEAAAAAmZmAADypwAADVkAABPQAAAKWwAAAAAAAAAAbWx1YwAAAAAAAAABAAAADGVuVVMAAAAgAAAAHABHAG8AbwBnAGwAZQAgAEkAbgBjAC4AIAAyADAAMQA2AAAAEHBpeGkAAAAAAwgICAAAABhpcG1hAAAAAAAAAAEAAQWBAoMEBQAAACZtZGF0AAAAGigBrwngOSMkv//f4///kW7kPy6RK1Y6nc/A"

func fromBase64(t *testing.T, text string) []byte {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(text)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func convertedPhoto(t *testing.T, data []byte, side int) image.Image {
	t.Helper()
	photo, err := convertPhoto(t.Context(), data, side)
	if err != nil {
		t.Fatal(err)
	}
	expectOnlyThePicture(t, photo)
	return readWebP(t, photo)
}

func readWebP(t *testing.T, photo []byte) image.Image {
	t.Helper()
	from, to := filepath.Join(t.TempDir(), "photo.webp"), filepath.Join(t.TempDir(), "photo.png")
	if err := os.WriteFile(from, photo, 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("vips", "copy", from, to).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, output)
	}
	file, err := os.Open(to)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	picture, err := png.Decode(file)
	if err != nil {
		t.Fatal(err)
	}
	return picture
}

// expectOnlyThePicture looks at the parts of a WebP file, so that it also
// notices details that are compressed or that no test thought of.
func expectOnlyThePicture(t *testing.T, photo []byte) {
	t.Helper()
	if len(photo) < 12 || string(photo[:4]) != "RIFF" || string(photo[8:12]) != "WEBP" {
		t.Fatalf("not a WebP file: %.40x", photo)
	}
	for rest := photo[12:]; len(rest) >= 8; {
		if kind := string(rest[:4]); !slices.Contains([]string{"VP8 ", "VP8L", "VP8X", "ALPH"}, kind) {
			t.Errorf("the stored photo has a %q part", kind)
		}
		size := int(binary.LittleEndian.Uint32(rest[4:]))
		rest = rest[min(len(rest), 8+size+size%2):]
	}
}

// photoWithHiddenDetails is a phone photo, held sideways, with a preview, a
// place and a comment in it, and a second picture after it.
func photoWithHiddenDetails(t *testing.T) []byte {
	t.Helper()
	part := func(marker byte, content string) []byte {
		return append(binary.BigEndian.AppendUint16([]byte{0xFF, marker}, uint16(len(content)+2)), content...)
	}
	photo := slices.Insert(phonePhoto(t, 40, 20, 6), 2, slices.Concat(
		part(0xE0, "JFIF\x00\x01\x02\x01\x00\x48\x00\x48\x02\x01Secret"),
		part(0xE1, "http://ns.adobe.com/xap/1.0/\x00<x>SecretPlace</x>"), part(0xFE, "SecretComment"))...)
	return append(photo, "SecretSecondPicture"...)
}

func TestPhotosComeOutUprightWithOnlyThePicture(t *testing.T) {
	// Where the red side, stored on the left, belongs for each way of holding a phone.
	for orientation, red := range map[int]image.Point{
		1: {5, 15}, 2: {55, 15}, 3: {55, 15}, 4: {5, 15}, 5: {15, 5}, 6: {15, 5}, 7: {15, 55}, 8: {15, 55},
	} {
		picture := convertedPhoto(t, phonePhoto(t, 60, 30, orientation), storedPhotoSide)
		if r, _, b, _ := picture.At(red.X, red.Y).RGBA(); r < 0xC000 || b > 0x4000 {
			t.Errorf("orientation %d: red=%x blue=%x at %v", orientation, r, b, red)
		}
	}
	if size := convertedPhoto(t, photoWithHiddenDetails(t), storedPhotoSide).Bounds().Size(); size != image.Pt(20, 40) {
		t.Errorf("size = %v", size)
	}
}

func TestIPhonePhotosKeepTheirColors(t *testing.T) {
	r, g, b, _ := convertedPhoto(t, fromBase64(t, iphoneHEIC), storedPhotoSide).At(20, 20).RGBA()
	for i, want := range []int{216, 81, 49} {
		if got := int([]uint32{r, g, b}[i] >> 8); got < want-4 || got > want+4 {
			t.Errorf("color %d, %d, %d", r>>8, g>>8, b>>8)
		}
	}
}

func TestLargePhotosAreShrunkAndTransparencyStays(t *testing.T) {
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, image.NewNRGBA(image.Rect(0, 0, 3000, 1500))); err != nil {
		t.Fatal(err)
	}
	picture := convertedPhoto(t, encoded.Bytes(), storedPhotoSide)
	if _, _, _, alpha := picture.At(5, 5).RGBA(); alpha != 0 || picture.Bounds().Size() != image.Pt(2400, 1200) {
		t.Errorf("alpha=%d size=%v", alpha, picture.Bounds().Size())
	}
}

func TestFilesThatAreNotGoodPhotosAreRefused(t *testing.T) {
	var huge bytes.Buffer
	if err := png.Encode(&huge, image.NewGray(image.Rect(0, 0, 10_000, 6_401))); err != nil {
		t.Fatal(err)
	}
	photo := phonePhoto(t, 400, 300, 1)
	for name, test := range map[string]struct {
		data []byte
		want error
	}{
		"text":    {[]byte("not a photo"), errPhotoType},
		"drawing": {[]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="9" height="9"/>`), errPhotoType},
		"huge":    {huge.Bytes(), errPhotoTooLarge},
		"cut off": {photo[:len(photo)/2], errPhotoDamaged},
	} {
		if _, err := convertPhoto(t.Context(), test.data, storedPhotoSide); !errors.Is(err, test.want) {
			t.Errorf("%s: %v, want %v", name, err, test.want)
		}
	}
}

func TestMissingLibvipsIsReported(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if _, err := convertPhoto(t.Context(), phonePhoto(t, 8, 8, 1), storedPhotoSide); !errors.Is(err, errNoPhotoTool) {
		t.Errorf("err = %v", err)
	}
}

func TestAnUploadStopsWaitingWhenThePersonLeaves(t *testing.T) {
	photoTurn <- struct{}{} // Another photo is being opened.
	defer func() { <-photoTurn }()
	ctx, leave := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer leave()
	if _, err := convertPhoto(ctx, phonePhoto(t, 8, 8, 1), storedPhotoSide); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v", err)
	}
}

func TestImportKeepsPlainPhotosAsTheyAre(t *testing.T) {
	plain := fromBase64(t, smallWebP)
	if got, err := importedPhoto(t.Context(), plain); err != nil || !bytes.Equal(got, plain) {
		t.Errorf("a plain photo was drawn again: %v", err)
	}
	// Whatever follows the picture could be a hidden detail.
	extra := append(bytes.Clone(plain), "EXIF\x06\x00\x00\x00Secret"...)
	binary.LittleEndian.PutUint32(extra[4:], uint32(len(extra)-8))
	got, err := importedPhoto(t.Context(), extra)
	if err != nil {
		t.Fatal(err)
	}
	expectOnlyThePicture(t, got)
}

func TestUploadedAndImportedPhotosAreStoredWithoutHiddenDetails(t *testing.T) {
	db, mediaDir := testDatabase(t), t.TempDir()
	mustExec(t, db, `INSERT INTO users(id,email,display_name,created_at) VALUES('owner','owner@example.test','Owner','now'),('relative','relative@example.test','Relative','now');
		INSERT INTO recipes(id,owner_id,creator_name,title,visibility,edit_policy,created_at,updated_at) VALUES('soup','owner','','Soup','private','owner_only','now','now')`)
	token, _, err := issueSession(db, "owner")
	if err != nil {
		t.Fatal(err)
	}
	photo := photoWithHiddenDetails(t)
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
		files, _ := filepath.Glob(filepath.Join(mediaDir, "*.webp"))
		if len(files) != want {
			t.Fatalf("stored photos = %v, want %d", files, want)
		}
		for _, file := range files {
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			expectOnlyThePicture(t, data)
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
