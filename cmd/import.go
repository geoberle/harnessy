package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/geoberle/harnessy/internal/config"
	"github.com/geoberle/harnessy/internal/importer"
	"github.com/geoberle/harnessy/internal/source"
	"github.com/spf13/cobra"
)

func newImportCommand() *cobra.Command {
	o := &RawOptions{}
	cmd := &cobra.Command{
		Use:   "import <repo> <plugin>",
		Short: "Turn a plugin from a marketplace repo into catalog entries",
		Long: `Read the marketplace of repo, .claude-plugin/marketplace.json, at a pinned
commit, and turn its plugin into ordinary catalog entries: the plugin's
skills become paths of the repo's source in catalog/sources.yaml, locked in
harnessy.lock, its agents copies in catalog/agents, and its MCP servers
entries of catalog/mcp.yaml. import reports what it didn't import, such as
commands, hooks, LSP servers and output styles.

The repo is pinned to --ref, or to the ref sources.yaml declares for it, or
else to upstream HEAD, written as a full commit SHA. A name the catalog
already has fails the import; rename it with --as skill:<name>=<new name>,
agent:<name>=<new name> or mcp:<name>=<new name>. A renamed agent's
frontmatter name is rewritten to match.

import writes nothing unless every check passes and every fetch succeeds,
and a write that fails restores the files written before it. It rolls out
nothing:
review with harnessy plan, then run harnessy apply.`,
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			o.Repo, o.Plugin = args[0], args[1]
			validated, err := o.Validate()
			if err != nil {
				return err
			}
			return validated.Import(cmd.Context(), cmd.OutOrStdout())
		},
	}
	bindOptions(o, cmd)
	cmd.Flags().StringVar(&o.Ref, "ref", o.Ref, "Full commit SHA or tag to import at")
	cmd.Flags().StringArrayVar(&o.As, "as", o.As, "Rename an imported resource, as skill:<name>=<new name>, agent:<name>=<new name> or mcp:<name>=<new name>; repeatable")
	return cmd
}

// parseRenames reads each kind:name=new rename into the map of its kind.
func parseRenames(renames []string) (skills, agents, mcp map[string]string, err error) {
	skills, agents, mcp = map[string]string{}, map[string]string{}, map[string]string{}
	for _, rename := range renames {
		kind, rest, _ := strings.Cut(rename, ":")
		name, as, ok := strings.Cut(rest, "=")
		var into map[string]string
		switch kind {
		case "skill":
			into = skills
			ok = ok && source.ValidName(as)
		case "agent":
			into = agents
			ok = ok && source.ValidName(as)
		case "mcp":
			into = mcp
			ok = ok && importer.ValidMCPName(as)
		default:
			return nil, nil, nil, fmt.Errorf("--as %s: must start with skill:, agent: or mcp:", rename)
		}
		if !ok || len(name) == 0 {
			return nil, nil, nil, fmt.Errorf("--as %s: must be %s:<name>=<new name>, with a valid new name", rename, kind)
		}
		if _, dup := into[name]; dup {
			return nil, nil, nil, fmt.Errorf("--as %s: %s %s renamed twice", rename, kind, name)
		}
		into[name] = as
	}
	return skills, agents, mcp, nil
}

// Import imports the plugin and reports what it wrote and what it left
// out.
func (o *ValidatedOptions) Import(ctx context.Context, out io.Writer) error {
	result, err := importer.Import(ctx, o.ConfigDir, o.Home, o.Store, o.Repo, o.Plugin, importer.Options{Ref: o.Ref, SkillAs: o.SkillAs, AgentAs: o.AgentAs, MCPAs: o.MCPAs})
	if err != nil {
		return err
	}
	var lines []string
	add := func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	add("imported plugin %s from %s at ref %s, commit %s", o.Plugin, result.Source.Repo, result.Source.Ref, result.Source.Commit)
	for _, p := range result.Source.Paths {
		add("skill %s: path %s", p.Name(), p.Path)
	}
	for _, agent := range result.Agents {
		if agent.As == agent.Name {
			add("agent %s", agent.Name)
		} else {
			add("agent %s: renamed from %s", agent.As, agent.Name)
		}
	}
	for _, server := range result.MCP {
		line := "mcp server " + server.As
		if server.As != server.Name {
			line += " (renamed from " + server.Name + ")"
		}
		s := result.Servers[server.As]
		if s.Type == config.MCPHTTP {
			add("%s: http %s", line, s.URL)
		} else {
			add("%s: stdio %s", line, strings.Join(append([]string{s.Command}, s.Args...), " "))
		}
	}
	for _, left := range result.Left {
		add("not imported: %s", left)
	}
	var b strings.Builder
	for _, line := range lines {
		b.WriteString(printable(line) + "\n")
	}
	_, err = io.WriteString(out, b.String())
	return err
}

// printable escapes the control characters of a line, which may carry
// names and paths from upstream, so that they can't drive the terminal.
func printable(line string) string {
	var b strings.Builder
	for _, r := range line {
		if unicode.IsControl(r) {
			fmt.Fprintf(&b, "\\u%04x", r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
