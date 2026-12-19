package source

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// pluginRootVar is the variable Claude sets to a plugin's root dir.
const pluginRootVar = "${CLAUDE_PLUGIN_ROOT}"

// pluginRootRef matches a use of the variable with the path that follows
// it, up to whitespace, a quote or a bracket.
var pluginRootRef = regexp.MustCompile(`\$\{CLAUDE_PLUGIN_ROOT\}[^\s"'\x60()<>\[\]{}]*`)

// Skill is a source path as the cache holds it.
type Skill struct {
	// Fetched is false when the cache does not hold the path yet, so its
	// content is unknown until apply fetches it.
	Fetched bool
	// PluginRoot is set when a text file of the skill uses
	// ${CLAUDE_PLUGIN_ROOT}: the absolute dir in the cache that the variable
	// is rewritten to.
	PluginRoot string
	// Files are set with PluginRoot: every file of the skill, sorted by
	// path, with the variable rewritten in text files. The skill is copied
	// instead of linked.
	Files []File
}

// File is one file of a rewritten skill.
type File struct {
	// Path is slash-separated and relative to the skill dir.
	Path    string
	Content []byte
	// Mode is 0755 for a file with any execute bit, else 0644.
	Mode fs.FileMode
}

// Skill reads one of the source's paths from the cache, without using the
// network. A skill whose text files use ${CLAUDE_PLUGIN_ROOT} must lie at
// <plugin root>/skills/<name>, and may only refer to skill dirs of the same
// plugin root that the source declares, since nothing else is in the cache.
// A symlink that leaves the skill dir fails, as for HashDir.
func (s Store) Skill(source Source, p Path) (Skill, error) {
	dir := s.SkillDir(source, p)
	if _, err := os.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
		return Skill{}, nil
	} else if err != nil {
		return Skill{}, err
	}
	skillRoot, err := os.OpenRoot(dir)
	if err != nil {
		return Skill{}, err
	}
	defer skillRoot.Close()
	var files []File
	var symlinks []string
	rewritten := false
	err = filepath.WalkDir(dir, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.Type()&fs.ModeSymlink != 0 {
			if _, err := checkSymlink(skillRoot, rel); err != nil {
				return err
			}
			symlinks = append(symlinks, rel)
			return nil
		}
		if !entry.Type().IsRegular() {
			return fmt.Errorf("%s is not a file, dir or symlink", rel)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		mode := fs.FileMode(0644)
		if info.Mode().Perm()&0111 != 0 {
			mode = 0755
		}
		if isText(content) && bytes.Contains(content, []byte(pluginRootVar)) {
			rewritten = true
		}
		files = append(files, File{Path: rel, Content: content, Mode: mode})
		return nil
	})
	if err != nil {
		return Skill{}, err
	}
	if !rewritten {
		return Skill{Fetched: true}, nil
	}
	if len(symlinks) > 0 {
		return Skill{}, fmt.Errorf("it uses %s, so it is copied, and a copy can't hold the symlink %s", pluginRootVar, symlinks[0])
	}
	skillsDir := path.Dir(p.Path)
	if path.Base(skillsDir) != "skills" {
		return Skill{}, fmt.Errorf("it uses %s, but its path is not <plugin root>/skills/<name>, so its plugin root is unknown; only a plugin's skills, at <plugin root>/skills/<name>, can use it", pluginRootVar)
	}
	pluginRoot := path.Dir(skillsDir)
	root := filepath.Join(s.checkout(source), filepath.FromSlash(pluginRoot))
	for i, file := range files {
		if !isText(file.Content) {
			continue
		}
		for _, ref := range pluginRootRef.FindAll(file.Content, -1) {
			if err := checkRef(source, pluginRoot, string(ref)); err != nil {
				return Skill{}, fmt.Errorf("%s: %w", file.Path, err)
			}
		}
		files[i].Content = bytes.ReplaceAll(file.Content, []byte(pluginRootVar), []byte(root))
	}
	return Skill{Fetched: true, PluginRoot: root, Files: files}, nil
}

// checkRef fails unless ref, a use of ${CLAUDE_PLUGIN_ROOT} with the path
// that follows it, points into a skill dir that the source declares below
// pluginRoot.
func checkRef(source Source, pluginRoot, ref string) error {
	// Punctuation ending a sentence is no part of the path.
	ref = strings.TrimRight(ref, ".,;:!?")
	rest := strings.TrimPrefix(ref, pluginRootVar)
	parts := strings.Split(strings.TrimPrefix(path.Clean(rest), "/"), "/")
	if !strings.HasPrefix(rest, "/") || len(parts) < 2 || parts[0] != "skills" {
		return fmt.Errorf("%s points outside the plugin's skill dirs, but only the skill dirs a source declares are in the cache; refer to one of those instead", ref)
	}
	sibling := path.Join(pluginRoot, "skills", parts[1])
	if !slices.ContainsFunc(source.Paths, func(p Path) bool { return p.Path == sibling }) {
		return fmt.Errorf("%s points into %s, which source %s does not declare; declare it in catalog/sources.yaml", ref, sibling, source.Repo)
	}
	return nil
}

// isText reports whether content is UTF-8 without NUL bytes; only text
// files get the variable rewritten.
func isText(content []byte) bool {
	return utf8.Valid(content) && bytes.IndexByte(content, 0) < 0
}
