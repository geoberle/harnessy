// Package runtime maps a harness's resources to the native state its
// runtime expects. It does no I/O.
//
// Claude and Codex harnesses read skills from <dir>/skills (Codex 0.177.3
// reads $CODEX_HOME/skills). An OpenCode harness (v2.0.32) is isolated once
// its launch env points the XDG base dirs at the subdirs of its dir that
// OpenCodeXDGDirs names; with XDG_CONFIG_HOME at <dir>/config it reads skills
// from <dir>/config/opencode/skills. Codex and OpenCode both also read
// ~/.agents/skills, which can't be turned off, so Harnessy never writes
// there. OpenCode reads ~/.claude/skills too, until its Claude Code
// compatibility switch is turned off in the launch env.
package runtime

import (
	"fmt"
	"path/filepath"
	"sort"

	"github.com/geoberle/harnessy/internal/config"
)

// Link is a symlink inside a harness dir.
type Link struct {
	// Path is relative to the harness dir.
	Path string `json:"path"`
	// Target is absolute.
	Target string `json:"target"`
}

// State is the native state a harness should have.
type State struct {
	// Links are sorted by path.
	Links []Link
}

// openCodeConfigDir is the XDG config root of an OpenCode harness, relative
// to the harness dir.
const openCodeConfigDir = "config"

// OpenCodeXDGDirs maps each XDG base-dir env var to the dir, relative to the
// harness dir, that isolates an OpenCode harness: its config, data (auth and
// sessions), state and cache.
func OpenCodeXDGDirs() map[string]string {
	return map[string]string{
		"XDG_CONFIG_HOME": openCodeConfigDir,
		"XDG_DATA_HOME":   "data",
		"XDG_STATE_HOME":  "state",
		"XDG_CACHE_HOME":  "cache",
	}
}

// Desired maps a harness and the catalog to its runtime's native state.
func Desired(harness config.Harness, catalog config.Catalog) (State, error) {
	var skillsDir string
	switch harness.Runtime {
	case config.Claude, config.Codex:
		skillsDir = "skills"
	case config.OpenCode:
		skillsDir = filepath.Join(openCodeConfigDir, "opencode", "skills")
	default:
		return State{}, fmt.Errorf("unsupported runtime %q", harness.Runtime)
	}
	var state State
	for _, skill := range harness.Skills {
		state.Links = append(state.Links, Link{Path: filepath.Join(skillsDir, skill), Target: catalog.Skills[skill]})
	}
	sort.Slice(state.Links, func(i, j int) bool { return state.Links[i].Path < state.Links[j].Path })
	return state, nil
}
