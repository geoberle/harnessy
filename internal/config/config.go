// Package config resolves the config dir and loads its catalog and harness
// files into validated domain types.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/geoberle/harnessy/internal/source"
)

// Runtime is the agent application a harness is an instance of.
type Runtime string

const (
	// Claude is the Claude Code runtime.
	Claude Runtime = "claude"
	// Codex is the Codex runtime.
	Codex Runtime = "codex"
	// OpenCode is the OpenCode runtime.
	OpenCode Runtime = "opencode"
)

// Config is the content of one config dir.
type Config struct {
	Catalog   Catalog
	Harnesses []Harness
}

// Catalog holds the resources harnesses can reference.
type Catalog struct {
	// Skills maps a skill name to the absolute path of its dir: an own
	// skill in the config dir, or a source skill in the cache.
	Skills map[string]string
	// Bundles maps a bundle name to its members, each present in the
	// catalog.
	Bundles map[string]Bundle
	// Sources provide the source skills.
	Sources []source.Source
}

// Bundle is a named group of catalog resources that a harness references
// as one unit.
type Bundle struct {
	Skills []string
}

type bundleEntry struct {
	Skills []string `yaml:"skills"`
	// Agents and MCP are parsed so that a bundle naming them fails with a
	// clear message until those kinds exist.
	Agents []string `yaml:"agents"`
	MCP    []string `yaml:"mcp"`
	// Bundles is parsed only to reject nesting with a clear message.
	Bundles []string `yaml:"bundles"`
}

// Harness is one harness file, named after the file.
type Harness struct {
	Name    string
	Runtime Runtime
	// Dir is absolute, with a leading ~/ expanded to the home dir.
	Dir string
	// Skills is the effective skill set: the individual skills plus the
	// skills of every referenced bundle, each once and present in the
	// catalog.
	Skills []string
}

type harnessFile struct {
	Runtime Runtime  `yaml:"runtime"`
	Dir     string   `yaml:"dir"`
	Bundles []string `yaml:"bundles"`
	Skills  []string `yaml:"skills"`
}

// ResolveDir picks the config dir: the flag, then $HARNESSY_CONFIG, then
// ~/.config/harnessy.
func ResolveDir(flag, env, home string) string {
	switch {
	case len(flag) > 0:
		return flag
	case len(env) > 0:
		return env
	default:
		return filepath.Join(home, ".config", "harnessy")
	}
}

// Load reads the catalog and harness files from dir. Source skills point at
// their dirs in store, whether or not they have been fetched yet.
func Load(dir, home string, store source.Store) (Config, error) {
	skills, err := loadSkills(filepath.Join(dir, "catalog", "skills"))
	if err != nil {
		return Config{}, err
	}
	sources, err := source.Load(dir)
	if err != nil {
		return Config{}, err
	}
	providers := map[string]string{}
	for _, src := range sources {
		for _, p := range src.Paths {
			name := p.Name()
			provider := fmt.Sprintf("path %s of source %s", p.Path, src.Repo)
			if _, ok := skills[name]; ok {
				other, ok := providers[name]
				if !ok {
					other = "catalog/skills"
				}
				return Config{}, fmt.Errorf("skill %q: provided by %s and by %s", name, other, provider)
			}
			skills[name] = store.SkillDir(src, p)
			providers[name] = provider
		}
	}
	files, err := filepath.Glob(filepath.Join(dir, "harnesses", "*.yaml"))
	if err != nil {
		return Config{}, err
	}
	sort.Strings(files)
	bundlesFile := filepath.Join(dir, "catalog", "bundles.yaml")
	bundles, err := loadBundles(bundlesFile, skills)
	if err != nil {
		return Config{}, fmt.Errorf("bundles file %s: %w", bundlesFile, err)
	}
	cfg := Config{Catalog: Catalog{Skills: skills, Bundles: bundles, Sources: sources}}
	dirs := map[string]string{}
	for _, file := range files {
		harness, err := loadHarness(file, dir, home, cfg.Catalog)
		if err != nil {
			return Config{}, fmt.Errorf("harness file %s: %w", file, err)
		}
		if other, ok := dirs[harness.Dir]; ok {
			return Config{}, fmt.Errorf("harness file %s: dir: %s is also the dir of harness %s", file, harness.Dir, other)
		}
		dirs[harness.Dir] = harness.Name
		cfg.Harnesses = append(cfg.Harnesses, harness)
	}
	return cfg, nil
}

func loadSkills(dir string) (map[string]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	skills := map[string]string{}
	for _, entry := range entries {
		if entry.IsDir() {
			skills[entry.Name()] = filepath.Join(dir, entry.Name())
		}
	}
	return skills, nil
}

func loadBundles(file string, skills map[string]string) (map[string]Bundle, error) {
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]Bundle{}, nil
	}
	if err != nil {
		return nil, err
	}
	var raw map[string]bundleEntry
	if err := decodeStrict(data, &raw); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(raw))
	for name := range raw {
		names = append(names, name)
	}
	sort.Strings(names)
	bundles := map[string]Bundle{}
	for _, name := range names {
		bundle := raw[name]
		if len(name) == 0 {
			return nil, fmt.Errorf("bundle name: must not be empty")
		}
		if len(bundle.Bundles) > 0 {
			return nil, fmt.Errorf("bundle %q: bundles: a bundle must not reference another bundle", name)
		}
		if len(bundle.Agents) > 0 {
			return nil, fmt.Errorf("bundle %q: agents: not supported yet", name)
		}
		if len(bundle.MCP) > 0 {
			return nil, fmt.Errorf("bundle %q: mcp: not supported yet", name)
		}
		if err := checkReferences("skill", bundle.Skills, skills); err != nil {
			return nil, fmt.Errorf("bundle %q: skills: %w", name, err)
		}
		bundles[name] = Bundle{Skills: bundle.Skills}
	}
	return bundles, nil
}

// checkReferences fails on a name that is not in known or appears twice.
func checkReferences[T any](kind string, names []string, known map[string]T) error {
	seen := map[string]bool{}
	for _, name := range names {
		if _, ok := known[name]; !ok {
			return fmt.Errorf("unknown %s %q", kind, name)
		}
		if seen[name] {
			return fmt.Errorf("duplicate %s %q", kind, name)
		}
		seen[name] = true
	}
	return nil
}

// union returns every name of the lists once, in order of first appearance.
func union(lists ...[]string) []string {
	var names []string
	seen := map[string]bool{}
	for _, list := range lists {
		for _, name := range list {
			if !seen[name] {
				seen[name] = true
				names = append(names, name)
			}
		}
	}
	return names
}

// decodeStrict decodes a single YAML document, rejecting unknown and
// duplicate fields. An empty document leaves out untouched.
func decodeStrict(data []byte, out any) error {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(out); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if err := decoder.Decode(&yaml.Node{}); !errors.Is(err, io.EOF) {
		return fmt.Errorf("must hold a single YAML document")
	}
	return nil
}

func loadHarness(file, configDir, home string, catalog Catalog) (Harness, error) {
	name := strings.TrimSuffix(filepath.Base(file), ".yaml")
	if len(name) == 0 {
		return Harness{}, fmt.Errorf("name: must not be empty")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return Harness{}, err
	}
	var raw harnessFile
	if err := decodeStrict(data, &raw); err != nil {
		return Harness{}, err
	}
	switch raw.Runtime {
	case Claude, Codex, OpenCode:
	case "":
		return Harness{}, fmt.Errorf("runtime: required")
	default:
		return Harness{}, fmt.Errorf("runtime: unsupported %q", raw.Runtime)
	}
	if len(raw.Dir) == 0 {
		return Harness{}, fmt.Errorf("dir: required")
	}
	dir, err := expandDir(raw.Dir, home)
	if err != nil {
		return Harness{}, fmt.Errorf("dir: %w", err)
	}
	if dir == home {
		return Harness{}, fmt.Errorf("dir: %s is the home dir", dir)
	}
	if dir == configDir {
		return Harness{}, fmt.Errorf("dir: %s is the config dir", dir)
	}
	if within(dir, configDir) {
		return Harness{}, fmt.Errorf("dir: %s is inside the config dir %s", dir, configDir)
	}
	if err := checkReferences("bundle", raw.Bundles, catalog.Bundles); err != nil {
		return Harness{}, fmt.Errorf("bundles: %w", err)
	}
	if err := checkReferences("skill", raw.Skills, catalog.Skills); err != nil {
		return Harness{}, fmt.Errorf("skills: %w", err)
	}
	skills := [][]string{raw.Skills}
	for _, bundle := range raw.Bundles {
		skills = append(skills, catalog.Bundles[bundle].Skills)
	}
	return Harness{
		Name:    name,
		Runtime: raw.Runtime,
		Dir:     dir,
		Skills:  union(skills...),
	}, nil
}

func expandDir(dir, home string) (string, error) {
	if rest, ok := strings.CutPrefix(dir, "~/"); ok {
		dir = filepath.Join(home, rest)
	}
	if !filepath.IsAbs(dir) {
		return "", fmt.Errorf("%q must be absolute or start with ~/", dir)
	}
	return filepath.Clean(dir), nil
}

// within reports whether path is parent or below it, comparing cleaned
// absolute paths without resolving symlinks.
func within(path, parent string) bool {
	rel, err := filepath.Rel(parent, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
