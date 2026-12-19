//go:build !darwin

package config

import (
	"os"
	"path/filepath"
	"strings"
)

// Probe a name inside the directory, since it may be a mount point.
// For an empty directory, fall back to the nearest usable ancestor.
func caseInsensitive(dir string) bool {
	if f, err := os.Open(dir); err == nil {
		defer f.Close()
		for {
			names, err := f.Readdirnames(1)
			if err != nil {
				break
			}
			if insensitive, ok := probeCase(dir, names[0]); ok {
				return insensitive
			}
		}
	}
	for parent := filepath.Dir(dir); parent != dir; parent = filepath.Dir(dir) {
		if insensitive, ok := probeCase(parent, filepath.Base(dir)); ok {
			return insensitive
		}
		dir = parent
	}
	return false
}

func probeCase(dir, name string) (insensitive, ok bool) {
	alt := strings.ToLower(name)
	if alt == name {
		alt = strings.ToUpper(name)
	}
	if alt == name {
		return false, false
	}
	info, err := os.Lstat(filepath.Join(dir, name))
	if err != nil {
		return false, false
	}
	other, err := os.Lstat(filepath.Join(dir, alt))
	return err == nil && os.SameFile(info, other), true
}
