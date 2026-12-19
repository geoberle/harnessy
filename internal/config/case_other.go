//go:build !darwin

package config

import (
	"os"
	"path/filepath"
	"strings"
)

// Probe an existing entry without creating a test file or assuming
// that the parent of a mount has the same case rules.
func probeDir(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer f.Close()
	for {
		names, err := f.Readdirnames(1)
		if err != nil {
			return false
		}
		if insensitive, ok := probeCase(dir, names[0]); ok {
			return insensitive
		}
	}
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
