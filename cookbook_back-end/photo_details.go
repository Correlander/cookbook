package main

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"slices"
)

var (
	errPhotoStructure = errors.New("photo file is damaged")
	errPhotoMoves     = errors.New("photo is animated")
)

// withoutHiddenDetails returns a photo file without what cameras and editors
// tuck into it: where and when it was taken, the device, captions, thumbnails
// and further pictures. Color profiles are rewritten without names. It keeps only known parts, so an unknown one is dropped.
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
	part := func(marker byte, content []byte) []byte {
		return append(binary.BigEndian.AppendUint16([]byte{0xFF, marker}, uint16(len(content)+2)), content...)
	}
	// The parts about the picture are written anew, then the picture is copied.
	var header, adobe, profile []byte
	picture := make([]byte, 0, len(data))
	for at := 2; ; {
		for at+1 < len(data) && data[at] == 0xFF && data[at+1] == 0xFF {
			at++ // Any number of FF bytes may come before a marker.
		}
		if at+2 > len(data) || data[at] != 0xFF {
			return nil, errPhotoStructure
		}
		marker := data[at+1]
		if marker == 0xD9 {
			break // The picture ends here. Phones may add more pictures after it.
		}
		if at+4 > len(data) {
			return nil, errPhotoStructure
		}
		length := int(binary.BigEndian.Uint16(data[at+2:]))
		end := at + 2 + length
		if length < 2 || end > len(data) {
			return nil, errPhotoStructure
		}
		content := data[at+4 : end]
		if marker == 0xDA {
			// Compressed picture data follows, up to the next real marker.
			for end+1 < len(data) && (data[end] != 0xFF || data[end+1] == 0 || data[end+1] == 0xFF || data[end+1] >= 0xD0 && data[end+1] <= 0xD7) {
				end++
			}
			if end+1 >= len(data) {
				return nil, errPhotoStructure
			}
		}
		switch marker {
		case 0xE0:
			if bytes.HasPrefix(content, []byte("JFIF\x00")) && len(content) >= 14 {
				// The last two bytes are the size of a thumbnail, which would follow.
				header = part(marker, append(bytes.Clone(content[:12]), 0, 0))
			}
		case 0xE2:
			if piece, found := bytes.CutPrefix(content, []byte("ICC_PROFILE\x00")); found && len(piece) > 2 {
				profile = append(profile, piece[2:]...) // After its number and the count.
			}
		case 0xEE:
			if bytes.HasPrefix(content, []byte("Adobe")) && len(content) >= 12 {
				adobe = part(marker, content[:12]) // Says how colors are stored.
			}
		case 0xC0, 0xC1, 0xC2, 0xC4, 0xDA, 0xDB, 0xDD:
			picture = append(picture, data[at:end]...)
		}
		at = end
	}
	if orientation := photoOrientation(data); orientation != 1 {
		header = append(header, part(0xE1, append([]byte("Exif\x00\x00"), orientationNote(orientation)...))...)
	}
	if profile = plainColorProfile(profile); profile != nil {
		header = append(header, part(0xE2, append([]byte("ICC_PROFILE\x00\x01\x01"), profile...))...)
	}
	return slices.Concat([]byte{0xFF, 0xD8}, header, adobe, picture, []byte{0xFF, 0xD9}), nil
}

func cleanPNG(data []byte) ([]byte, error) {
	const signature = "\x89PNG\r\n\x1a\n"
	if !bytes.HasPrefix(data, []byte(signature)) {
		return nil, errPhotoStructure
	}
	part := func(kind string, content []byte) []byte {
		named := append([]byte(kind), content...)
		return binary.BigEndian.AppendUint32(append(binary.BigEndian.AppendUint32(nil, uint32(len(content))), named...), crc32.ChecksumIEEE(named))
	}
	var header, note []byte
	seenProfile := false
	picture := make([]byte, 0, len(data))
	for rest := data[len(signature):]; len(rest) >= 12; {
		size := int64(binary.BigEndian.Uint32(rest)) + 12
		if size > int64(len(rest)) {
			return nil, errPhotoStructure
		}
		content := rest[8 : size-4]
		switch string(rest[4:8]) {
		case "IHDR":
			header = rest[:size]
		case "eXIf":
			if orientation := exifOrientation(content); orientation != 1 {
				note = part("eXIf", orientationNote(orientation))
			}
		case "iCCP":
			// Only the first counts. Unpacking many would keep the server busy.
			if seenProfile {
				break
			}
			seenProfile = true
			if profile := unpackPNGProfile(content); profile != nil {
				var packed bytes.Buffer
				packed.WriteString("Colors\x00\x00")
				writer := zlib.NewWriter(&packed)
				_, _ = writer.Write(profile)
				_ = writer.Close()
				picture = append(picture, part("iCCP", packed.Bytes())...)
			}
		case "IEND":
			// Browsers ignore the note about which way up it goes after the picture.
			return slices.Concat([]byte(signature), header, note, picture, part("IEND", nil)), nil
		// An animated PNG becomes a still one, because its further frames are left out.
		case "PLTE", "IDAT", "tRNS", "gAMA", "cHRM", "sRGB", "cICP":
			picture = append(picture, rest[:size]...)
		}
		rest = rest[size:]
	}
	return nil, errPhotoStructure
}

// unpackPNGProfile reads a color profile, which PNG stores compressed after a name.
func unpackPNGProfile(content []byte) []byte {
	_, packed, found := bytes.Cut(content, []byte{0})
	if !found || len(packed) < 1 {
		return nil
	}
	reader, err := zlib.NewReader(bytes.NewReader(packed[1:]))
	if err != nil {
		return nil
	}
	profile, err := io.ReadAll(io.LimitReader(reader, maxRecipeImageBytes))
	if err != nil {
		return nil
	}
	return plainColorProfile(profile)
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
	add := func(kind string, content []byte) {
		out = append(binary.LittleEndian.AppendUint32(append(out, kind...), uint32(len(content))), content...)
		if len(content)%2 == 1 {
			out = append(out, 0)
		}
	}
	const moves, hasXMP, hasEXIF, hasProfile = 0x02, 0x04, 0x08, 0x20
	flags, orientation, pictures := -1, 1, 0
	for rest := data[12:total]; len(rest) >= 8; {
		size := int64(binary.LittleEndian.Uint32(rest[4:]))
		padded := 8 + size + size%2
		if padded > int64(len(rest)) {
			return nil, errPhotoStructure
		}
		kind, content := string(rest[:4]), rest[8:8+size]
		switch kind {
		case "VP8X":
			if size != 10 || flags >= 0 {
				return nil, errPhotoStructure
			}
			if content[0]&moves != 0 {
				return nil, errPhotoMoves
			}
			flags = len(out) + 8
			add(kind, content)
			out[flags] &^= hasXMP | hasEXIF | hasProfile
		case "ICCP":
			if profile := plainColorProfile(content); profile != nil && flags >= 0 {
				out[flags] |= hasProfile
				add(kind, profile)
			}
		case "VP8 ", "VP8L":
			pictures++
			add(kind, content)
		case "ALPH":
			add(kind, content)
		case "EXIF":
			orientation = exifOrientation(bytes.TrimPrefix(content, []byte("Exif\x00\x00")))
		}
		rest = rest[padded:]
	}
	if pictures != 1 {
		return nil, errPhotoStructure
	}
	if flags >= 0 && orientation != 1 {
		out[flags] |= hasEXIF
		add("EXIF", orientationNote(orientation))
	}
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	return out, nil
}

// plainColorProfile rewrites a color profile (ICC) with only the numbers that
// turn a photo's values into colors. Profiles also name the screen or camera
// they were made for, sometimes with its serial number, and when. It returns
// nil for a profile that works another way, such as a printer's; browsers then
// show the photo in standard colors.
func plainColorProfile(profile []byte) []byte {
	const headerSize = 128
	if len(profile) < headerSize+4 || string(profile[36:40]) != "acsp" {
		return nil
	}
	tags := map[string][]byte{}
	entries := profile[headerSize+4:]
	for range min(binary.BigEndian.Uint32(profile[headerSize:]), 100) {
		if len(entries) < 12 {
			return nil
		}
		start, size := uint64(binary.BigEndian.Uint32(entries[4:])), uint64(binary.BigEndian.Uint32(entries[8:]))
		if start+size > uint64(len(profile)) {
			return nil
		}
		tags[string(entries[:4])] = profile[start : start+size]
		entries = entries[12:]
	}
	needed := []string{"rXYZ", "gXYZ", "bXYZ", "rTRC", "gTRC", "bTRC"}
	if string(profile[16:20]) == "GRAY" {
		needed = []string{"kTRC"}
	} else if string(profile[16:20]) != "RGB " {
		return nil
	}
	for _, name := range needed {
		if len(tags[name]) == 0 {
			return nil
		}
	}
	// A valid profile has a name and a copyright line, so these say nothing.
	tags["desc"] = []byte("desc\x00\x00\x00\x00\x00\x00\x00\x07Colors\x00" + string(make([]byte, 78)))
	tags["cprt"] = []byte("text\x00\x00\x00\x00None\x00")
	if profile[8] >= 4 { // Version 4 writes text in another way.
		tags["desc"] = []byte("mluc\x00\x00\x00\x00\x00\x00\x00\x01\x00\x00\x00\x0cenUS\x00\x00\x00\x02\x00\x00\x00\x1c\x00C")
		tags["cprt"] = tags["desc"]
	}
	names := append([]string{"desc", "cprt"}, needed...)
	for _, name := range []string{"wtpt", "chad", "cicp"} {
		if len(tags[name]) > 0 {
			names = append(names, name)
		}
	}

	// Of the header, only the version, the kind of profile and how to apply it stay.
	out, valuesStart := make([]byte, headerSize), headerSize+4+12*len(names)
	copy(out[8:24], profile[8:24])
	copy(out[36:40], "acsp")
	copy(out[64:80], profile[64:80])
	out = binary.BigEndian.AppendUint32(out, uint32(len(names)))
	var values []byte
	for _, name := range names {
		out = binary.BigEndian.AppendUint32(append(out, name...), uint32(valuesStart+len(values)))
		out = binary.BigEndian.AppendUint32(out, uint32(len(tags[name])))
		values = append(values, tags[name]...)
		values = append(values, make([]byte, -len(values)&3)...) // Each starts at a multiple of 4.
	}
	out = append(out, values...)
	if len(out) > 60_000 { // The most that fits in one part of a JPEG, roughly.
		return nil
	}
	binary.BigEndian.PutUint32(out, uint32(len(out)))
	return out
}

// orientationNote is EXIF data that says which way up a photo goes and nothing else.
func orientationNote(orientation int) []byte {
	return []byte("MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00" + string(rune(orientation)) + "\x00\x00\x00\x00\x00\x00")
}
