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
	label, path            string
	allowChildren, harness bool

	// Compare existing components by identity. Only the missing tail needs
	// the filesystem's rules for comparing names.
	base    os.FileInfo
	parents []os.FileInfo
	missing []string
	fold    bool
}

// CheckOverlap returns an error when dir equals, contains or sits inside
// other, named by label, by the rules that keep the dirs of one config dir
// apart. The error starts with dir.
func CheckOverlap(label, other, dir string) error {
	owned := directory{label: label, path: other}
	current := directory{path: dir}
	for _, d := range []*directory{&owned, &current} {
		if err := d.resolve(); err != nil {
			return err
		}
	}
	return owned.check(current)
}

func (d directory) check(current directory) error {
	dir := current.path
	switch {
	case dir == d.path || (os.SameFile(d.base, current.base) && len(d.missing) == len(current.missing) && d.hasPrefix(current)):
		if d.harness {
			return fmt.Errorf("%s is also the %s", dir, d.label)
		}
		return fmt.Errorf("%s is the %s", dir, d.label)
	case d.inside(current):
		return fmt.Errorf("%s contains the %s %s", dir, d.label, d.path)
	case !d.allowChildren && current.inside(d):
		return fmt.Errorf("%s is inside the %s %s", dir, d.label, d.path)
	}
	return nil
}

func (d directory) inside(parent directory) bool {
	// Keep lexical containment even if a link points out of the parent.
	if rel, err := filepath.Rel(parent.path, d.path); err == nil && filepath.IsLocal(rel) {
		return true
	}
	if os.SameFile(d.base, parent.base) {
		return d.hasPrefix(parent)
	}
	if len(parent.missing) == 0 {
		for _, info := range d.parents {
			if os.SameFile(info, parent.base) {
				return true
			}
		}
	}
	return false
}

func (d directory) hasPrefix(parent directory) bool {
	if len(d.missing) < len(parent.missing) {
		return false
	}
	for i, name := range parent.missing {
		if d.missing[i] != name && !(d.fold && strings.EqualFold(d.missing[i], name)) {
			return false
		}
	}
	return true
}

// Follow links even when their targets don't exist yet. Keep the parents
// of each link as well as those of its target.
func (d *directory) resolve() error {
	const root = string(filepath.Separator)
	rootInfo, err := os.Stat(root)
	if err != nil {
		return err
	}
	d.base = rootInfo
	path, dir := d.path, root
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
			d.missing = strings.Split(filepath.Join(part, path), root)
			d.fold = shouldFoldCase(dir)
			return nil
		}
		if err != nil {
			return err
		}
		d.parents = append(d.parents, d.base)
		if info.Mode()&os.ModeSymlink == 0 {
			dir, d.base = next, info
			continue
		}
		links++
		if links > 255 {
			return fmt.Errorf("too many symlinks at %s", next)
		}
		target, err := os.Readlink(next)
		if err != nil {
			return err
		}
		if filepath.IsAbs(target) {
			dir, d.base = root, rootInfo
		}
		path = target + root + path
	}
	return nil
}
