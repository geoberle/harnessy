// Package config resolves the config dir and loads its catalog and harness
// files into validated domain types.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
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
	// Agents maps an agent name to the agent.
	Agents map[string]Agent
	// Bundles maps a bundle name to its members, each present in the
	// catalog.
	Bundles map[string]Bundle
	// Sources provide the source skills.
	Sources []source.Source
	// MCP maps an MCP server name to its declaration.
	MCP map[string]MCPServer
	// SourceSkills maps each source skill to what the cache holds of it.
	SourceSkills map[string]source.Skill
}

// Bundle is a named group of catalog resources that a harness references
// as one unit.
type Bundle struct {
	Skills []string
	Agents []string
	MCP    []string
}

// Agent is a Claude-format agent file: YAML frontmatter, then the body.
type Agent struct {
	// Path is the absolute path of the agent file.
	Path string
	// Description is the frontmatter's description, never empty.
	Description string
	// Body is the text after the frontmatter without leading and trailing
	// blank lines, never empty.
	Body string
	// ExtraFields are the sorted frontmatter keys other than name and
	// description.
	ExtraFields []string
}

type bundleEntry struct {
	Skills []string `yaml:"skills"`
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
	// Bin is the absolute path of the runtime binary the harness declares,
	// with a leading ~/ expanded to the home dir, or empty when the harness
	// declares none and Harnessy finds the runtime on PATH.
	Bin string
	// Skills is the effective skill set: the individual skills plus the
	// skills of every referenced bundle, each once and present in the
	// catalog.
	Skills []string
	// Agents is the effective agent set, built like Skills.
	Agents []string
	// MCP is the effective MCP server set, built like Skills.
	MCP []string
	// Settings are the native settings to merge into the runtime's
	// settings file: maps hold strings, bools, numbers, lists, maps, or nil
	// for a key to remove; lists hold no nil.
	Settings map[string]any
	// Instructions is the content of the instructions file, or nil when
	// the harness names none.
	Instructions []byte
	// APIKeyFile is the absolute path of a Claude harness's API key file,
	// or empty.
	APIKeyFile string
	// T3 is the harness's registration as a T3 Code provider instance,
	// or nil.
	T3 *T3
}

// T3 is a harness's registration as a T3 Code provider instance. Each list
// holds model slugs, each once.
type T3 struct {
	// ShortHomePath is the equivalent ~/ spelling of the harness dir, if any.
	ShortHomePath string   `yaml:"-"`
	ID            *string  `yaml:"id"`
	DisplayName   string   `yaml:"displayName"`
	Favorites     []string `yaml:"favorites"`
	CustomModels  []string `yaml:"customModels"`
	HiddenModels  []string `yaml:"hiddenModels"`
	// Decode through a node to distinguish null from omission and reject YAML 1.1 aliases like yes.
	EnabledNode yaml.Node `yaml:"enabled"`
	Enabled     *bool     `yaml:"-"`
}

type harnessFile struct {
	Runtime      Runtime        `yaml:"runtime"`
	Dir          string         `yaml:"dir"`
	Bin          string         `yaml:"bin"`
	Instructions string         `yaml:"instructions"`
	Settings     map[string]any `yaml:"settings"`
	APIKeyFile   string         `yaml:"apiKeyFile"`
	Bundles      []string       `yaml:"bundles"`
	Skills       []string       `yaml:"skills"`
	Agents       []string       `yaml:"agents"`
	MCP          []string       `yaml:"mcp"`
	T3           *T3            `yaml:"t3"`
}

// t3InstanceID is the form T3 Code accepts for a provider instance id.
var t3InstanceID = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_-]*$`)

// mcpSettingsKey is the top-level settings key each runtime keeps MCP
// servers under. MCP servers come from the catalog, so a harness's
// settings must not set it.
var mcpSettingsKey = map[Runtime]string{
	Claude:   "mcpServers",
	Codex:    "mcp_servers",
	OpenCode: "mcp",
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
// their dirs in store, whether or not they have been fetched yet; the
// fetched ones are read from store, without using the network.
func Load(dir, home string, store source.Store) (Config, error) {
	return load(dir, home, store, true)
}

// LoadForInstall is Load for the pre-install check that runs before Sync:
// Sync owns the cache, so a cache Sync can verify, refetch or repair must
// not fail the check. The cache's source skills are not read; every source
// skill reports as unfetched. Everything else is validated as in Load.
func LoadForInstall(dir, home string, store source.Store) (Config, error) {
	return load(dir, home, store, false)
}

func load(dir, home string, store source.Store, readCache bool) (Config, error) {
	skills, err := loadSkills(filepath.Join(dir, "catalog", "skills"))
	if err != nil {
		return Config{}, err
	}
	sources, err := source.Load(dir)
	if err != nil {
		return Config{}, err
	}
	providers := map[string]string{}
	sourceSkills := map[string]source.Skill{}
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
			var skill source.Skill
			if readCache {
				var err error
				skill, err = store.Skill(src, p)
				if err != nil {
					return Config{}, fmt.Errorf("skill %q from %s: %w", name, provider, err)
				}
			}
			skills[name] = store.SkillDir(src, p)
			sourceSkills[name] = skill
			providers[name] = provider
		}
	}
	agents, err := loadAgents(filepath.Join(dir, "catalog", "agents"))
	if err != nil {
		return Config{}, err
	}
	files, err := filepath.Glob(filepath.Join(dir, "harnesses", "*.yaml"))
	if err != nil {
		return Config{}, err
	}
	sort.Strings(files)
	mcpFile := filepath.Join(dir, "catalog", "mcp.yaml")
	mcp, err := loadMCP(mcpFile, home)
	if err != nil {
		return Config{}, fmt.Errorf("mcp file %s: %w", mcpFile, err)
	}
	bundlesFile := filepath.Join(dir, "catalog", "bundles.yaml")
	bundles, err := loadBundles(bundlesFile, skills, agents, mcp)
	if err != nil {
		return Config{}, fmt.Errorf("bundles file %s: %w", bundlesFile, err)
	}
	cfg := Config{Catalog: Catalog{Skills: skills, Agents: agents, Bundles: bundles, Sources: sources, MCP: mcp, SourceSkills: sourceSkills}}
	dirs := []directory{
		{label: "home dir", path: home, allowChildren: true},
		{label: "config dir", path: dir},
		{label: "state dir", path: StateDir(home)},
		{label: "cache dir", path: store.Dir},
	}
	for i := range dirs {
		if err := dirs[i].resolve(); err != nil {
			return Config{}, fmt.Errorf("%s: %w", dirs[i].label, err)
		}
	}
	t3Owners := map[string]string{}
	for _, file := range files {
		harness, err := loadHarness(file, dir, home, cfg.Catalog)
		if err != nil {
			return Config{}, fmt.Errorf("harness file %s: %w", file, err)
		}
		if harness.T3 != nil {
			id := *harness.T3.ID
			if other, ok := t3Owners[id]; ok {
				return Config{}, fmt.Errorf("harness file %s: t3: provider instance id %q already used by harness %s", file, id, other)
			}
			t3Owners[id] = harness.Name
		}
		current := directory{label: "dir of harness " + harness.Name, path: harness.Dir, harness: true}
		if err := current.resolve(); err != nil {
			return Config{}, fmt.Errorf("harness file %s: dir: %w", file, err)
		}
		for _, other := range dirs {
			if err := other.check(current); err != nil {
				return Config{}, fmt.Errorf("harness file %s: dir: %w", file, err)
			}
		}
		dirs = append(dirs, current)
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

func loadBundles(file string, skills map[string]string, agents map[string]Agent, mcp map[string]MCPServer) (map[string]Bundle, error) {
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
		if err := checkReferences("skill", bundle.Skills, skills); err != nil {
			return nil, fmt.Errorf("bundle %q: skills: %w", name, err)
		}
		if err := checkReferences("agent", bundle.Agents, agents); err != nil {
			return nil, fmt.Errorf("bundle %q: agents: %w", name, err)
		}
		if err := checkReferences("mcp server", bundle.MCP, mcp); err != nil {
			return nil, fmt.Errorf("bundle %q: mcp: %w", name, err)
		}
		bundles[name] = Bundle{Skills: bundle.Skills, Agents: bundle.Agents, MCP: bundle.MCP}
	}
	return bundles, nil
}

// loadAgents reads every <name>.md file in dir as an agent.
func loadAgents(dir string) (map[string]Agent, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]Agent{}, nil
	}
	if err != nil {
		return nil, err
	}
	agents := map[string]Agent{}
	for _, entry := range entries {
		name, ok := strings.CutSuffix(entry.Name(), ".md")
		if !ok || !entry.Type().IsRegular() {
			continue
		}
		path := filepath.Join(dir, entry.Name())
		agent, err := loadAgent(path, name)
		if err != nil {
			return nil, fmt.Errorf("agent file %s: %w", path, err)
		}
		agents[name] = agent
	}
	return agents, nil
}

func loadAgent(path, name string) (Agent, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Agent{}, err
	}
	fileName, agent, err := ParseAgent(data)
	if err != nil {
		return Agent{}, err
	}
	if fileName != name {
		return Agent{}, fmt.Errorf("name: %v differs from the file name %q", fileName, name)
	}
	agent.Path = path
	return agent, nil
}

// ParseAgent parses a Claude-format agent file and returns the name its
// frontmatter gives it, and the agent without its path.
func ParseAgent(data []byte) (string, Agent, error) {
	rest, ok := strings.CutPrefix(string(data), "---\n")
	if !ok {
		return "", Agent{}, fmt.Errorf("must start with a --- frontmatter line")
	}
	// The frontmatter ends at the first --- line, which may also be the
	// first line after the opening one or the file's last line.
	frontmatter, body, ok := strings.Cut("\n"+rest, "\n---\n")
	if !ok {
		frontmatter, ok = strings.CutSuffix("\n"+rest, "\n---")
	}
	if !ok {
		return "", Agent{}, fmt.Errorf("frontmatter: missing closing --- line")
	}
	var fields map[string]any
	if err := yaml.Unmarshal([]byte(frontmatter), &fields); err != nil {
		return "", Agent{}, fmt.Errorf("frontmatter: %w", err)
	}
	// Claude ignores an agent file without a name.
	value, ok := fields["name"]
	if !ok {
		return "", Agent{}, fmt.Errorf("name: required")
	}
	name, isString := value.(string)
	if !isString {
		return "", Agent{}, fmt.Errorf("name: must be a string")
	}
	value, ok = fields["description"]
	description, isString := value.(string)
	if ok && !isString {
		return "", Agent{}, fmt.Errorf("description: must be a string")
	}
	if len(strings.TrimSpace(description)) == 0 {
		return "", Agent{}, fmt.Errorf("description: required")
	}
	// Only blank lines are trimmed, so a first line's indentation stays.
	body = strings.Trim(body, "\n")
	if len(strings.TrimSpace(body)) == 0 {
		return "", Agent{}, fmt.Errorf("body: required")
	}
	agent := Agent{Description: description, Body: body}
	for key := range fields {
		if key != "name" && key != "description" {
			agent.ExtraFields = append(agent.ExtraFields, key)
		}
	}
	sort.Strings(agent.ExtraFields)
	return name, agent, nil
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
	var bin string
	if len(raw.Bin) > 0 {
		if bin, err = expandDir(raw.Bin, home); err != nil {
			return Harness{}, fmt.Errorf("bin: %w", err)
		}
	}
	if err := checkReferences("bundle", raw.Bundles, catalog.Bundles); err != nil {
		return Harness{}, fmt.Errorf("bundles: %w", err)
	}
	if err := checkReferences("skill", raw.Skills, catalog.Skills); err != nil {
		return Harness{}, fmt.Errorf("skills: %w", err)
	}
	if err := checkReferences("agent", raw.Agents, catalog.Agents); err != nil {
		return Harness{}, fmt.Errorf("agents: %w", err)
	}
	if err := checkReferences("mcp server", raw.MCP, catalog.MCP); err != nil {
		return Harness{}, fmt.Errorf("mcp: %w", err)
	}
	if _, ok := raw.Settings[mcpSettingsKey[raw.Runtime]]; ok {
		key := mcpSettingsKey[raw.Runtime]
		return Harness{}, fmt.Errorf("settings: %s: declare MCP servers in catalog/mcp.yaml and reference them in mcp", key)
	}
	if err := checkSettings(raw.Settings, nil, false); err != nil {
		return Harness{}, fmt.Errorf("settings: %w", err)
	}
	var instructions []byte
	if len(raw.Instructions) > 0 {
		if !filepath.IsLocal(raw.Instructions) {
			return Harness{}, fmt.Errorf("instructions: %q must be a path inside the config dir", raw.Instructions)
		}
		// ReadFile returns a non-nil slice even for an empty file.
		if instructions, err = os.ReadFile(filepath.Join(configDir, raw.Instructions)); err != nil {
			return Harness{}, fmt.Errorf("instructions: %w", err)
		}
	}
	var apiKeyFile string
	if len(raw.APIKeyFile) > 0 {
		if raw.Runtime != Claude {
			return Harness{}, fmt.Errorf("apiKeyFile: only for runtime claude")
		}
		if _, ok := raw.Settings["apiKeyHelper"]; ok {
			return Harness{}, fmt.Errorf("settings: apiKeyHelper: set by apiKeyFile")
		}
		if apiKeyFile, err = expandDir(raw.APIKeyFile, home); err != nil {
			return Harness{}, fmt.Errorf("apiKeyFile: %w", err)
		}
		if err := checkPrivateFile(apiKeyFile); err != nil {
			return Harness{}, fmt.Errorf("apiKeyFile: %w", err)
		}
	}
	if raw.T3 != nil {
		if raw.T3.ID == nil {
			raw.T3.ID = &name
		}
		if rest, ok := strings.CutPrefix(dir, home+"/"); ok {
			raw.T3.ShortHomePath = "~/" + rest
		}
		if err := checkT3(raw.T3); err != nil {
			return Harness{}, fmt.Errorf("t3: %w", err)
		}
	}
	skills := [][]string{raw.Skills}
	agents := [][]string{raw.Agents}
	mcp := [][]string{raw.MCP}
	for _, bundle := range raw.Bundles {
		skills = append(skills, catalog.Bundles[bundle].Skills)
		agents = append(agents, catalog.Bundles[bundle].Agents)
		mcp = append(mcp, catalog.Bundles[bundle].MCP)
	}
	return Harness{
		Name:         name,
		Runtime:      raw.Runtime,
		Dir:          dir,
		Bin:          bin,
		Skills:       union(skills...),
		Agents:       union(agents...),
		MCP:          union(mcp...),
		Settings:     raw.Settings,
		Instructions: instructions,
		APIKeyFile:   apiKeyFile,
		T3:           raw.T3,
	}, nil
}

// checkT3 validates the registration after applying defaults.
func checkT3(t3 *T3) error {
	if node := t3.EnabledNode; !node.IsZero() {
		var enabled bool
		if node.ShortTag() != "!!bool" || node.Decode(&enabled) != nil {
			return fmt.Errorf("enabled: must be a boolean")
		}
		t3.Enabled = &enabled
	}
	if len(*t3.ID) > 64 || !t3InstanceID.MatchString(*t3.ID) {
		return fmt.Errorf("provider instance id %q must be letters, digits, - and _, starting with a letter, at most 64 long", *t3.ID)
	}
	// T3 trims these values when it reads them, so an untrimmed one would
	// differ from what T3 writes back.
	if strings.TrimSpace(t3.DisplayName) != t3.DisplayName {
		return fmt.Errorf("displayName: %q has leading or trailing spaces", t3.DisplayName)
	}
	for _, list := range []struct {
		field  string
		models []string
	}{{"favorites", t3.Favorites}, {"customModels", t3.CustomModels}, {"hiddenModels", t3.HiddenModels}} {
		seen := map[string]bool{}
		for _, model := range list.models {
			if len(model) == 0 || strings.TrimSpace(model) != model {
				return fmt.Errorf("%s: model %q is empty or has leading or trailing spaces", list.field, model)
			}
			if seen[model] {
				return fmt.Errorf("%s: duplicate model %q", list.field, model)
			}
			seen[model] = true
		}
	}
	return nil
}

// checkSettings fails on a value under key that no native settings file can
// hold the same way: anything but a string, bool, finite number, list or
// non-empty map with string keys, and nil anywhere but as a map value
// outside a list, where it removes the key.
func checkSettings(value any, key []string, inList bool) error {
	path := strings.Join(key, ".")
	switch value := value.(type) {
	case map[string]any:
		if len(value) == 0 && len(key) > 0 {
			return fmt.Errorf("%s: an empty map declares nothing; use null to remove the key", path)
		}
		for _, name := range slices.Sorted(maps.Keys(value)) {
			if len(name) == 0 {
				return fmt.Errorf("%s: empty key", strings.Join(append(slices.Clone(key), `""`), "."))
			}
			if err := checkSettings(value[name], append(slices.Clone(key), name), inList); err != nil {
				return err
			}
		}
	case map[any]any:
		return fmt.Errorf("%s: keys must be strings", path)
	case []any:
		for i, child := range value {
			if err := checkSettings(child, append(slices.Clone(key), strconv.Itoa(i)), true); err != nil {
				return err
			}
		}
	case nil:
		if inList {
			return fmt.Errorf("%s: null in a list, where it removes nothing", path)
		}
	case float64:
		if math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("%s: %v is not a finite number", path, value)
		}
	case uint64:
		return fmt.Errorf("%s: %d is too large for a 64-bit integer", path, value)
	case string, bool, int:
	default:
		return fmt.Errorf("%s: unsupported %T value; quote it to make it a string", path, value)
	}
	return nil
}

// checkPrivateFile fails unless path is a non-empty file that neither its
// group nor others can access, as ssh demands of a private key.
func checkPrivateFile(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return checkPrivateInfo(path, info)
}

// checkPrivateInfo is checkPrivateFile for the file at path described by
// info.
func checkPrivateInfo(path string, info fs.FileInfo) error {
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is not a regular file", path)
	}
	if info.Size() == 0 {
		return fmt.Errorf("%s is empty", path)
	}
	if perm := info.Mode().Perm(); perm&0077 != 0 {
		return fmt.Errorf("%s has mode %04o and is open to group or others, want 0600 or stricter", path, perm)
	}
	return nil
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
