// Package source is the source store: it parses catalog/sources.yaml and
// the lock file harnessy.lock, fetches each source's pinned commit into the
// cache with the git binary, and verifies the fetched content against the
// lock.
package source

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// lockName is the name of the lock file at the config dir root.
const lockName = "harnessy.lock"

// commitSHA matches a full SHA-1 or SHA-256 commit SHA.
var commitSHA = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// Source is an upstream repo pinned to a ref, with the commit and the
// content hash of each path as the lock records them.
type Source struct {
	Repo string
	// Ref is a full commit SHA or a tag name.
	Ref string
	// Commit is the commit the lock resolved Ref to.
	Commit string
	Paths  []Path
}

// Path is one skill dir taken from a source.
type Path struct {
	// Path is relative to the repo root, slash-separated.
	Path string
	// As renames the skill; empty keeps the last element of Path.
	As string
	// Hash is the content hash the lock records.
	Hash string
}

// Name is the skill name the path provides in the catalog.
func (p Path) Name() string {
	if len(p.As) > 0 {
		return p.As
	}
	return path.Base(p.Path)
}

type sourcesFile struct {
	Sources []sourceEntry `yaml:"sources"`
}

type sourceEntry struct {
	Repo  string      `yaml:"repo"`
	Ref   string      `yaml:"ref"`
	Paths []pathEntry `yaml:"paths"`
}

type pathEntry struct {
	Path string `yaml:"path"`
	As   string `yaml:"as"`
}

type lockFile struct {
	Sources []lockEntry `yaml:"sources"`
}

type lockEntry struct {
	Repo   string `yaml:"repo"`
	Ref    string `yaml:"ref"`
	Commit string `yaml:"commit"`
	// Paths maps each path to its content hash.
	Paths map[string]string `yaml:"paths"`
}

// Load reads catalog/sources.yaml and harnessy.lock from configDir. Every
// source needs a lock entry with the same ref and paths; only import and
// update write the lock.
func Load(configDir string) ([]Source, error) {
	sourcesPath := filepath.Join(configDir, "catalog", "sources.yaml")
	var declared sourcesFile
	if err := readYAML(sourcesPath, &declared); err != nil {
		return nil, fmt.Errorf("sources file %s: %w", sourcesPath, err)
	}
	if len(declared.Sources) == 0 {
		return nil, nil
	}
	lockPath := filepath.Join(configDir, lockName)
	var lock lockFile
	if err := readYAML(lockPath, &lock); err != nil {
		return nil, fmt.Errorf("lock file %s: %w", lockPath, err)
	}
	var sources []Source
	for i, raw := range declared.Sources {
		if len(raw.Repo) == 0 {
			return nil, fmt.Errorf("sources file %s: sources[%d]: repo: required", sourcesPath, i)
		}
		if strings.HasPrefix(raw.Repo, "-") {
			return nil, fmt.Errorf("sources file %s: sources[%d]: repo: %q must not start with -", sourcesPath, i, raw.Repo)
		}
		if slices.ContainsFunc(sources, func(s Source) bool { return s.Repo == raw.Repo }) {
			return nil, fmt.Errorf("sources file %s: source %s: declared twice", sourcesPath, raw.Repo)
		}
		if len(raw.Ref) == 0 {
			return nil, fmt.Errorf("sources file %s: source %s: ref: required", sourcesPath, raw.Repo)
		}
		if !commitSHA.MatchString(raw.Ref) && !validTag(raw.Ref) {
			return nil, fmt.Errorf("sources file %s: source %s: ref: %q must be a full commit SHA or a tag name", sourcesPath, raw.Repo, raw.Ref)
		}
		if len(raw.Paths) == 0 {
			return nil, fmt.Errorf("sources file %s: source %s: paths: required", sourcesPath, raw.Repo)
		}
		source := Source{Repo: raw.Repo, Ref: raw.Ref}
		for _, p := range raw.Paths {
			if !validPath(p.Path) {
				return nil, fmt.Errorf("sources file %s: source %s: path %q must be a relative, slash-separated path inside the repo, outside .git and without glob or control characters", sourcesPath, raw.Repo, p.Path)
			}
			if slices.ContainsFunc(source.Paths, func(other Path) bool { return other.Path == p.Path }) {
				return nil, fmt.Errorf("sources file %s: source %s: path %s: declared twice", sourcesPath, raw.Repo, p.Path)
			}
			if len(p.As) > 0 && (strings.ContainsAny(p.As, `/\`) || p.As == "." || p.As == "..") {
				return nil, fmt.Errorf("sources file %s: source %s: path %s: as: %q is not a valid skill name", sourcesPath, raw.Repo, p.Path, p.As)
			}
			source.Paths = append(source.Paths, Path{Path: p.Path, As: p.As})
		}
		if err := pin(&source, lock); err != nil {
			return nil, fmt.Errorf("source %s: %w; run harnessy update or harnessy import", raw.Repo, err)
		}
		sources = append(sources, source)
	}
	return sources, nil
}

// validTag accepts a tag name that git can't read as an option, a revision
// expression or a refspec.
func validTag(ref string) bool {
	return !strings.HasPrefix(ref, "-") && !strings.Contains(ref, "..") && !strings.Contains(ref, "@{") &&
		!strings.ContainsFunc(ref, func(r rune) bool { return r <= ' ' || r == 0x7f || strings.ContainsRune(`~^:?*[\`, r) })
}

// validPath accepts a path inside the repo that is no part of .git and that
// git's sparse-checkout patterns match literally.
func validPath(p string) bool {
	if !fs.ValidPath(p) || p == "." {
		return false
	}
	if strings.ContainsFunc(p, func(r rune) bool { return r < ' ' || r == 0x7f || strings.ContainsRune(`*?[\`, r) }) {
		return false
	}
	return !slices.ContainsFunc(strings.Split(p, "/"), func(element string) bool { return strings.EqualFold(element, ".git") })
}

// pin fills in the commit and hashes from the source's lock entry.
func pin(source *Source, lock lockFile) error {
	var entries []lockEntry
	for _, entry := range lock.Sources {
		if entry.Repo == source.Repo {
			entries = append(entries, entry)
		}
	}
	switch len(entries) {
	case 0:
		return fmt.Errorf("no entry in %s", lockName)
	case 1:
	default:
		return fmt.Errorf("%d entries in %s", len(entries), lockName)
	}
	entry := entries[0]
	if entry.Ref != source.Ref {
		return fmt.Errorf("the entry in %s is stale: it pins ref %s, not %s", lockName, entry.Ref, source.Ref)
	}
	if len(entry.Paths) != len(source.Paths) {
		return fmt.Errorf("the entry in %s is stale: its paths differ", lockName)
	}
	for i := range source.Paths {
		hash, ok := entry.Paths[source.Paths[i].Path]
		if !ok {
			return fmt.Errorf("the entry in %s is stale: its paths differ", lockName)
		}
		if len(hash) == 0 {
			return fmt.Errorf("the entry in %s has no hash for path %s", lockName, source.Paths[i].Path)
		}
		source.Paths[i].Hash = hash
	}
	if !commitSHA.MatchString(entry.Commit) {
		return fmt.Errorf("the entry in %s pins commit %q, which is not a full commit SHA", lockName, entry.Commit)
	}
	source.Commit = entry.Commit
	return nil
}

// readYAML decodes a single YAML document strictly, rejecting unknown and
// duplicate fields. It leaves v empty when the file does not exist.
func readYAML(path string, v any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(v); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if err := decoder.Decode(&yaml.Node{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("must hold a single YAML document")
	}
	return nil
}
