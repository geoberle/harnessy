//go:build !darwin

package config

import (
	"os"
	"path/filepath"
	"strings"
)

// Probe an existing ancestor with alternate case without creating a file.
func caseInsensitive(dir string) bool {
	for parent := filepath.Dir(dir); parent != dir; parent = filepath.Dir(dir) {
		name := filepath.Base(dir)
		alt := strings.ToLower(name)
		if alt == name {
			alt = strings.ToUpper(name)
		}
		if alt != name {
			info, err := os.Lstat(dir)
			other, otherErr := os.Lstat(filepath.Join(parent, alt))
			return err == nil && otherErr == nil && os.SameFile(info, other)
		}
		dir = parent
	}
	return false
}
