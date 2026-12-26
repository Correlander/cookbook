package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"

	"golang.org/x/image/draw"
)

// shrunkPhotoSide is twice the size at which an embed shows the photo, for
// screens that pack two dots into each pixel.
const shrunkPhotoSide = 480

// shrinkPhoto returns a small JPEG without the original's hidden details, such
// as where it was taken.
func shrinkPhoto(data []byte) ([]byte, error) {
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	size := source.Bounds().Size()
	width, height := size.X, size.Y
	if longest := max(width, height); longest > shrunkPhotoSide {
		width, height = max(1, width*shrunkPhotoSide/longest), max(1, height*shrunkPhotoSide/longest)
	}
	small := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(small, small.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(small, small.Bounds(), source, source.Bounds(), draw.Over, nil)
	var out bytes.Buffer
	err = jpeg.Encode(&out, turnUpright(small, photoOrientation(data)), &jpeg.Options{Quality: 80})
	return out.Bytes(), err
}

// photoOrientation reads how a phone was held from a JPEG's EXIF data. Phones
// save photos sideways with a note to turn them, and Go ignores the note. It
// returns 1, for upright, when there is no such note.
func photoOrientation(data []byte) int {
	if len(data) < 2 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	for at := 2; at+4 <= len(data) && data[at] == 0xFF && data[at+1] != 0xDA; {
		end := at + 2 + int(binary.BigEndian.Uint16(data[at+2:]))
		if end > len(data) || end < at+4 {
			return 1
		}
		if exif, found := bytes.CutPrefix(data[at+4:end], []byte("Exif\x00\x00")); data[at+1] == 0xE1 && found {
			return exifOrientation(exif)
		}
		at = end
	}
	return 1
}

func exifOrientation(exif []byte) int {
	if len(exif) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if exif[0] == 'I' {
		order = binary.LittleEndian
	}
	start := int64(order.Uint32(exif[4:]))
	if start+2 > int64(len(exif)) {
		return 1
	}
	entries := exif[start+2:]
	for range order.Uint16(exif[start:]) {
		if len(entries) < 12 {
			return 1
		}
		if order.Uint16(entries) == 0x0112 {
			if value := int(order.Uint16(entries[8:])); value >= 1 && value <= 8 {
				return value
			}
			return 1
		}
		entries = entries[12:]
	}
	return 1
}

// turnUpright applies an EXIF orientation. From 5 up, the photo lies on its side.
func turnUpright(source *image.RGBA, orientation int) *image.RGBA {
	if orientation == 1 {
		return source
	}
	width, height := source.Rect.Dx(), source.Rect.Dy()
	result := image.NewRGBA(image.Rect(0, 0, width, height))
	if orientation >= 5 {
		result = image.NewRGBA(image.Rect(0, 0, height, width))
	}
	for y := range height {
		for x := range width {
			toX, toY := x, y
			switch orientation {
			case 2:
				toX = width - 1 - x
			case 3:
				toX, toY = width-1-x, height-1-y
			case 4:
				toY = height - 1 - y
			case 5:
				toX, toY = y, x
			case 6:
				toX, toY = height-1-y, x
			case 7:
				toX, toY = height-1-y, width-1-x
			case 8:
				toX, toY = y, width-1-x
			}
			result.SetRGBA(toX, toY, source.RGBAAt(x, y))
		}
	}
	return result
}
