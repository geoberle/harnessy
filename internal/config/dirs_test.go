package config

import (
	"path/filepath"
	"testing"
)

func TestUnknownDirCase(t *testing.T) {
	// An empty directory gives the read-only probe no name to try.
	dir := t.TempDir()
	fold := probeFoldCase(dir)
	for _, tt := range []struct {
		name    string
		missing string
		overlap bool
	}{
		{"same", "work", true},
		{"nested", "work/sub", true},
		{"sibling", "workspace", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			first := directory{path: filepath.Join(dir, "Work")}
			second := directory{path: filepath.Join(dir, tt.missing)}
			for _, d := range []*directory{&first, &second} {
				if err := d.resolve(); err != nil {
					t.Fatal(err)
				}
				d.fold = fold
			}
			if err := first.check(second); (err != nil) != tt.overlap {
				t.Fatalf("want overlap %t, got %v", tt.overlap, err)
			}
		})
	}
}
