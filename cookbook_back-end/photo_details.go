package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
)

var errPhotoStructure = errors.New("photo file is damaged")

// withoutHiddenDetails returns a photo file without what cameras and editors
// tuck into it: where and when it was taken, the device, captions, thumbnails
// and further pictures. It keeps only known parts, so an unknown one is dropped.
// The picture itself, its colors and which way up it goes stay the same. Every
// photo passes through here before it is stored.
func withoutHiddenDetails(data []byte, format string) ([]byte, error) {
	switch format {
	case "jpeg":
		return cleanJPEG(data)
	case "png":
		return cleanPNG(data)
	case "webp":
		return cleanWebP(data)
	}
	return nil, errPhotoStructure
}

func cleanJPEG(data []byte) ([]byte, error) {
	if len(data) < 2 || data[0] != 0xFF || data[1] != 0xD8 {
		return nil, errPhotoStructure
	}
	out := append(make([]byte, 0, len(data)), 0xFF, 0xD8)
	if orientation := photoOrientation(data); orientation != 1 {
		note := append([]byte("Exif\x00\x00"), orientationNote(orientation)...)
		out = binary.BigEndian.AppendUint16(append(out, 0xFF, 0xE1), uint16(len(note)+2))
		out = append(out, note...)
	}
	for at := 2; ; {
		for at+1 < len(data) && data[at] == 0xFF && data[at+1] == 0xFF {
			at++ // Any number of FF bytes may come before a marker.
		}
		if at+2 > len(data) || data[at] != 0xFF {
			return nil, errPhotoStructure
		}
		marker := data[at+1]
		if marker == 0xD9 {
			// The picture ends here. Phones may add more pictures after it.
			return append(out, 0xFF, 0xD9), nil
		}
		if at+4 > len(data) {
			return nil, errPhotoStructure
		}
		length := int(binary.BigEndian.Uint16(data[at+2:]))
		end := at + 2 + length
		if length < 2 || end > len(data) {
			return nil, errPhotoStructure
		}
		if marker == 0xDA {
			// Compressed picture data follows, up to the next real marker.
			for end+1 < len(data) && (data[end] != 0xFF || data[end+1] == 0 || data[end+1] == 0xFF || data[end+1] >= 0xD0 && data[end+1] <= 0xD7) {
				end++
			}
			if end+1 >= len(data) {
				return nil, errPhotoStructure
			}
		}
		if keepJPEGPart(marker, data[at+4:end]) {
			out = append(out, data[at:end]...)
		}
		at = end
	}
}

func keepJPEGPart(marker byte, content []byte) bool {
	switch {
	case marker == 0xE0:
		return bytes.HasPrefix(content, []byte("JFIF\x00"))
	case marker == 0xE2:
		return bytes.HasPrefix(content, []byte("ICC_PROFILE\x00"))
	case marker == 0xEE:
		return bytes.HasPrefix(content, []byte("Adobe"))
	case marker >= 0xE0 && marker <= 0xEF, marker == 0xFE:
		return false
	}
	return marker >= 0xC0 && marker <= 0xDF
}

func cleanPNG(data []byte) ([]byte, error) {
	const signature = "\x89PNG\r\n\x1a\n"
	if !bytes.HasPrefix(data, []byte(signature)) {
		return nil, errPhotoStructure
	}
	out := append(make([]byte, 0, len(data)), signature...)
	orientation := 1
	for rest := data[len(signature):]; len(rest) >= 12; {
		size := int64(binary.BigEndian.Uint32(rest)) + 12
		if size > int64(len(rest)) {
			return nil, errPhotoStructure
		}
		switch string(rest[4:8]) {
		case "eXIf":
			orientation = exifOrientation(rest[8 : size-4])
		case "IEND":
			if orientation != 1 {
				note := append([]byte("eXIf"), orientationNote(orientation)...)
				out = append(binary.BigEndian.AppendUint32(out, uint32(len(note)-4)), note...)
				out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(note))
			}
			return append(out, rest[:size]...), nil
		case "IHDR", "PLTE", "IDAT", "tRNS", "gAMA", "cHRM", "sRGB", "iCCP", "cICP", "sBIT", "bKGD", "pHYs", "acTL", "fcTL", "fdAT":
			out = append(out, rest[:size]...)
		}
		rest = rest[size:]
	}
	return nil, errPhotoStructure
}

func cleanWebP(data []byte) ([]byte, error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return nil, errPhotoStructure
	}
	total := int64(binary.LittleEndian.Uint32(data[4:])) + 8
	if total < 12 || total > int64(len(data)) {
		return nil, errPhotoStructure
	}
	out := append(make([]byte, 0, len(data)), data[:12]...)
	flags, orientation := -1, 1
	for rest := data[12:total]; len(rest) >= 8; {
		size := int64(binary.LittleEndian.Uint32(rest[4:]))
		padded := 8 + size + size%2
		if padded > int64(len(rest)) {
			return nil, errPhotoStructure
		}
		switch string(rest[:4]) {
		case "VP8X":
			if size < 10 {
				return nil, errPhotoStructure
			}
			flags = len(out) + 8
			out = append(out, rest[:padded]...)
		case "VP8 ", "VP8L", "ALPH", "ANIM", "ANMF", "ICCP":
			out = append(out, rest[:padded]...)
		case "EXIF":
			orientation = exifOrientation(bytes.TrimPrefix(rest[8:8+size], []byte("Exif\x00\x00")))
		}
		rest = rest[padded:]
	}
	if flags >= 0 {
		const hasXMP, hasEXIF = 0x04, 0x08
		out[flags] &^= hasXMP | hasEXIF
		if orientation != 1 {
			out[flags] |= hasEXIF
			note := orientationNote(orientation)
			out = binary.LittleEndian.AppendUint32(append(out, "EXIF"...), uint32(len(note)))
			out = append(out, note...)
		}
	}
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	return out, nil
}

// orientationNote is EXIF data that says which way up a photo goes and nothing else.
func orientationNote(orientation int) []byte {
	return []byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00" + string(rune(orientation)) + "\x00\x00\x00\x00\x00\x00")
}
