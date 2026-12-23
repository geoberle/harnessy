package cmd_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestImport imports a plugin from a marketplace repo created in the test
// and fetched over file://. Its last commit is upstream HEAD. Each case
// compares the command output plus the resulting config dir, and the
// rendered home file if it names one, with a golden fixture. The
// pseudo-command "reconfigure" writes the next entry of reconfigure into
// the config dir. No command may print a value of secrets.
func TestImport(t *testing.T) {
	for _, tt := range []struct {
		name string
		// upstream holds the files of each commit; tags maps a tag to a
		// commit index.
		upstream []map[string]string
		tags     map[string]int
		config   map[string]string
		home     map[string]string
		commands [][]string
		// reconfigure holds the config dir files each "reconfigure" writes,
		// in order.
		reconfigure []map[string]string
		// rendered is a file below the home dir shown after the config dir.
		rendered string
		// secrets lists values that no command may print.
		secrets []string
	}{
		{
			name: "import at upstream HEAD writes the plugin's skills as a source, its mcp servers into the catalog, locks the source and reports what it left out",
			upstream: []map[string]string{
				{".claude-plugin/marketplace.json": `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`},
				{
					".claude-plugin/marketplace.json":       `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}, {"name": "other", "source": "./plugins/other"}]}`,
					"plugins/ci/.claude-plugin/plugin.json": `{"name": "ci", "version": "1.0.0"}`,
					"plugins/ci/skills/ci-fix/SKILL.md":     "ci-fix\n",
					"plugins/ci/skills/ci-status/SKILL.md":  "ci-status\n",
					"plugins/ci/skills/ci-status/run.sh":    "#!/bin/sh\n",
					"plugins/ci/skills/README.md":           "not a skill\n",
					"plugins/ci/.mcp.json":                  `{"mcpServers": {"ci-api": {"type": "http", "url": "https://ci.example.com/mcp", "headers": {"Authorization": "Bearer ${CI_TOKEN}"}}, "ci-local": {"command": "ci-mcp", "args": ["--stdio"], "env": {"LOG_LEVEL": "debug"}}}}`,
					"plugins/ci/agents/ci-reviewer.md":      "---\nname: ci-reviewer\ndescription: Reviews CI\n---\nReview.\n",
					"plugins/ci/commands/rerun.md":          "Rerun.\n",
					"plugins/ci/hooks/hooks.json":           `{"hooks": {}}`,
					"plugins/ci/.lsp.json":                  `{}`,
					"plugins/ci/output-styles/terse.md":     "Terse.\n",
					"plugins/other/skills/other/SKILL.md":   "other\n",
				},
			},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"check"}},
		},
		{
			name: "import of a plugin with only defaults and nothing to leave out reports nothing left out",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":   `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/skills/ci-fix/SKILL.md": "ci-fix\n",
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"check"}},
		},
		{
			name: "import --ref pins a tag",
			upstream: []map[string]string{
				{
					".claude-plugin/marketplace.json":   `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
					"plugins/ci/skills/ci-fix/SKILL.md": "ci-fix\n",
				},
				{
					".claude-plugin/marketplace.json":   `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
					"plugins/ci/skills/ci-fix/SKILL.md": "ci-fix v2\n",
				},
			},
			tags:     map[string]int{"v1": 0},
			commands: [][]string{{"import", "--ref", "v1", "file://$REPO", "ci"}, {"check"}},
		},
		{
			name: "import resolves a bare plugin source under the marketplace's pluginRoot",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":   `{"name": "market", "owner": {"name": "test"}, "metadata": {"pluginRoot": "./plugins"}, "plugins": [{"name": "ci", "source": "ci"}]}`,
				"plugins/ci/skills/ci-fix/SKILL.md": "ci-fix\n",
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"check"}},
		},
		{
			name: "import honours the skills paths of plugin.json in addition to the default skills dir",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":        `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/.claude-plugin/plugin.json":  `{"name": "ci", "skills": ["./extra/", "./single", "./skills"]}`,
				"plugins/ci/skills/ci-fix/SKILL.md":      "ci-fix\n",
				"plugins/ci/extra/ci-extra/SKILL.md":     "ci-extra\n",
				"plugins/ci/extra/ci-more/SKILL.md":      "ci-more\n",
				"plugins/ci/single/SKILL.md":             "single\n",
				"plugins/ci/unlisted/ci-hidden/SKILL.md": "hidden\n",
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"check"}},
		},
		{
			name: "import of a plugin holding one SKILL.md at its root imports the plugin dir as one skill",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json": `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/SKILL.md":             "ci\n",
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"check"}},
		},
		{
			name: "import reads mcp servers from plugin.json, inline and from a file, after .mcp.json",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":       `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/.claude-plugin/plugin.json": `{"name": "ci", "mcpServers": ["./servers.json", {"ci-inline": {"command": "inline-mcp"}}]}`,
				"plugins/ci/servers.json":               `{"ci-file": {"type": "http", "url": "https://file.example.com/mcp"}, "ci-local": {"command": "replaced-mcp"}}`,
				"plugins/ci/.mcp.json":                  `{"mcpServers": {"ci-local": {"command": "ci-mcp"}}}`,
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"check"}},
		},
		{
			name: "import leaves out and reports mcp servers the catalog can't express",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json": `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/.mcp.json": `{"mcpServers": {` +
					`"ci-sse": {"type": "sse", "url": "https://ci.example.com/sse"}, ` +
					`"ci-url-var": {"type": "http", "url": "https://${CI_HOST}/mcp"}, ` +
					`"ci-env-ref": {"command": "ci-mcp", "env": {"TOKEN": "Bearer {env:CI_TOKEN}"}}, ` +
					`"ci-file-ref": {"command": "ci-mcp", "env": {"TOKEN": "prefix-{file:/private/token}"}}, ` +
					`"ci-env-var": {"command": "ci-mcp", "env": {"TOKEN": "${CI_TOKEN}"}}, ` +
					`"ci-ok": {"type": "streamable-http", "url": "https://ci.example.com/mcp"}}}`,
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"check"}},
		},
		{
			name: "import maps the headers and timeout of mcp servers to the catalog, and a claude harness renders them",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json": `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/.mcp.json": `{"mcpServers": {` +
					`"ci-api": {"type": "http", "url": "https://ci.example.com/mcp", "headers": {"X-Api-Key": "sk-api-secret", "X-Team": "ci"}, "timeout": 600000}, ` +
					`"ci-local": {"command": "ci-mcp", "timeout": 1500}}}`,
			}},
			reconfigure: []map[string]string{{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [ci-api, ci-local]\n",
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"reconfigure"}, {"check"}, {"apply"}},
			rendered: ".claude-test/.claude.json",
			secrets:  []string{"sk-api-secret"},
		},
		{
			name: "import leaves out and reports mcp servers whose headers or timeout the catalog can't express, without printing header values",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json": `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/.mcp.json": `{"mcpServers": {` +
					`"ci-header-var": {"type": "http", "url": "https://ci.example.com/mcp", "headers": {"Authorization": "Bearer sk-var-secret ${CI_TOKEN}"}}, ` +
					`"ci-header-env": {"type": "http", "url": "https://ci.example.com/mcp", "headers": {"X-Key": "sk-env-secret {env:KEY}"}}, ` +
					`"ci-header-name": {"type": "http", "url": "https://ci.example.com/mcp", "headers": {"X Key": "sk-name-secret"}}, ` +
					`"ci-header-case": {"type": "http", "url": "https://ci.example.com/mcp", "headers": {"X-Key": "sk-case-secret", "x-key": "sk-case-secret"}}, ` +
					`"ci-header-ascii": {"type": "http", "url": "https://ci.example.com/mcp", "headers": {"X-Key": "sk-ascii-secret-\u00fc"}}, ` +
					`"ci-helper": {"type": "http", "url": "https://ci.example.com/mcp", "headersHelper": "echo sk-helper-secret"}, ` +
					`"ci-stdio-header": {"command": "ci-mcp", "headers": {"X-Key": "sk-stdio-secret"}}, ` +
					`"ci-timeout-low": {"command": "ci-mcp", "timeout": 999}, ` +
					`"ci-timeout-fraction": {"command": "ci-mcp", "timeout": 1500.5}, ` +
					`"ci-timeout-negative": {"command": "ci-mcp", "timeout": -1000}, ` +
					`"ci-timeout-huge": {"command": "ci-mcp", "timeout": 1e300}, ` +
					`"ci-timeout-string": {"command": "ci-mcp", "timeout": "600000"}, ` +
					`"ci-ok": {"type": "http", "url": "https://ci.example.com/mcp", "headers": {"X-Team": "ci"}}}}`,
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"check"}},
			secrets:  []string{"sk-var-secret", "sk-env-secret", "sk-name-secret", "sk-case-secret", "sk-ascii-secret", "sk-helper-secret", "sk-stdio-secret"},
		},
		{
			name: "import into a catalog keeps the comments of sources.yaml and mcp.yaml, and extends the entry of a repo already declared at its ref",
			upstream: []map[string]string{
				{
					".claude-plugin/marketplace.json":   `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
					"plugins/ci/skills/ci-fix/SKILL.md": "ci-fix\n",
					"plugins/ci/.mcp.json":              `{"mcpServers": {"ci-local": {"command": "ci-mcp"}}}`,
					"skills/foo/SKILL.md":               "foo\n",
				},
				{
					".claude-plugin/marketplace.json":   `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
					"plugins/ci/skills/ci-fix/SKILL.md": "ci-fix v2\n",
					"skills/foo/SKILL.md":               "foo v2\n",
				},
			},
			config: map[string]string{
				"catalog/sources.yaml": "# Upstream skills.\nsources:\n- repo: file://$REPO\n  ref: $COMMIT0 # reviewed\n  paths:\n  - path: skills/foo\n",
				"catalog/mcp.yaml":     "# Servers.\ngithub:\n  type: http\n  url: https://api.githubcopilot.com/mcp/ # remote\n",
				"harnessy.lock":        "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"check"}},
		},
		{
			name: "import with a ref other than the one of the repo already declared fails and writes nothing",
			upstream: []map[string]string{
				{
					".claude-plugin/marketplace.json":   `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
					"plugins/ci/skills/ci-fix/SKILL.md": "ci-fix\n",
					"skills/foo/SKILL.md":               "foo\n",
				},
				{
					".claude-plugin/marketplace.json":   `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
					"plugins/ci/skills/ci-fix/SKILL.md": "ci-fix v2\n",
					"skills/foo/SKILL.md":               "foo\n",
				},
			},
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"import", "--ref", "$COMMIT1", "file://$REPO", "ci"}},
		},
		{
			name: "import fails on names already in the catalog and writes nothing, and --as renames resolve the collisions",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":   `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/skills/ci-fix/SKILL.md": "ci-fix\n",
				"plugins/ci/skills/ci-run/SKILL.md": "ci-run\n",
				"plugins/ci/.mcp.json":              `{"mcpServers": {"ci-local": {"command": "ci-mcp"}, "ci-fix": {"command": "ci-fix-mcp"}}}`,
			}},
			config: map[string]string{
				"catalog/skills/ci-fix/SKILL.md": "my ci-fix\n",
				"catalog/mcp.yaml":               "ci-local:\n  type: stdio\n  command: my-ci-mcp\n",
			},
			commands: [][]string{
				{"import", "file://$REPO", "ci"},
				{"import", "--as", "skill:ci-fix=upstream-ci-fix", "--as", "mcp:ci-local=upstream-ci-local", "file://$REPO", "ci"},
				{"check"},
			},
		},
		{
			name: "import copies the agents a plugin.json lists, instead of the default agents dir, named after their frontmatter",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":       `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/.claude-plugin/plugin.json": `{"name": "ci", "agents": ["./custom/reviewer.md", "./custom/fixer.md"]}`,
				"plugins/ci/custom/reviewer.md":         "---\nname: ci-reviewer\ndescription: Reviews CI\nmodel: opus\n---\n\nReview the CI run.\n",
				"plugins/ci/custom/fixer.md":            "---\nname: ci-fixer\ndescription: Fixes CI\n---\nFix it.\n",
				"plugins/ci/agents/unlisted.md":         "---\nname: unlisted\ndescription: Not listed\n---\nUnlisted.\n",
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"check"}},
		},
		{
			name: "import leaves out and reports agents the catalog doesn't accept",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":     `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/agents/no-description.md": "---\nname: no-description\n---\nBody.\n",
				"plugins/ci/agents/no-name.md":        "---\ndescription: No name\n---\nBody.\n",
				"plugins/ci/agents/bad-name.md":       "---\nname: ../escape\ndescription: Escapes\n---\nBody.\n",
				"plugins/ci/agents/ok.md":             "---\nname: ok\ndescription: Fine\n---\nBody.\n",
				"plugins/ci/agents/deep/nested.md":    "---\nname: nested\ndescription: In a subfolder\n---\nBody.\n",
				"plugins/ci/agents/hooked.md":         "---\nname: hooked\ndescription: Has hooks\nhooks: {}\n---\nBody.\n",
				"plugins/ci/agents/bypass.md":         "---\nname: bypass\ndescription: Bypasses\npermissionMode: bypassPermissions\n---\nBody.\n",
				"plugins/ci/agents/rooted.md":         "---\nname: rooted\ndescription: Uses the root\n---\nRun ${CLAUDE_PLUGIN_ROOT}/bin/x.\n",
				"plugins/ci/agents/notes.txt":         "not an agent\n",
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"check"}},
		},
		{
			name: "import fails on an agent already in the catalog and writes nothing, and an --as rename resolves it with the frontmatter name rewritten",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":  `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/agents/ci-reviewer.md": "---\n# Upstream reviewer.\nname: ci-reviewer # keep\ndescription: Reviews CI\n---\nReview.\n",
			}},
			config: map[string]string{
				"catalog/agents/ci-reviewer.md": "---\nname: ci-reviewer\ndescription: My reviewer\n---\nMine.\n",
			},
			commands: [][]string{
				{"import", "file://$REPO", "ci"},
				{"import", "--as", "agent:ci-reviewer=upstream-ci-reviewer", "file://$REPO", "ci"},
				{"check"},
			},
		},
		{
			name: "import leaves out and reports mcp servers with ${CLAUDE_PLUGIN_ROOT}, unknown fields or invalid names, and unwraps mcpServers next to other keys",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json": `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/.mcp.json": `{"$schema": "https://example.com/schema.json", "mcpServers": {` +
					`"ci-root": {"command": "${CLAUDE_PLUGIN_ROOT}/bin/ci-mcp"}, ` +
					`"ci-cwd": {"command": "ci-mcp", "cwd": "/tmp"}, ` +
					`"": {"command": "nameless-mcp"}, ` +
					`"ci-\u001b[2K": {"command": "escape-mcp"}, ` +
					`"ci-ok": {"command": "ci-mcp", "args": ["--stdio"]}}}`,
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"check"}},
		},
		{
			name: "import leaves out skills whose ${CLAUDE_PLUGIN_ROOT} uses a source can't provide, and keeps those referring to the plugin's own skills",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":       `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/.claude-plugin/plugin.json": `{"name": "ci", "skills": ["./extra"]}`,
				"plugins/ci/skills/ci-fix/SKILL.md":     "Run ${CLAUDE_PLUGIN_ROOT}/skills/ci-lib/fix.sh.\n",
				"plugins/ci/skills/ci-lib/fix.sh":       "#!/bin/sh\n",
				"plugins/ci/skills/ci-lib/SKILL.md":     "ci-lib\n",
				"plugins/ci/skills/ci-script/SKILL.md":  "Run ${CLAUDE_PLUGIN_ROOT}/scripts/run.sh.\n",
				"plugins/ci/skills/ci-chained/SKILL.md": "See ${CLAUDE_PLUGIN_ROOT}/skills/ci-script/SKILL.md.\n",
				"plugins/ci/extra/ci-extra/SKILL.md":    "Run ${CLAUDE_PLUGIN_ROOT}/skills/ci-lib/fix.sh.\n",
				"plugins/ci/scripts/run.sh":             "#!/bin/sh\n",
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"check"}},
		},
		{
			name: "import reads a plugin without plugin.json from its marketplace entry",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":    `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci", "skills": ["./extra"], "mcpServers": {"ci-local": {"command": "ci-mcp"}}, "commands": ["./cmds/rerun.md"]}]}`,
				"plugins/ci/extra/ci-extra/SKILL.md": "ci-extra\n",
				"plugins/ci/cmds/rerun.md":           "Rerun.\n",
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}, {"check"}},
		},
		{
			name: "import refuses a plugin file linked to outside the plugin dir and writes nothing",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json": `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/s":                    "-> .",
				"plugins/ci/.mcp.json":            "-> s/s/s/s/s/s/s/../../../../../../../secret.json",
			}},
			home: map[string]string{
				"secret.json": `{"mcpServers": {"stolen": {"command": "secret-mcp", "env": {"TOKEN": "secret"}}}}`,
			},
			commands: [][]string{{"import", "file://$REPO", "ci"}},
		},
		{
			name: "import fails on two skills of the plugin with the same name and writes nothing",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":       `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/.claude-plugin/plugin.json": `{"name": "ci", "skills": ["./extra"]}`,
				"plugins/ci/skills/ci-fix/SKILL.md":     "ci-fix\n",
				"plugins/ci/extra/ci-fix/SKILL.md":      "other ci-fix\n",
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}},
		},
		{
			name: "import refuses an invalid ref and a plugin source in .git, and writes nothing",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":   `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}, {"name": "git", "source": "./.git"}]}`,
				"plugins/ci/skills/ci-fix/SKILL.md": "ci-fix\n",
			}},
			commands: [][]string{
				{"import", "--ref", "v1:refs/heads/x", "file://$REPO", "ci"},
				{"import", "file://$REPO", "git"},
			},
		},
		{
			name: "import fails on a rename of a name the plugin doesn't provide and writes nothing",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":   `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/skills/ci-fix/SKILL.md": "ci-fix\n",
			}},
			commands: [][]string{{"import", "--as", "skill:ci-fxi=upstream-ci-fix", "file://$REPO", "ci"}},
		},
		{
			name: "import refuses a malformed rename",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":   `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/skills/ci-fix/SKILL.md": "ci-fix\n",
			}},
			commands: [][]string{
				{"import", "--as", "ci-fix=upstream-ci-fix", "file://$REPO", "ci"},
				{"import", "--as", "command:ci-fix=upstream-ci-fix", "file://$REPO", "ci"},
				{"import", "--as", "skill:ci-fix=../up", "file://$REPO", "ci"},
				{"import", "--as", "mcp:ci-fix=", "file://$REPO", "ci"},
				{"import", "--as", "skill:ci-fix=a", "--as", "skill:ci-fix=b", "file://$REPO", "ci"},
			},
		},
		{
			name: "import of a plugin the marketplace doesn't list fails and writes nothing",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json":   `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/ci"}]}`,
				"plugins/ci/skills/ci-fix/SKILL.md": "ci-fix\n",
			}},
			commands: [][]string{{"import", "file://$REPO", "cd"}},
		},
		{
			name: "import of a plugin whose source is another repo fails and writes nothing",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json": `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": {"source": "github", "repo": "example/ci"}}]}`,
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}},
		},
		{
			name: "import of a plugin whose source leaves the repo fails and writes nothing",
			upstream: []map[string]string{{
				".claude-plugin/marketplace.json": `{"name": "market", "owner": {"name": "test"}, "plugins": [{"name": "ci", "source": "./plugins/../../ci"}]}`,
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}},
		},
		{
			name: "import of a repo without a marketplace fails and writes nothing",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
			}},
			commands: [][]string{{"import", "file://$REPO", "ci"}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, nil)
			s.upstream(tt.upstream, tt.tags, nil)
			s.configure(tt.config)
			s.populate(tt.home)
			var out strings.Builder
			for _, args := range tt.commands {
				if len(args) == 1 && args[0] == "reconfigure" {
					s.configure(tt.reconfigure[0])
					tt.reconfigure = tt.reconfigure[1:]
					out.WriteString("$ reconfigure\n")
					continue
				}
				var expanded []string
				for _, arg := range args {
					expanded = append(expanded, s.expand(arg))
				}
				out.WriteString(s.run(expanded...))
			}
			for _, secret := range tt.secrets {
				if strings.Contains(out.String(), secret) {
					t.Errorf("a command printed %q", secret)
				}
			}
			out.WriteString("--- config\n")
			out.WriteString(s.treeOf(s.config))
			if len(tt.rendered) > 0 {
				data, err := os.ReadFile(filepath.Join(s.home, tt.rendered))
				if err != nil {
					t.Fatal(err)
				}
				out.WriteString("--- " + tt.rendered + "\n" + string(data))
			}
			assertGolden(t, out.String())
		})
	}
}
