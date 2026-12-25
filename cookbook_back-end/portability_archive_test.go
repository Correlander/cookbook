package main

import (
	"errors"
	"testing"
)

func TestExportArchiveStopsAtItsSizeLimits(t *testing.T) {
	manifest := []byte("data")
	archive, err := buildPortableExportArchiveWithLimits(manifest, "", nil, 4096, 4, 4)
	if err != nil {
		t.Fatal(err)
	}
	size := int64(len(archive))
	if _, err := buildPortableExportArchiveWithLimits(manifest, "", nil, size, 4, 4); err != nil {
		t.Fatalf("archive exactly at its limit: %v", err)
	}
	for name, limits := range map[string][3]int64{
		"whole archive": {size - 1, 4, 4},
		"manifest":      {4096, 3, 4},
		"contents":      {4096, 4, 3},
	} {
		if _, err := buildPortableExportArchiveWithLimits(manifest, "", nil, limits[0], limits[1], limits[2]); !errors.Is(err, errPortableExportTooLarge) {
			t.Errorf("%s one byte over its limit: %v", name, err)
		}
	}
}
