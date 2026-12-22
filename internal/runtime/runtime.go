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
//
// MCP servers are entries in a native file each runtime shares with its own
// state, keyed by server name:
//   - Claude and Codex run a header helper for http and a shell wrapper
//     for stdio when a server needs a secret from a file. The helper prints
//     every header of the server, since neither documents how its output
//     merges with static headers. Claude (2.1.353) has no per-server cwd,
//     so its wrapper also changes dir, and no per-server startup timeout,
//     which is dropped and reported; its per-server timeout is the tool
//     timeout in ms. Codex (0.177.3) takes cwd, startup_timeout_sec and
//     tool_timeout_sec.
//   - OpenCode v2.0.32 expands {file:path} in both headers and environment
//     (packages/core/src/config/variable.ts), takes cwd and timeout.startup
//     and timeout.execution in ms, and gets oauth: false for a server with
//     headers so that static auth never falls back to OAuth.
//
// A source skill that uses ${CLAUDE_PLUGIN_ROOT} is copied into the skills
// dir with the variable rewritten, instead of linked.
//
// A harness's settings are entries too, one per value that is not a map, in
// the runtime's settings file: <dir>/settings.json for Claude, the
// config.toml and opencode.json that also hold Codex and OpenCode MCP
// servers. A Claude harness's API key file becomes its apiKeyHelper
// entry in settings.json, a command Claude runs through /bin/sh on macOS and Linux
// (code.claude.com/docs/en/settings-reference#apikeyhelper). The
// instructions file is copied to the runtime's global instructions file:
// <dir>/CLAUDE.md, <dir>/AGENTS.md (Codex) or
// <dir>/config/opencode/AGENTS.md. Every OpenCode harness gets
// <dir>/config/opencode/service.json with its background service disabled.
//
// A harness with a t3 block is a T3 Code provider instance whose id defaults
// to the harness name. Its entries are in T3's settings.json (T3 Code v0.1.16,
// packages/contracts/src/providerInstance.ts and settings.ts):
// providerInstances.<id> holds the driver, displayName, enabled, the launch env as
// environment and the driver's config with customModels; the model picker's
// favorites and providerModelPreferences.<id>.hiddenModels are shared with
// T3. A Claude or Codex instance's config.homePath is the harness dir, which
// T3 launches the runtime with as CLAUDE_CONFIG_DIR or CODEX_HOME. T3's
// OpenCode driver has no home path: it spawns OpenCode with the instance's
// environment merged into its own (packages/provider-opencode/src/server/
// driver.ts), so an OpenCode instance gets the XDG base dirs of
// OpenCodeXDGDirs and OPENCODE_DISABLE_CLAUDE_CODE=1 there (OpenCode
// v2.0.32, packages/cli/src/server-process.ts).
package runtime

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"go.yaml.in/yaml/v3"

	"github.com/geoberle/harnessy/internal/config"
	"github.com/geoberle/harnessy/internal/native"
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

// Entry is one value Harnessy owns in a native file it shares with the
// runtime; see package native.
type Entry struct {
	// Path is the native file, relative to the harness dir.
	Path string
	// Key addresses the value in the file.
	Key   []string
	Value any
	// ShortHomePath is also accepted for a T3 config.homePath entry.
	ShortHomePath string
	// Setting marks a native setting. It stays in place when dropped,
	// and plan shows its values.
	Setting bool
	// Delete marks a setting declared null: the key must not be in the
	// file, and nobody owns it.
	Delete bool
	// Match makes Value the element of the list at Key that is a map
	// holding every field of Match; see package native.
	Match map[string]string
}

// RewrittenSkill is a skill copied with ${CLAUDE_PLUGIN_ROOT} rewritten.
type RewrittenSkill struct {
	Skill string
	// PluginRoot is what the variable is rewritten to.
	PluginRoot string
}

// State is the native state a harness should have.
type State struct {
	// Links are sorted by path.
	Links []Link
	// Files are sorted by path.
	Files []File
	// CopyDirs hold the copies of rewritten skills, sorted; each is
	// removed once it no longer is one and holds nothing else.
	CopyDirs []string
	// Rewritten is sorted by skill.
	Rewritten []RewrittenSkill
	// Pending holds the skill dir paths of source skills the cache does
	// not hold yet, sorted: whether they are linked or copied is known only
	// once apply fetched them.
	Pending []string
	// Dropped is sorted by agent.
	Dropped []DroppedFields
	// DroppedStartupTimeouts are the MCP servers whose startupTimeout the
	// runtime has no per-server field for, sorted.
	DroppedStartupTimeouts []string
	// Entries are sorted by path, then key.
	Entries []Entry
	// T3Entries are the entries in T3 Code's settings file, with paths
	// relative to T3's state dir, sorted by key, then match.
	T3Entries []Entry
}

// T3SettingsFile is T3 Code's settings file, relative to its state dir.
const T3SettingsFile = "settings.json"

// t3Drivers maps each runtime to its T3 Code driver.
var t3Drivers = map[config.Runtime]string{
	config.Claude:   "claudeAgent",
	config.Codex:    "codex",
	config.OpenCode: "opencode",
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
	var skillsDir, settingsFile, instructionsFile string
	var mcpEntry func(name string, server config.MCPServer) Entry
	switch harness.Runtime {
	case config.Claude:
		skillsDir = "skills"
		settingsFile = "settings.json"
		instructionsFile = "CLAUDE.md"
		mcpEntry = claudeMCPEntry
	case config.Codex:
		skillsDir = "skills"
		settingsFile = "config.toml"
		instructionsFile = "AGENTS.md"
		mcpEntry = codexMCPEntry
	case config.OpenCode:
		skillsDir = filepath.Join(openCodeConfigDir, "opencode", "skills")
		settingsFile = filepath.Join(openCodeConfigDir, "opencode", "opencode.json")
		instructionsFile = filepath.Join(openCodeConfigDir, "opencode", "AGENTS.md")
		mcpEntry = openCodeMCPEntry
	default:
		return State{}, fmt.Errorf("unsupported runtime %q", harness.Runtime)
	}
	var state State
	for _, skill := range harness.Skills {
		path := filepath.Join(skillsDir, skill)
		sourceSkill, ok := catalog.SourceSkills[skill]
		switch {
		case ok && !sourceSkill.Fetched:
			state.Pending = append(state.Pending, path)
		case len(sourceSkill.PluginRoot) > 0:
			for _, file := range sourceSkill.Files {
				state.Files = append(state.Files, File{Path: filepath.Join(path, filepath.FromSlash(file.Path)), Content: file.Content, Mode: file.Mode})
			}
			state.CopyDirs = append(state.CopyDirs, path)
			state.Rewritten = append(state.Rewritten, RewrittenSkill{Skill: skill, PluginRoot: sourceSkill.PluginRoot})
		default:
			state.Links = append(state.Links, Link{Path: path, Target: catalog.Skills[skill]})
		}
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
	if harness.Instructions != nil {
		state.Files = append(state.Files, File{Path: instructionsFile, Content: harness.Instructions, Mode: 0644})
	}
	if harness.Runtime == config.OpenCode {
		// OpenCode's background service listens on one fixed port, so two
		// harnesses running it would collide.
		state.Files = append(state.Files, File{Path: filepath.Join(openCodeConfigDir, "opencode", "service.json"), Content: []byte(`{"disabled":true}` + "\n"), Mode: 0644})
	}
	sort.Slice(state.Links, func(i, j int) bool { return state.Links[i].Path < state.Links[j].Path })
	sort.Slice(state.Files, func(i, j int) bool { return state.Files[i].Path < state.Files[j].Path })
	sort.Strings(state.CopyDirs)
	sort.Slice(state.Rewritten, func(i, j int) bool { return state.Rewritten[i].Skill < state.Rewritten[j].Skill })
	sort.Strings(state.Pending)
	sort.Slice(state.Dropped, func(i, j int) bool { return state.Dropped[i].Agent < state.Dropped[j].Agent })
	for _, name := range harness.MCP {
		server := catalog.MCP[name]
		state.Entries = append(state.Entries, mcpEntry(name, server))
		if harness.Runtime == config.Claude && server.StartupTimeout != nil {
			state.DroppedStartupTimeouts = append(state.DroppedStartupTimeouts, name)
		}
	}
	sort.Strings(state.DroppedStartupTimeouts)
	state.Entries = appendSettings(state.Entries, settingsFile, nil, harness.Settings)
	if len(harness.APIKeyFile) > 0 {
		// Not a setting: dropping apiKeyFile removes the helper, so Claude
		// stops reading the file.
		state.Entries = append(state.Entries, Entry{Path: settingsFile, Key: []string{"apiKeyHelper"}, Value: "cat " + shellQuote(harness.APIKeyFile)})
	}
	sort.Slice(state.Entries, func(i, j int) bool {
		a, b := state.Entries[i], state.Entries[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return slices.Compare(a.Key, b.Key) < 0
	})
	if harness.T3 != nil {
		state.T3Entries = t3State(harness)
	}
	return state, nil
}

// t3State maps a harness to entries in T3's settings file.
func t3State(harness config.Harness) []Entry {
	id := *harness.T3.ID
	instance := []string{"providerInstances", id}
	entry := func(value any, key ...string) Entry {
		return Entry{Path: T3SettingsFile, Key: append(slices.Clone(instance), key...), Value: value}
	}
	entries := []Entry{entry(t3Drivers[harness.Runtime], "driver")}
	if len(harness.T3.DisplayName) > 0 {
		entries = append(entries, entry(harness.T3.DisplayName, "displayName"))
	}
	if harness.T3.Enabled != nil {
		entries = append(entries, entry(*harness.T3.Enabled, "enabled"))
	}
	if harness.Runtime != config.OpenCode {
		home := entry(harness.Dir, "config", "homePath")
		home.ShortHomePath = harness.T3.ShortHomePath
		entries = append(entries, home)
	}
	if len(harness.T3.CustomModels) > 0 {
		entries = append(entries, entry(harness.T3.CustomModels, "config", "customModels"))
	}
	environment := append(slices.Clone(instance), "environment")
	variable := func(name, value string) Entry {
		return Entry{Path: T3SettingsFile, Key: environment, Match: map[string]string{"name": name}, Value: map[string]any{"name": name, "value": value, "sensitive": false}}
	}
	if harness.Runtime == config.OpenCode {
		for name, dir := range OpenCodeXDGDirs() {
			entries = append(entries, variable(name, filepath.Join(harness.Dir, dir)))
		}
		entries = append(entries, variable("OPENCODE_DISABLE_CLAUDE_CODE", "1"))
	}
	if len(harness.T3.HiddenModels) > 0 {
		entries = append(entries, Entry{Path: T3SettingsFile, Key: []string{"providerModelPreferences", id, "hiddenModels"}, Value: harness.T3.HiddenModels})
	}
	for _, model := range harness.T3.Favorites {
		entries = append(entries, Entry{Path: T3SettingsFile, Key: []string{"favorites"}, Match: map[string]string{"provider": id, "model": model}, Value: map[string]any{"provider": id, "model": model}})
	}
	sort.Slice(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if c := slices.Compare(a.Key, b.Key); c != 0 {
			return c < 0
		}
		return native.MatchPath(a.Key, a.Match) < native.MatchPath(b.Key, b.Match)
	})
	return entries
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

func claudeMCPEntry(name string, server config.MCPServer) Entry {
	value := shellMCPServer(server, "headers", "headersHelper", false)
	value["type"] = string(server.Type)
	// Claude has no per-server startup timeout; Desired reports it dropped.
	if server.ToolTimeout != nil {
		value["timeout"] = server.ToolTimeout.Milliseconds()
	}
	return Entry{Path: ".claude.json", Key: []string{"mcpServers", name}, Value: value}
}

func codexMCPEntry(name string, server config.MCPServer) Entry {
	value := shellMCPServer(server, "http_headers", "http_headers_helper", true)
	if server.StartupTimeout != nil {
		value["startup_timeout_sec"] = server.StartupTimeout.Seconds()
	}
	if server.ToolTimeout != nil {
		value["tool_timeout_sec"] = server.ToolTimeout.Seconds()
	}
	return Entry{Path: "config.toml", Key: []string{"mcp_servers", name}, Value: value}
}

// shellMCPServer keeps the command and its arguments out of the shell
// script. The shell receives them as $0 and "$@". A runtime without a
// native cwd field gets the cd in that script.
func shellMCPServer(server config.MCPServer, headersKey, helperKey string, nativeCwd bool) map[string]any {
	value := map[string]any{}
	switch server.Type {
	case config.MCPHTTP:
		value["url"] = server.URL
		switch {
		case server.HasFileHeader():
			value[helperKey] = headersHelper(server)
		case len(server.Headers) > 0:
			headers := map[string]string{}
			for name, v := range server.Headers {
				headers[name] = v.Literal
			}
			value[headersKey] = headers
		}
	case config.MCPStdio:
		env := map[string]string{}
		var script strings.Builder
		if len(server.Cwd) > 0 {
			if nativeCwd {
				value["cwd"] = server.Cwd
			} else {
				fmt.Fprintf(&script, "cd %s || exit 1; ", shellQuote(server.Cwd))
			}
		}
		for _, name := range slices.Sorted(maps.Keys(server.Env)) {
			v := server.Env[name]
			if len(v.FromFile) == 0 {
				env[name] = v.Literal
				continue
			}
			fmt.Fprintf(&script, "%s=$(cat %s) || exit 1; export %s; ", name, shellQuote(v.FromFile), name)
		}
		if len(env) > 0 {
			value["env"] = env
		}
		if script.Len() > 0 {
			script.WriteString(`exec "$0" "$@"`)
			server.Args = append([]string{"-c", script.String(), server.Command}, server.Args...)
			server.Command = "/bin/sh"
		}
		value["command"] = server.Command
		if len(server.Args) > 0 {
			value["args"] = server.Args
		}
	}
	return value
}

// headersHelper returns a shell command that prints every header of server,
// the bearer token included, as one JSON object: a runtime that runs a
// helper needs no rule for merging its output with static headers. A name
// is a token, which JSON never escapes, so it goes into printf's format
// with only % doubled. A literal is JSON-encoded here and reaches printf as
// an argument; a file holds nothing JSON would escape, which config checks.
func headersHelper(server config.MCPServer) string {
	headers := maps.Clone(server.Headers)
	if headers == nil {
		headers = map[string]config.MCPEnvValue{}
	}
	if len(server.BearerTokenFile) > 0 {
		headers["Authorization"] = config.MCPEnvValue{FromFile: server.BearerTokenFile}
	}
	var reads, fields, args []string
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		v := headers[name]
		field := `"` + strings.ReplaceAll(name, "%", "%%") + `":`
		if len(v.FromFile) == 0 {
			fields = append(fields, field+"%s")
			args = append(args, shellQuote(jsonString(v.Literal)))
			continue
		}
		variable, prefix := fmt.Sprintf("h%d", len(reads)), ""
		if len(server.BearerTokenFile) > 0 && name == "Authorization" {
			// The helper of a server with only a bearer token stays as
			// it was before headers existed.
			variable, prefix = "token", "Bearer "
		}
		reads = append(reads, fmt.Sprintf("%s=$(cat %s)", variable, shellQuote(v.FromFile)))
		fields = append(fields, field+`"`+prefix+`%s"`)
		args = append(args, `"$`+variable+`"`)
	}
	format := shellQuote("{" + strings.Join(fields, ",") + `}\n`)
	return strings.Join(reads, " && ") + " && printf " + format + " " + strings.Join(args, " ")
}

// jsonString renders s as a JSON string.
func jsonString(s string) string {
	data, _ := json.Marshal(s)
	return string(data)
}

func openCodeMCPEntry(name string, server config.MCPServer) Entry {
	var value map[string]any
	switch server.Type {
	case config.MCPHTTP:
		value = map[string]any{"type": "remote", "url": server.URL}
		headers := map[string]any{}
		for name, v := range server.Headers {
			if len(v.FromFile) > 0 {
				headers[name] = "{file:" + v.FromFile + "}"
			} else {
				headers[name] = v.Literal
			}
		}
		if len(server.BearerTokenFile) > 0 {
			headers["Authorization"] = "Bearer {file:" + server.BearerTokenFile + "}"
		}
		if len(headers) > 0 {
			value["headers"] = headers
			// Static auth must never fall back to OAuth.
			value["oauth"] = false
		}
	case config.MCPStdio:
		value = map[string]any{"type": "local", "command": append([]string{server.Command}, server.Args...)}
		if len(server.Cwd) > 0 {
			value["cwd"] = server.Cwd
		}
		if len(server.Env) > 0 {
			env := map[string]string{}
			for key, v := range server.Env {
				if len(v.FromFile) > 0 {
					env[key] = "{file:" + v.FromFile + "}"
				} else {
					env[key] = v.Literal
				}
			}
			value["environment"] = env
		}
	}
	timeout := map[string]any{}
	if server.StartupTimeout != nil {
		timeout["startup"] = server.StartupTimeout.Milliseconds()
	}
	if server.ToolTimeout != nil {
		timeout["execution"] = server.ToolTimeout.Milliseconds()
	}
	if len(timeout) > 0 {
		value["timeout"] = timeout
	}
	return Entry{Path: filepath.Join(openCodeConfigDir, "opencode", "opencode.json"), Key: []string{"mcp", "servers", name}, Value: value}
}

// appendSettings appends an entry for each value below key in settings that
// is not a map, so that nested maps merge into the file key by key while
// every other value, lists included, replaces what is there.
func appendSettings(entries []Entry, path string, key []string, settings map[string]any) []Entry {
	for name, value := range settings {
		child := append(slices.Clone(key), name)
		switch value := value.(type) {
		case map[string]any:
			entries = appendSettings(entries, path, child, value)
		case nil:
			entries = append(entries, Entry{Path: path, Key: child, Setting: true, Delete: true})
		default:
			entries = append(entries, Entry{Path: path, Key: child, Value: value, Setting: true})
		}
	}
	return entries
}

// shellQuote quotes s for a POSIX shell: inside single quotes only a
// single quote needs escaping.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
