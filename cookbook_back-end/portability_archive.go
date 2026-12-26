package main

import (
	"archive/zip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
)

// boundedArchiveWriter refuses a write that would take the archive over limit.
type boundedArchiveWriter struct {
	output  io.Writer
	written int64
	limit   int64
}

func (b *boundedArchiveWriter) Write(data []byte) (int, error) {
	if b.written+int64(len(data)) > b.limit {
		return 0, errPortableExportTooLarge
	}
	n, err := b.output.Write(data)
	b.written += int64(n)
	return n, err
}

func writePortableExportArchive(output io.Writer, manifest []byte, mediaDir string, mediaNames []string) error {
	return writePortableExportArchiveWithLimits(output, manifest, mediaDir, mediaNames, maxPortableArchiveBytes, maxImportManifestBytes, maxImportBytes)
}

// writePortableExportArchiveWithLimits applies decodedLimit to everything except
// photos, which have their own limit.
func writePortableExportArchiveWithLimits(output io.Writer, manifest []byte, mediaDir string, mediaNames []string, archiveLimit, manifestLimit, decodedLimit int64) error {
	if len(manifest) == 0 || int64(len(manifest)) > manifestLimit || archiveLimit < 1 || decodedLimit < 1 {
		return errPortableExportTooLarge
	}
	decodedSize, mediaSize := int64(len(manifest)), int64(0)
	mediaSizes := make(map[string]int64, len(mediaNames))
	for _, name := range mediaNames {
		info, err := os.Stat(filepath.Join(mediaDir, name))
		if err != nil || !info.Mode().IsRegular() || info.Size() < 0 || info.Size() > maxStoredPhotoBytes {
			return errors.New("portable export media is unavailable")
		}
		mediaSizes[name] = info.Size()
		mediaSize += info.Size()
	}
	if decodedSize > decodedLimit || mediaSize > maxPortableMediaBytes {
		return errPortableExportTooLarge
	}
	archive := zip.NewWriter(&boundedArchiveWriter{output: output, limit: archiveLimit})
	manifestFile, err := archive.Create("manifest.json")
	if err == nil {
		_, err = manifestFile.Write(manifest)
	}
	if err == nil {
		sort.Strings(mediaNames)
		for _, name := range mediaNames {
			var entry io.Writer
			// Photos are already compressed.
			entry, err = archive.CreateHeader(&zip.FileHeader{Name: "media/" + name, Method: zip.Store})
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
	return err
}

func accumulatePortableArchiveSize(total, size, limit uint64) (uint64, bool) {
	if total > limit || size > limit-total {
		return total, false
	}
	return total + size, true
}
