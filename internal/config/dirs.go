package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// StateDir holds rollout records and backups.
func StateDir(home string) string {
	return filepath.Join(home, ".local", "state", "harnessy")
}

type directory struct {
	label, path, resolved  string
	allowChildren, harness bool
}

func (d directory) check(current directory) error {
	dir := current.path
	switch {
	case dir == d.path || current.resolved == d.resolved:
		if d.harness {
			return fmt.Errorf("%s is also the %s", dir, d.label)
		}
		return fmt.Errorf("%s is the %s", dir, d.label)
	case within(d.path, dir) || within(d.resolved, current.resolved):
		return fmt.Errorf("%s contains the %s %s", dir, d.label, d.path)
	case !d.allowChildren && (within(dir, d.path) || within(current.resolved, d.resolved)):
		return fmt.Errorf("%s is inside the %s %s", dir, d.label, d.path)
	}
	return nil
}

// within reports whether path is parent or below it, comparing cleaned
// absolute paths without resolving symlinks.
func within(path, parent string) bool {
	rel, err := filepath.Rel(parent, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// resolveDir follows links even when their targets don't exist yet.
// Keep the original spelling for rollout and diagnostics.
func resolveDir(path string) (string, error) {
	const root = string(filepath.Separator)
	dir := root
	links := 0
	for len(path) > 0 {
		var part string
		part, path, _ = strings.Cut(path, root)
		if len(part) == 0 || part == "." {
			continue
		}
		next := filepath.Join(dir, part)
		info, err := os.Lstat(next)
		if os.IsNotExist(err) {
			suffix := filepath.Join(part, path)
			if caseInsensitive(dir) {
				suffix = strings.ToLower(suffix)
			}
			return filepath.Join(dir, suffix), nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink == 0 {
			if lower := strings.ToLower(part); lower != part {
				candidate := filepath.Join(dir, lower)
				if alt, err := os.Lstat(candidate); err == nil && os.SameFile(info, alt) {
					next = candidate
				}
			}
			dir = next
			continue
		}
		links++
		if links > 255 {
			return "", fmt.Errorf("too many symlinks at %s", next)
		}
		target, err := os.Readlink(next)
		if err != nil {
			return "", err
		}
		if filepath.IsAbs(target) {
			dir = root
		}
		path = target + root + path
	}
	return dir, nil
}
