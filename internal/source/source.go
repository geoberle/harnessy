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

// sourcesName is the path of the sources file below the config dir.
const sourcesName = "catalog/sources.yaml"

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
	As   string `yaml:"as,omitempty"`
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
	sources, err := Declared(configDir)
	if err != nil || len(sources) == 0 {
		return nil, err
	}
	lock, err := readLock(configDir)
	if err != nil {
		return nil, err
	}
	for i := range sources {
		if err := pin(&sources[i], lock); err != nil {
			return nil, fmt.Errorf("source %s: %w; run harnessy update --lock-only %s, or harnessy import", sources[i].Repo, err, sources[i].Repo)
		}
	}
	return sources, nil
}

// Declared reads and validates catalog/sources.yaml from configDir, without
// the lock: the sources it returns carry no commit and no hashes.
func Declared(configDir string) ([]Source, error) {
	sourcesPath := filepath.Join(configDir, sourcesName)
	var declared sourcesFile
	if err := readYAML(sourcesPath, &declared); err != nil {
		return nil, fmt.Errorf("sources file %s: %w", sourcesPath, err)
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
		if !ValidRef(raw.Ref) {
			return nil, fmt.Errorf("sources file %s: source %s: ref: %q must be a full commit SHA or a tag name", sourcesPath, raw.Repo, raw.Ref)
		}
		if len(raw.Paths) == 0 {
			return nil, fmt.Errorf("sources file %s: source %s: paths: required", sourcesPath, raw.Repo)
		}
		source := Source{Repo: raw.Repo, Ref: raw.Ref}
		for _, p := range raw.Paths {
			if !ValidPath(p.Path) {
				return nil, fmt.Errorf("sources file %s: source %s: path %q must be a relative, slash-separated path inside the repo, outside .git and without glob or control characters", sourcesPath, raw.Repo, p.Path)
			}
			if slices.ContainsFunc(source.Paths, func(other Path) bool { return other.Path == p.Path }) {
				return nil, fmt.Errorf("sources file %s: source %s: path %s: declared twice", sourcesPath, raw.Repo, p.Path)
			}
			if len(p.As) > 0 && !ValidName(p.As) {
				return nil, fmt.Errorf("sources file %s: source %s: path %s: as: %q is not a valid skill name", sourcesPath, raw.Repo, p.Path, p.As)
			}
			source.Paths = append(source.Paths, Path{Path: p.Path, As: p.As})
		}
		sources = append(sources, source)
	}
	return sources, nil
}

func readLock(configDir string) (lockFile, error) {
	lockPath := filepath.Join(configDir, lockName)
	var lock lockFile
	if err := readYAML(lockPath, &lock); err != nil {
		return lockFile{}, fmt.Errorf("lock file %s: %w", lockPath, err)
	}
	return lock, nil
}

// WriteLock records each of the locked sources, which must carry a full
// commit SHA and a hash for every path, as the only lock entry of its repo
// in harnessy.lock below configDir. It keeps the entries of every other
// repo.
func WriteLock(configDir string, locked []Source) error {
	lock, err := readLock(configDir)
	if err != nil {
		return err
	}
	for _, source := range locked {
		if !commitSHA.MatchString(source.Commit) {
			return fmt.Errorf("source %s: commit %q is not a full commit SHA", source.Repo, source.Commit)
		}
		entry := lockEntry{Repo: source.Repo, Ref: source.Ref, Commit: source.Commit, Paths: map[string]string{}}
		for _, p := range source.Paths {
			if len(p.Hash) == 0 {
				return fmt.Errorf("source %s: path %s has no hash", source.Repo, p.Path)
			}
			entry.Paths[p.Path] = p.Hash
		}
		i := slices.IndexFunc(lock.Sources, func(e lockEntry) bool { return e.Repo == source.Repo })
		lock.Sources = slices.DeleteFunc(lock.Sources, func(e lockEntry) bool { return e.Repo == source.Repo })
		if i < 0 {
			lock.Sources = append(lock.Sources, entry)
		} else {
			lock.Sources = slices.Insert(lock.Sources, i, entry)
		}
	}
	return WriteYAML(filepath.Join(configDir, lockName), lock)
}

// setRefs edits the YAML node tree of catalog/sources.yaml below configDir,
// setting the ref of each source whose repo refs maps to a new ref, and
// returns it for WriteYAML: comments survive, but the file is written back
// in a canonical layout. A repo or ref given as an alias, an anchor or a
// merge key is refused, since editing it would change more than one ref.
func setRefs(configDir string, refs map[string]string) (*yaml.Node, error) {
	sourcesPath := filepath.Join(configDir, sourcesName)
	data, err := os.ReadFile(sourcesPath)
	if err != nil {
		return nil, err
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("sources file %s: %w", sourcesPath, err)
	}
	set := 0
	for _, entry := range sequence(value(&doc, "sources")) {
		repo, ref := value(entry, "repo"), value(entry, "ref")
		if repo == nil || ref == nil {
			continue
		}
		newRef, ok := refs[repo.Value]
		if !ok {
			continue
		}
		if ref.Kind != yaml.ScalarNode || len(ref.Anchor) > 0 || len(repo.Anchor) > 0 {
			return nil, fmt.Errorf("sources file %s: source %s: ref must be a plain value, not an alias or anchor, to be updated", sourcesPath, repo.Value)
		}
		ref.Value, ref.Tag, ref.Style = newRef, "!!str", 0
		set++
	}
	if set != len(refs) {
		return nil, fmt.Errorf("sources file %s: found %d of the %d sources to update; write each source as a plain mapping, without aliases or merge keys", sourcesPath, set, len(refs))
	}
	return &doc, nil
}

// value is the value of key in the mapping node, or the document's root
// mapping; nil when there is none.
func value(node *yaml.Node, key string) *yaml.Node {
	if node != nil && node.Kind == yaml.DocumentNode && len(node.Content) == 1 {
		node = node.Content[0]
	}
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

func sequence(node *yaml.Node) []*yaml.Node {
	if node == nil || node.Kind != yaml.SequenceNode {
		return nil
	}
	return node.Content
}

// WriteYAML encodes v with two-space indents and sequences not indented
// below their key, and puts it in place of path, or of the file path links
// to, with a rename after a sync, keeping the mode of the file it replaces.
func WriteYAML(path string, v any) error {
	var buf bytes.Buffer
	encoder := yaml.NewEncoder(&buf)
	encoder.SetIndent(2)
	encoder.CompactSeqIndent()
	if err := encoder.Encode(v); err != nil {
		return err
	}
	if err := encoder.Close(); err != nil {
		return err
	}
	mode := fs.FileMode(0644)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		mode = info.Mode().Perm()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(buf.Bytes()); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// ValidName accepts a skill name that is one path element.
func ValidName(name string) bool {
	return len(name) > 0 && !strings.ContainsAny(name, `/\`) && name != "." && name != ".."
}

// ValidRef accepts a full commit SHA or a tag name.
func ValidRef(ref string) bool {
	return commitSHA.MatchString(ref) || validTag(ref)
}

// validTag accepts a tag name that git can't read as an option, a revision
// expression or a refspec.
func validTag(ref string) bool {
	return !strings.HasPrefix(ref, "-") && !strings.Contains(ref, "..") && !strings.Contains(ref, "@{") &&
		!strings.ContainsFunc(ref, func(r rune) bool { return r <= ' ' || r == 0x7f || strings.ContainsRune(`~^:?*[\`, r) })
}

// ValidPath accepts a path inside the repo that is no part of .git and that
// git's sparse-checkout patterns match literally.
func ValidPath(p string) bool {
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
