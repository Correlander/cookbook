package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

const (
	maxPhotoUploadBytes = 25 << 20
	maxStoredPhotoBytes = 5 << 20
	maxPhotoPixels      = 64_000_000
	// storedPhotoSide is sharp on a large screen; embedPhotoSide is twice the
	// size at which an embed shows the photo, for screens that pack two dots
	// into each pixel.
	storedPhotoSide = 2400
	embedPhotoSide  = 480
)

var (
	errPhotoType     = errors.New("not a photo that libvips can read")
	errPhotoTooLarge = errors.New("photo has too many pixels")
	errPhotoDamaged  = errors.New("photo is damaged")
	errNoPhotoTool   = errors.New("libvips is not installed")

	photoSize = regexp.MustCompile(` (\d+)x(\d+) `)
	// Opening a large photo takes a lot of memory, so it happens one at a time.
	photoTurn = make(chan struct{}, 1)
)

// convertPhoto draws a photo again as an upright WebP in standard colors, at
// most side pixels wide and high. Because only the picture is carried over,
// nothing that a phone or editor hides in the file comes along: where and when
// it was taken, the device, captions, previews. libvips does the work, in its
// own process, so a hostile file can't reach the server's memory.
func convertPhoto(ctx context.Context, data []byte, side int) ([]byte, error) {
	select {
	case photoTurn <- struct{}{}:
		defer func() { <-photoTurn }()
	case <-ctx.Done(): // The person left while waiting.
		return nil, ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp("", "cookbook-photo-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	source, result := filepath.Join(dir, "source"), filepath.Join(dir, "result.webp")
	if err := os.WriteFile(source, data, 0600); err != nil {
		return nil, err
	}

	header, err := runPhotoTool(ctx, "vipsheader", source)
	if errors.Is(err, errNoPhotoTool) {
		return nil, err
	}
	size := photoSize.FindSubmatch(header)
	if err != nil || size == nil {
		return nil, errPhotoType
	}
	width, _ := strconv.Atoi(string(size[1]))
	height, _ := strconv.Atoi(string(size[2]))
	if width*height > maxPhotoPixels {
		return nil, errPhotoTooLarge
	}
	limit := strconv.Itoa(side)
	if _, err := runPhotoTool(ctx, "vips", "thumbnail", source, result+"[Q=85,keep=none]", limit,
		"--height", limit, "--size", "down", "--export-profile", "srgb", "--fail-on", "truncated"); err != nil {
		return nil, fmt.Errorf("%w: %w", errPhotoDamaged, err)
	}
	photo, err := os.ReadFile(result)
	if err == nil && len(photo) > maxStoredPhotoBytes {
		return nil, errPhotoTooLarge
	}
	return photo, err
}

func runPhotoTool(ctx context.Context, name string, args ...string) ([]byte, error) {
	command := exec.CommandContext(ctx, name, args...)
	// Leaves out the file types that libvips itself calls unsafe for uploads.
	command.Env = append(os.Environ(), "VIPS_BLOCK_UNTRUSTED=1")
	output, err := command.Output()
	if errors.Is(err, exec.ErrNotFound) {
		log.Printf("photos can't be saved: %s is missing; install libvips and its command line tools", name)
		return nil, errNoPhotoTool
	}
	return output, err
}

// importedPhoto returns a photo from an export as it should be stored. A WebP
// that holds only the picture has nothing to remove, so it is kept as it is:
// most photos that Cookbook exported are like that, and drawing thousands again
// would take long and cost quality.
func importedPhoto(ctx context.Context, data []byte) ([]byte, error) {
	if len(data) > 20 && string(data[:4]) == "RIFF" && string(data[8:16]) == "WEBPVP8 " {
		size := int64(binary.LittleEndian.Uint32(data[16:]))
		if 20+size+size%2 == int64(len(data)) && bytes.Equal(data[23:26], []byte{0x9d, 0x01, 0x2a}) {
			return data, nil
		}
	}
	return convertPhoto(ctx, data, storedPhotoSide)
}
