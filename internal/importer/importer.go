// Package importer turns a plugin from a Claude marketplace repo into
// ordinary catalog entries: its skills become paths of a source, its
// agents files in catalog/agents and its MCP servers entries of
// catalog/mcp.yaml. What the catalog has no kind for is left out and
// reported.
package importer

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/geoberle/harnessy/internal/config"
	"github.com/geoberle/harnessy/internal/source"
)

// Options tune an import.
type Options struct {
	// Ref pins the repo: a full commit SHA or a tag. Empty means the ref
	// sources.yaml declares for the repo, or else upstream HEAD.
	Ref string
	// SkillAs, AgentAs and MCPAs map a name the plugin provides to the
	// name it takes in the catalog.
	SkillAs map[string]string
	AgentAs map[string]string
	MCPAs   map[string]string
}

// Result is what an import wrote and what it left out.
type Result struct {
	// Source carries the repo, ref and commit, and the paths of the
	// plugin's skills.
	Source source.Source
	// Agents are the plugin's agents copied into catalog/agents.
	Agents []Imported
	// MCP are the plugin's MCP servers written to catalog/mcp.yaml.
	MCP []Imported
	// Servers maps the catalog name of each of MCP to what it runs.
	Servers map[string]config.MCPServer
	// Left lists what was not imported, one item each.
	Left []string
}

// Imported is a resource the plugin names Name and the catalog As.
type Imported struct {
	Name string
	As   string
}

// ValidMCPName accepts an MCP server name that is not empty and holds no
// control characters.
func ValidMCPName(name string) bool {
	return len(name) > 0 && !strings.ContainsFunc(name, unicode.IsControl)
}

// components are the component fields of plugin.json, which a marketplace
// entry may carry as well.
type components struct {
	Skills       json.RawMessage `json:"skills"`
	MCPServers   json.RawMessage `json:"mcpServers"`
	Agents       json.RawMessage `json:"agents"`
	Commands     json.RawMessage `json:"commands"`
	Hooks        json.RawMessage `json:"hooks"`
	LSPServers   json.RawMessage `json:"lspServers"`
	OutputStyles json.RawMessage `json:"outputStyles"`
}

type marketplace struct {
	Metadata struct {
		PluginRoot string `json:"pluginRoot"`
	} `json:"metadata"`
	Plugins []marketplaceEntry `json:"plugins"`
}

type marketplaceEntry struct {
	Name   string          `json:"name"`
	Source json.RawMessage `json:"source"`
	components
}

// mcpEntry is a server as .mcp.json declares it.
type mcpEntry struct {
	Type          string            `json:"type"`
	URL           string            `json:"url"`
	Headers       map[string]string `json:"headers"`
	HeadersHelper string            `json:"headersHelper"`
	Command       string            `json:"command"`
	Args          []string          `json:"args"`
	Env           map[string]string `json:"env"`
	// Timeout is the tool call timeout in milliseconds.
	Timeout *float64 `json:"timeout"`
}

// ignoredAgentFields are the frontmatter fields Claude ignores in a
// plugin's agents. An own agent would honour them, so an agent that sets
// one is not imported.
var ignoredAgentFields = []string{"hooks", "initialPrompt", "mcpServers", "permissionMode"}

// Import reads the marketplace of repo at a pinned commit, and writes the
// skills, agents and MCP servers of its plugin into the catalog of
// configDir and the lock. A name the catalog already has fails the import,
// unless Options renames it. Nothing is written unless every check passes
// and every fetch succeeds; a write that fails restores the files written
// before it. Nothing is rolled out.
func Import(ctx context.Context, configDir, home string, store source.Store, repo, plugin string, o Options) (Result, error) {
	if len(o.Ref) > 0 && !source.ValidRef(o.Ref) {
		return Result{}, fmt.Errorf("ref %q must be a full commit SHA or a tag name", o.Ref)
	}
	cfg, err := config.Load(configDir, home, store)
	if err != nil {
		return Result{}, err
	}
	pinned := source.Source{Repo: repo, Ref: o.Ref}
	var declared []source.Path
	for _, src := range cfg.Catalog.Sources {
		if src.Repo != repo {
			continue
		}
		if len(o.Ref) > 0 && o.Ref != src.Ref {
			return Result{}, fmt.Errorf("source %s: declared at ref %s, not %s; import at that ref, or run harnessy update %s first", repo, src.Ref, o.Ref, repo)
		}
		pinned.Ref, pinned.Commit, declared = src.Ref, src.Commit, src.Paths
	}
	pinned, marketDir, err := fetch(ctx, store, pinned, ".claude-plugin")
	if err != nil {
		return Result{}, fmt.Errorf("marketplace: %w", err)
	}
	entry, dir, err := findPlugin(marketDir, plugin)
	if err != nil {
		return Result{}, err
	}
	pinned, pluginDir, err := fetch(ctx, store, pinned, dir)
	if err != nil {
		return Result{}, fmt.Errorf("plugin %s: %w", plugin, err)
	}
	root, err := os.OpenRoot(pluginDir)
	if err != nil {
		return Result{}, err
	}
	defer root.Close()
	p, err := readPlugin(root.FS(), entry)
	if err != nil {
		return Result{}, fmt.Errorf("plugin %s: %w", plugin, err)
	}
	result := Result{Source: source.Source{Repo: repo, Ref: pinned.Ref, Commit: pinned.Commit}, Servers: map[string]config.MCPServer{}}
	skillPaths, left := checkSkills(store, pinned, declared, dir, p.skills)
	result.Left = append(p.left, left...)

	var errs []error
	skills := map[string]bool{}
	for _, repoPath := range skillPaths {
		name := path.Base(repoPath)
		as := o.SkillAs[name]
		final := cmp.Or(as, name)
		switch {
		case slices.ContainsFunc(declared, func(d source.Path) bool { return d.Path == repoPath }):
			errs = append(errs, fmt.Errorf("skill %q: path %s is already declared by source %s", name, repoPath, repo))
		case skills[final]:
			errs = append(errs, fmt.Errorf("skill %q: provided twice by the plugin, under the same name, so --as can't tell them apart", final))
		case len(cfg.Catalog.Skills[final]) > 0:
			errs = append(errs, fmt.Errorf("skill %q: already in the catalog; rename it with --as skill:%s=<name>", final, name))
		}
		skills[final] = true
		result.Source.Paths = append(result.Source.Paths, source.Path{Path: repoPath, As: as})
	}
	agentsDir := filepath.Join(configDir, "catalog", "agents")
	agents := map[string][]byte{}
	for _, agent := range p.agents {
		final := cmp.Or(o.AgentAs[agent.name], agent.name)
		_, err := os.Lstat(filepath.Join(agentsDir, final+".md"))
		switch {
		case agents[final] != nil:
			errs = append(errs, fmt.Errorf("agent %q: provided twice by the plugin, under the same name, so --as can't tell them apart", final))
		case err == nil:
			errs = append(errs, fmt.Errorf("agent %q: already in the catalog; rename it with --as agent:%s=<name>", final, agent.name))
		case !errors.Is(err, fs.ErrNotExist):
			errs = append(errs, err)
		}
		data := agent.data
		if final != agent.name {
			if data, err = renameAgent(agent.data, final); err != nil {
				errs = append(errs, fmt.Errorf("agent %q: %w", agent.name, err))
			}
		}
		agents[final] = data
		result.Agents = append(result.Agents, Imported{Name: agent.name, As: final})
	}
	for _, name := range sortedKeys(p.mcp) {
		final := cmp.Or(o.MCPAs[name], name)
		if _, ok := cfg.Catalog.MCP[final]; ok {
			errs = append(errs, fmt.Errorf("mcp server %q: already in the catalog; rename it with --as mcp:%s=<name>", final, name))
		}
		if _, ok := result.Servers[final]; ok {
			errs = append(errs, fmt.Errorf("mcp server %q: provided twice by the plugin; rename one with --as mcp:%s=<name>", final, name))
		}
		result.Servers[final] = p.mcp[name]
		result.MCP = append(result.MCP, Imported{Name: name, As: final})
	}
	for _, name := range sortedKeys(o.SkillAs) {
		if !slices.ContainsFunc(skillPaths, func(repoPath string) bool { return path.Base(repoPath) == name }) {
			errs = append(errs, fmt.Errorf("--as skill:%s: the plugin provides no such skill", name))
		}
	}
	for _, name := range sortedKeys(o.AgentAs) {
		if !slices.ContainsFunc(p.agents, func(a agentFile) bool { return a.name == name }) {
			errs = append(errs, fmt.Errorf("--as agent:%s: the plugin provides no such agent", name))
		}
	}
	for _, name := range sortedKeys(o.MCPAs) {
		if _, ok := p.mcp[name]; !ok {
			errs = append(errs, fmt.Errorf("--as mcp:%s: the plugin provides no such mcp server", name))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return Result{}, fmt.Errorf("plugin %s: %w", plugin, err)
	}

	mcpPath := filepath.Join(configDir, "catalog", "mcp.yaml")
	var mcpDoc *yaml.Node
	if len(result.Servers) > 0 {
		if mcpDoc, err = addServers(mcpPath, result.Servers); err != nil {
			return Result{}, fmt.Errorf("mcp file %s: %w", mcpPath, err)
		}
	}
	var locked source.Source
	if len(result.Source.Paths) > 0 {
		locked, err = store.Lock(ctx, source.Source{Repo: repo, Ref: pinned.Ref, Commit: pinned.Commit, Paths: append(slices.Clone(declared), result.Source.Paths...)})
		if err != nil {
			return Result{}, fmt.Errorf("source %s: %w", repo, err)
		}
	}
	if err := write(configDir, agentsDir, agents, mcpPath, mcpDoc, locked); err != nil {
		return Result{}, err
	}
	return result, nil
}

// write writes the new agent files, then mcp.yaml unless mcpDoc is nil,
// then the source and the lock unless locked has no paths. When a write fails, it removes the agent files it created and puts
// back the content of the files it changed.
func write(configDir, agentsDir string, agents map[string][]byte, mcpPath string, mcpDoc *yaml.Node, locked source.Source) (err error) {
	var created []string
	saved := map[string][]byte{}
	defer func() {
		if err == nil {
			return
		}
		for _, file := range created {
			os.Remove(file)
		}
		for file, data := range saved {
			if data == nil {
				os.Remove(file)
			} else {
				os.WriteFile(file, data, 0644)
			}
		}
	}()
	save := func(file string) error {
		data, err := os.ReadFile(file)
		if errors.Is(err, fs.ErrNotExist) {
			saved[file] = nil
			return nil
		}
		saved[file] = data
		return err
	}
	if err := os.MkdirAll(filepath.Join(configDir, "catalog"), 0755); err != nil {
		return err
	}
	if len(agents) > 0 {
		if err := os.MkdirAll(agentsDir, 0755); err != nil {
			return err
		}
	}
	for _, name := range sortedKeys(agents) {
		file := filepath.Join(agentsDir, name+".md")
		if err := writeNew(file, agents[name]); err != nil {
			return err
		}
		created = append(created, file)
	}
	if mcpDoc != nil {
		if err := save(mcpPath); err != nil {
			return err
		}
		if err := source.WriteYAML(mcpPath, mcpDoc); err != nil {
			return err
		}
	}
	if len(locked.Paths) > 0 {
		for _, file := range []string{filepath.Join(configDir, "harnessy.lock"), filepath.Join(configDir, "catalog", "sources.yaml")} {
			if err := save(file); err != nil {
				return err
			}
		}
		if err := source.Add(configDir, locked); err != nil {
			return err
		}
	}
	return nil
}

// writeNew writes a file that must not exist yet.
func writeNew(file string, data []byte) error {
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// renameAgent returns the agent file with the name in its frontmatter set
// to name, replacing the whole name line, and checks that the catalog
// accepts it under that name.
func renameAgent(data []byte, name string) ([]byte, error) {
	lines := strings.SplitAfter(string(data), "\n")
	for i := 1; i < len(lines) && strings.TrimSuffix(lines[i], "\n") != "---"; i++ {
		if strings.HasPrefix(lines[i], "name:") {
			lines[i] = "name: " + name + "\n"
			break
		}
	}
	renamed := []byte(strings.Join(lines, ""))
	got, _, err := config.ParseAgent(renamed)
	if err != nil {
		return nil, err
	}
	if got != name {
		return nil, fmt.Errorf("its frontmatter name can't be set to %s", name)
	}
	return renamed, nil
}

// fetch fetches one dir of the pinned repo into the cache, and returns the
// repo pinned to the commit its ref resolves to, upstream HEAD's without a
// ref, and the dir's path in the cache.
func fetch(ctx context.Context, store source.Store, pinned source.Source, dir string) (source.Source, string, error) {
	src := pinned
	src.Paths = []source.Path{{Path: dir}}
	var err error
	if len(src.Ref) == 0 {
		src, err = store.LockHead(ctx, src)
	} else {
		src, err = store.Lock(ctx, src)
	}
	if err != nil {
		return source.Source{}, "", err
	}
	pinned.Ref, pinned.Commit = src.Ref, src.Commit
	return pinned, store.SkillDir(src, src.Paths[0]), nil
}

// findPlugin returns the plugin's marketplace entry and its dir, relative
// to the repo root, reading marketplace.json from marketDir.
func findPlugin(marketDir, plugin string) (marketplaceEntry, string, error) {
	root, err := os.OpenRoot(marketDir)
	if err != nil {
		return marketplaceEntry{}, "", fmt.Errorf("marketplace: %w", err)
	}
	defer root.Close()
	data, err := root.ReadFile("marketplace.json")
	if err != nil {
		return marketplaceEntry{}, "", fmt.Errorf("marketplace: %w", err)
	}
	var m marketplace
	if err := json.Unmarshal(data, &m); err != nil {
		return marketplaceEntry{}, "", fmt.Errorf("marketplace .claude-plugin/marketplace.json: %w", err)
	}
	i := slices.IndexFunc(m.Plugins, func(e marketplaceEntry) bool { return e.Name == plugin })
	if i < 0 {
		return marketplaceEntry{}, "", fmt.Errorf("plugin %s: the marketplace lists no such plugin", plugin)
	}
	entry := m.Plugins[i]
	var src string
	if err := json.Unmarshal(entry.Source, &src); err != nil {
		return marketplaceEntry{}, "", fmt.Errorf("plugin %s: its source is not a dir of this repo; import it from the repo that holds it", plugin)
	}
	rel, ok := strings.CutPrefix(src, "./")
	switch {
	case ok || src == ".":
	case len(m.Metadata.PluginRoot) > 0 && !strings.Contains(src, "/"):
		rel = path.Join(m.Metadata.PluginRoot, src)
	default:
		return marketplaceEntry{}, "", fmt.Errorf("plugin %s: source %q must start with ./", plugin, src)
	}
	dir := path.Clean(rel)
	if dir == "." {
		return marketplaceEntry{}, "", fmt.Errorf("plugin %s: a plugin at the repo root can't be imported", plugin)
	}
	if !source.ValidPath(dir) {
		return marketplaceEntry{}, "", fmt.Errorf("plugin %s: source %q must be a dir inside the repo, outside .git and without glob or control characters", plugin, src)
	}
	return entry, dir, nil
}

// checkSkills returns the repo path of each of the plugin's skills that a
// source can provide, and says why each other one can't. A skill that uses
// ${CLAUDE_PLUGIN_ROOT} may only refer to skill dirs the source declares,
// so leaving one out can leave out the skills that refer to it.
func checkSkills(store source.Store, pinned source.Source, declared []source.Path, dir string, rels []string) ([]string, []string) {
	var paths, left []string
	for _, rel := range rels {
		repoPath := path.Join(dir, rel)
		if !source.ValidPath(repoPath) {
			left = append(left, fmt.Sprintf("skill %s (its path must be without glob or control characters)", repoPath))
			continue
		}
		paths = append(paths, repoPath)
	}
	for {
		candidate := pinned
		candidate.Paths = slices.Clone(declared)
		for _, p := range paths {
			candidate.Paths = append(candidate.Paths, source.Path{Path: p})
		}
		kept := paths[:0:0]
		for _, p := range paths {
			if _, err := store.Skill(candidate, source.Path{Path: p}); err != nil {
				left = append(left, fmt.Sprintf("skill %s (%v)", p, err))
				continue
			}
			kept = append(kept, p)
		}
		if len(kept) == len(paths) {
			return paths, left
		}
		paths = kept
	}
}

// pluginContent is what a plugin dir provides.
type pluginContent struct {
	// skills are skill dirs relative to the plugin root.
	skills []string
	agents []agentFile
	mcp    map[string]config.MCPServer
	left   []string
}

// agentFile is an agent the plugin provides, named by its frontmatter.
type agentFile struct {
	name string
	data []byte
}

// readPlugin reads the plugin in root, which refuses links that leave it.
// Without plugin.json, the marketplace entry is the manifest; with it, the
// entry's component paths add to the manifest's, except for MCP and LSP
// servers.
func readPlugin(root fs.FS, entry marketplaceEntry) (pluginContent, error) {
	manifests := []components{entry.components}
	data, err := fs.ReadFile(root, ".claude-plugin/plugin.json")
	switch {
	case err == nil:
		var manifest components
		if err := json.Unmarshal(data, &manifest); err != nil {
			return pluginContent{}, fmt.Errorf(".claude-plugin/plugin.json: %w", err)
		}
		entry.MCPServers, entry.LSPServers = nil, nil
		manifests = []components{manifest, entry.components}
	case !errors.Is(err, fs.ErrNotExist):
		return pluginContent{}, err
	}
	p := pluginContent{mcp: map[string]config.MCPServer{}}
	if err := p.readSkills(root, manifests); err != nil {
		return pluginContent{}, fmt.Errorf("skills: %w", err)
	}
	if err := p.readAgents(root, manifests); err != nil {
		return pluginContent{}, fmt.Errorf("agents: %w", err)
	}
	if err := p.readMCP(root, manifests); err != nil {
		return pluginContent{}, fmt.Errorf("mcp servers: %w", err)
	}
	for _, kind := range []struct {
		name  string
		field func(components) json.RawMessage
		dflt  string
	}{
		{name: "commands", field: func(c components) json.RawMessage { return c.Commands }, dflt: "commands"},
		{name: "hooks", field: func(c components) json.RawMessage { return c.Hooks }, dflt: "hooks/hooks.json"},
		{name: "lsp servers", field: func(c components) json.RawMessage { return c.LSPServers }, dflt: ".lsp.json"},
		{name: "output styles", field: func(c components) json.RawMessage { return c.OutputStyles }, dflt: "output-styles"},
	} {
		var where []string
		if _, err := fs.Lstat(root, kind.dflt); err == nil {
			where = append(where, kind.dflt)
		}
		if slices.ContainsFunc(manifests, func(c components) bool { return len(kind.field(c)) > 0 }) {
			where = append(where, "the manifest")
		}
		if len(where) > 0 {
			p.left = append(p.left, fmt.Sprintf("%s (%s)", kind.name, strings.Join(where, ", ")))
		}
	}
	return p, nil
}

// readSkills scans the default skills dir and every skills path of the
// manifests. A plugin with only a SKILL.md at its root is one skill.
func (p *pluginContent) readSkills(root fs.FS, manifests []components) error {
	var custom []string
	for _, m := range manifests {
		paths, err := pathList(m.Skills)
		if err != nil {
			return err
		}
		custom = append(custom, paths...)
	}
	if isDir(root, "skills") {
		if err := p.scan(root, "skills"); err != nil {
			return err
		}
	} else if len(custom) == 0 && isFile(root, "SKILL.md") {
		p.skills = append(p.skills, ".")
	}
	for _, c := range custom {
		rel, err := local(c)
		if err != nil {
			return err
		}
		if !isDir(root, rel) {
			return fmt.Errorf("path %q is not a dir", c)
		}
		if err := p.scan(root, rel); err != nil {
			return err
		}
	}
	return nil
}

// scan adds rel when it holds a SKILL.md, or else each dir below it that
// does.
func (p *pluginContent) scan(root fs.FS, rel string) error {
	add := func(dir string) {
		if !slices.Contains(p.skills, dir) {
			p.skills = append(p.skills, dir)
		}
	}
	if isFile(root, path.Join(rel, "SKILL.md")) {
		add(rel)
		return nil
	}
	entries, err := fs.ReadDir(root, rel)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() && isFile(root, path.Join(rel, e.Name(), "SKILL.md")) {
			add(path.Join(rel, e.Name()))
		}
	}
	return nil
}

// readAgents reads the agent files the manifests list or else, without a
// list, every .md file below the default agents dir. An agent the catalog
// doesn't accept, or one that relies on what Claude gives only plugin
// agents, is left out.
func (p *pluginContent) readAgents(root fs.FS, manifests []components) error {
	var files []string
	for _, m := range manifests {
		paths, err := pathList(m.Agents)
		if err != nil {
			return err
		}
		for _, file := range paths {
			rel, err := local(file)
			if err != nil {
				return err
			}
			if !strings.HasSuffix(rel, ".md") || !isFile(root, rel) {
				return fmt.Errorf("path %q is not an .md file", file)
			}
			files = append(files, rel)
		}
	}
	if len(files) == 0 && isDir(root, "agents") {
		err := fs.WalkDir(root, "agents", func(rel string, e fs.DirEntry, err error) error {
			if err == nil && strings.HasSuffix(rel, ".md") && e.Type().IsRegular() {
				files = append(files, rel)
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	for _, rel := range files {
		data, err := fs.ReadFile(root, rel)
		if err != nil {
			return err
		}
		name, agent, err := config.ParseAgent(data)
		ignored := slices.IndexFunc(agent.ExtraFields, func(field string) bool { return slices.Contains(ignoredAgentFields, field) })
		switch {
		case err != nil:
			p.left = append(p.left, fmt.Sprintf("agent %s (%v)", rel, err))
		case !source.ValidName(name) || strings.ContainsFunc(name, unicode.IsControl):
			p.left = append(p.left, fmt.Sprintf("agent %s (name %q is not a valid file name)", rel, name))
		case ignored >= 0:
			p.left = append(p.left, fmt.Sprintf("agent %s (it sets %s, which Claude ignores for plugin agents but not for catalog agents)", rel, agent.ExtraFields[ignored]))
		case bytes.Contains(data, []byte("${CLAUDE_PLUGIN_ROOT}")) || bytes.Contains(data, []byte("${user_config.")):
			p.left = append(p.left, fmt.Sprintf("agent %s (it uses ${CLAUDE_PLUGIN_ROOT} or ${user_config...}, which only plugin agents get)", rel))
		default:
			p.agents = append(p.agents, agentFile{name: name, data: data})
		}
	}
	return nil
}

// readMCP reads .mcp.json, then the mcpServers of each manifest; a server
// declared later replaces one of the same name.
func (p *pluginContent) readMCP(root fs.FS, manifests []components) error {
	entries := map[string]json.RawMessage{}
	if err := readServerFile(root, ".mcp.json", entries); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for _, m := range manifests {
		if len(m.MCPServers) == 0 {
			continue
		}
		var list []json.RawMessage
		if err := json.Unmarshal(m.MCPServers, &list); err != nil {
			list = []json.RawMessage{m.MCPServers}
		}
		for _, item := range list {
			var file string
			if json.Unmarshal(item, &file) == nil {
				if !strings.HasSuffix(file, ".json") {
					p.left = append(p.left, fmt.Sprintf("mcp servers (%s: only JSON files are read)", file))
					continue
				}
				rel, err := local(file)
				if err != nil {
					return err
				}
				if err := readServerFile(root, rel, entries); err != nil {
					return err
				}
				continue
			}
			if err := decodeServers(item, entries); err != nil {
				return fmt.Errorf("the manifest: %w", err)
			}
		}
	}
	for _, name := range sortedKeys(entries) {
		if !ValidMCPName(name) {
			p.left = append(p.left, fmt.Sprintf("mcp server %q (not a valid name)", name))
			continue
		}
		server, reason := convert(entries[name])
		if len(reason) > 0 {
			p.left = append(p.left, fmt.Sprintf("mcp server %s (%s)", name, reason))
			continue
		}
		p.mcp[name] = server
	}
	return nil
}

func readServerFile(root fs.FS, rel string, entries map[string]json.RawMessage) error {
	data, err := fs.ReadFile(root, rel)
	if err != nil {
		return err
	}
	if err := decodeServers(data, entries); err != nil {
		return fmt.Errorf("%s: %w", rel, err)
	}
	return nil
}

// decodeServers adds the servers of a map from name to server, which may
// be wrapped in an mcpServers key, to entries.
func decodeServers(data []byte, entries map[string]json.RawMessage) error {
	var servers map[string]json.RawMessage
	if err := json.Unmarshal(data, &servers); err != nil {
		return err
	}
	if wrapped, ok := servers["mcpServers"]; ok {
		servers = nil
		if err := json.Unmarshal(wrapped, &servers); err != nil {
			return fmt.Errorf("mcpServers: %w", err)
		}
	}
	for name, raw := range servers {
		entries[name] = raw
	}
	return nil
}

// convert maps a server to its catalog entry, or says why the catalog
// can't express it. A reason never holds a header value, which may be a
// secret.
func convert(raw json.RawMessage) (config.MCPServer, string) {
	var e mcpEntry
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&e); err != nil {
		return config.MCPServer{}, err.Error()
	}
	var headers map[string]config.MCPValue
	if len(e.Headers) > 0 {
		headers = map[string]config.MCPValue{}
	}
	for name, value := range e.Headers {
		headers[name] = config.MCPValue{Literal: value}
	}
	var server config.MCPServer
	switch {
	case e.Type == "stdio" || (len(e.Type) == 0 && len(e.Command) > 0):
		if len(e.Command) == 0 {
			return config.MCPServer{}, "no command"
		}
		values := append([]string{e.Command}, e.Args...)
		for _, name := range sortedKeys(e.Env) {
			values = append(values, e.Env[name])
		}
		if slices.ContainsFunc(values, func(v string) bool { return strings.Contains(v, "${") }) {
			return config.MCPServer{}, "its command, args or env use ${...} substitution, which catalog/mcp.yaml can't express"
		}
		// Headers stay for the catalog check to reject.
		server = config.MCPServer{Type: config.MCPStdio, Command: e.Command, Args: e.Args, Headers: headers}
		if len(e.Env) > 0 {
			server.Env = map[string]config.MCPValue{}
		}
		for name, value := range e.Env {
			server.Env[name] = config.MCPValue{Literal: value}
		}
	case e.Type == "http" || e.Type == "streamable-http":
		if len(e.URL) == 0 {
			return config.MCPServer{}, "no url"
		}
		if strings.Contains(e.URL, "${") {
			return config.MCPServer{}, "its url uses ${...} substitution, which catalog/mcp.yaml can't express"
		}
		if len(e.HeadersHelper) > 0 {
			return config.MCPServer{}, "headersHelper is not supported"
		}
		server = config.MCPServer{Type: config.MCPHTTP, URL: e.URL, Headers: headers}
	case len(e.Type) == 0:
		return config.MCPServer{}, "neither a command nor a type"
	default:
		return config.MCPServer{}, fmt.Sprintf("type %s is not supported", e.Type)
	}
	// The catalog's own checks; with literals only, no home is needed.
	if err := config.CheckMCPServer(&server, ""); err != nil {
		return config.MCPServer{}, err.Error()
	}
	if e.Timeout == nil {
		return server, ""
	}
	ms := *e.Timeout
	if ms != math.Trunc(ms) {
		return config.MCPServer{}, "timeout: must be a whole number of milliseconds"
	}
	// The bound keeps the conversion to a Duration from overflowing.
	if math.Abs(ms) > float64(math.MaxInt64/int64(time.Millisecond)) {
		return config.MCPServer{}, "timeout: too large"
	}
	timeout := time.Duration(ms) * time.Millisecond
	server.ToolTimeout = &timeout
	if err := config.CheckMCPServer(&server, ""); err != nil {
		return config.MCPServer{}, "timeout: " + err.Error()
	}
	return server, ""
}

// addServers returns the YAML node tree of the mcp file with the servers
// appended, sorted by name. Comments survive.
func addServers(file string, servers map[string]config.MCPServer) (*yaml.Node, error) {
	var doc yaml.Node
	data, err := os.ReadFile(file)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	if len(doc.Content) == 0 {
		doc = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil, fmt.Errorf("must be a mapping")
	}
	for _, name := range sortedKeys(servers) {
		var value yaml.Node
		if err := value.Encode(servers[name]); err != nil {
			return nil, err
		}
		root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: name}, &value)
	}
	return &doc, nil
}

// pathList decodes a path or a list of paths.
func pathList(raw json.RawMessage) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}, nil
	}
	var many []string
	if err := json.Unmarshal(raw, &many); err != nil {
		return nil, fmt.Errorf("must be a path or a list of paths")
	}
	return many, nil
}

// local resolves a manifest path, which starts with ./, to a slash path
// inside the plugin root.
func local(p string) (string, error) {
	rel, ok := strings.CutPrefix(p, "./")
	if !ok && p != "." {
		return "", fmt.Errorf("path %q must start with ./", p)
	}
	rel = path.Clean(rel)
	if !fs.ValidPath(rel) {
		return "", fmt.Errorf("path %q leaves the plugin dir", p)
	}
	return rel, nil
}

func isDir(root fs.FS, rel string) bool {
	info, err := fs.Stat(root, rel)
	return err == nil && info.IsDir()
}

func isFile(root fs.FS, rel string) bool {
	info, err := fs.Stat(root, rel)
	return err == nil && info.Mode().IsRegular()
}

func sortedKeys[T any](m map[string]T) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
