package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
)

type boundedArchiveBuffer struct {
	buffer bytes.Buffer
	limit  int64
}

func (b *boundedArchiveBuffer) Write(data []byte) (int, error) {
	if int64(b.buffer.Len())+int64(len(data)) > b.limit {
		return 0, errPortableExportTooLarge
	}
	return b.buffer.Write(data)
}

func buildPortableExportArchive(manifest []byte, mediaDir string, mediaNames []string) ([]byte, error) {
	return buildPortableExportArchiveWithLimits(manifest, mediaDir, mediaNames, maxImportBytes, maxImportManifestBytes, maxImportBytes)
}

func buildPortableExportArchiveWithLimits(manifest []byte, mediaDir string, mediaNames []string, archiveLimit, manifestLimit, decodedLimit int64) ([]byte, error) {
	if len(manifest) == 0 || int64(len(manifest)) > manifestLimit || archiveLimit < 1 || decodedLimit < 1 {
		return nil, errPortableExportTooLarge
	}
	var decodedSize int64 = int64(len(manifest))
	mediaSizes := make(map[string]int64, len(mediaNames))
	for _, name := range mediaNames {
		info, err := os.Stat(filepath.Join(mediaDir, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() < 0 || info.Size() > maxRecipeImageBytes {
			return nil, errors.New("portable export media is unavailable")
		}
		mediaSizes[name] = info.Size()
		decodedSize += info.Size()
	}
	if decodedSize > decodedLimit {
		return nil, errPortableExportTooLarge
	}
	output := &boundedArchiveBuffer{limit: archiveLimit}
	archive := zip.NewWriter(output)
	manifestFile, err := archive.Create("manifest.json")
	if err == nil {
		_, err = manifestFile.Write(manifest)
	}
	if err == nil {
		sort.Strings(mediaNames)
		for _, name := range mediaNames {
			var entry io.Writer
			entry, err = archive.Create("media/" + name)
			if err != nil {
				break
			}
			var file *os.File
			file, err = os.Open(filepath.Join(mediaDir, name))
			if err != nil {
				break
			}
			var copied int64
			copied, err = io.Copy(entry, io.LimitReader(file, mediaSizes[name]+1))
			closeErr := file.Close()
			if err == nil && copied != mediaSizes[name] {
				err = errors.New("portable export media changed while staging")
			}
			if err == nil && closeErr != nil {
				err = closeErr
			}
			if err != nil {
				break
			}
		}
	}
	closeErr := archive.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	if int64(output.buffer.Len()) > archiveLimit {
		return nil, errPortableExportTooLarge
	}
	return output.buffer.Bytes(), nil
}

func accumulatePortableArchiveSize(total, size, limit uint64) (uint64, bool) {
	if total > limit || size > limit-total {
		return total, false
	}
	return total + size, true
}
