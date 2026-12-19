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
//
// Catalog agents are Claude-format markdown. A Claude harness links them
// as-is into <dir>/agents, like skills, so catalog edits take effect
// without another rollout. Codex (0.177.3 reads $CODEX_HOME/agents/*.toml)
// gets TOML with name, description and the body as developer_instructions.
// OpenCode (v2.0.32) gets markdown in <dir>/config/opencode/agents with
// only description and mode: subagent in its frontmatter, since any other
// key makes it parse the file in its v1 format. Every other frontmatter
// key, model included, is dropped and reported.
package runtime

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"

	"github.com/pelletier/go-toml/v2"
	"go.yaml.in/yaml/v3"

	"github.com/geoberle/harnessy/internal/config"
)

// Link is a symlink inside a harness dir.
type Link struct {
	// Path is relative to the harness dir.
	Path string `json:"path"`
	// Target is absolute.
	Target string `json:"target"`
}

// File is a file Harnessy generates inside a harness dir.
type File struct {
	// Path is relative to the harness dir.
	Path    string
	Content []byte
	// Mode holds the permission bits the file gets.
	Mode fs.FileMode
}

// DroppedFields lists the frontmatter fields of an agent that its
// conversion to the harness's runtime leaves out.
type DroppedFields struct {
	Agent string
	// Fields are sorted.
	Fields []string
}

// State is the native state a harness should have.
type State struct {
	// Links are sorted by path.
	Links []Link
	// Files are sorted by path.
	Files []File
	// Dropped is sorted by agent.
	Dropped []DroppedFields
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
	for _, name := range harness.Agents {
		agent := catalog.Agents[name]
		if harness.Runtime == config.Claude {
			state.Links = append(state.Links, Link{Path: filepath.Join("agents", name+".md"), Target: agent.Path})
			continue
		}
		file, err := convertAgent(harness.Runtime, name, agent)
		if err != nil {
			return State{}, fmt.Errorf("agent %s: %w", name, err)
		}
		state.Files = append(state.Files, file)
		if len(agent.ExtraFields) > 0 {
			state.Dropped = append(state.Dropped, DroppedFields{Agent: name, Fields: agent.ExtraFields})
		}
	}
	sort.Slice(state.Links, func(i, j int) bool { return state.Links[i].Path < state.Links[j].Path })
	sort.Slice(state.Files, func(i, j int) bool { return state.Files[i].Path < state.Files[j].Path })
	sort.Slice(state.Dropped, func(i, j int) bool { return state.Dropped[i].Agent < state.Dropped[j].Agent })
	return state, nil
}

// convertAgent renders a catalog agent as the native agent file of a Codex
// or OpenCode harness, keeping only name, description and body.
func convertAgent(rt config.Runtime, name string, agent config.Agent) (File, error) {
	switch rt {
	case config.Codex:
		// The trailing newline makes go-toml write a multiline string even
		// for a one-line body, and keeps a closing " in the body apart from
		// the closing """.
		content, err := toml.Marshal(struct {
			Name                  string `toml:"name"`
			Description           string `toml:"description"`
			DeveloperInstructions string `toml:"developer_instructions,multiline"`
		}{name, agent.Description, agent.Body + "\n"})
		return File{Path: filepath.Join("agents", name+".toml"), Content: content, Mode: 0644}, err
	case config.OpenCode:
		frontmatter, err := yaml.Marshal(struct {
			Description string `yaml:"description"`
			Mode        string `yaml:"mode"`
		}{agent.Description, "subagent"})
		content := fmt.Appendf(nil, "---\n%s---\n\n%s\n", frontmatter, agent.Body)
		return File{Path: filepath.Join(openCodeConfigDir, "opencode", "agents", name+".md"), Content: content, Mode: 0644}, err
	default:
		return File{}, fmt.Errorf("no agent conversion for runtime %q", rt)
	}
}
