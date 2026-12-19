// Package config resolves the config dir and loads its catalog and harness
// files into validated domain types.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"sigs.k8s.io/yaml"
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
	// Skills maps a skill name to the absolute path of its dir.
	Skills map[string]string
}

// Harness is one harness file, named after the file.
type Harness struct {
	Name    string
	Runtime Runtime
	// Dir is absolute, with a leading ~/ expanded to the home dir.
	Dir string
	// Skills are the referenced skill names, each present in the catalog.
	Skills []string
}

type harnessFile struct {
	Runtime Runtime  `json:"runtime"`
	Dir     string   `json:"dir"`
	Skills  []string `json:"skills"`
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

// Load reads the catalog and harness files from dir.
func Load(dir, home string) (Config, error) {
	skills, err := loadSkills(filepath.Join(dir, "catalog", "skills"))
	if err != nil {
		return Config{}, err
	}
	files, err := filepath.Glob(filepath.Join(dir, "harnesses", "*.yaml"))
	if err != nil {
		return Config{}, err
	}
	sort.Strings(files)
	cfg := Config{Catalog: Catalog{Skills: skills}}
	dirs := map[string]string{}
	for _, file := range files {
		harness, err := loadHarness(file, home, cfg.Catalog)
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

func loadHarness(file, home string, catalog Catalog) (Harness, error) {
	name := strings.TrimSuffix(filepath.Base(file), ".yaml")
	if len(name) == 0 {
		return Harness{}, fmt.Errorf("name: must not be empty")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return Harness{}, err
	}
	var raw harnessFile
	if err := yaml.Unmarshal(data, &raw); err != nil {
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
	seen := map[string]bool{}
	for _, skill := range raw.Skills {
		if _, ok := catalog.Skills[skill]; !ok {
			return Harness{}, fmt.Errorf("skills: unknown skill %q", skill)
		}
		if seen[skill] {
			return Harness{}, fmt.Errorf("skills: duplicate skill %q", skill)
		}
		seen[skill] = true
	}
	return Harness{
		Name:    name,
		Runtime: raw.Runtime,
		Dir:     dir,
		Skills:  raw.Skills,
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
