package cmd_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

// TestCheck runs check against a fresh sandbox, compares its output with a
// golden fixture and asserts that it wrote nothing to the home or config
// dir. PATH is empty, so a check that ran git would fail.
func TestCheck(t *testing.T) {
	for _, tt := range []struct {
		name   string
		config map[string]string
		// env overrides environment variables; $HOME and $CONFIG are
		// expanded.
		env map[string]string
		// home holds files to create below the home dir first, and modes
		// sets their permission bits.
		home  map[string]string
		modes map[string]os.FileMode
	}{
		{
			name: "valid config passes",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo, bar]\n",
				"harnesses/claude-other.yaml": "runtime: claude\ndir: /opt/claude-other\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
				"catalog/skills/bar/SKILL.md": "bar\n",
			},
		},
		{
			name: "missing runtime is reported",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
		},
		{
			name: "missing bin is reported",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nbin: ~/nope-claude\n",
			},
		},
		{
			name: "a dir declared as bin is reported",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nbin: ~/claude-dir\n",
			},
			home: map[string]string{"claude-dir/inner": ""},
		},
		{
			name: "declared binary that exists passes",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nbin: ~/my-claude\n",
			},
			home:  map[string]string{"my-claude": "#!/bin/sh\n"},
			modes: map[string]os.FileMode{"my-claude": 0755},
		},
		{
			name:   "config dir without harness files passes",
			config: map[string]string{"catalog/skills/foo/SKILL.md": "foo\n"},
		},
		{
			name: "empty harness file is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "",
			},
		},
		{
			name: "runtime is required",
			config: map[string]string{
				"harnesses/claude-test.yaml": "dir: ~/.claude-test\n",
			},
		},
		{
			name: "unsupported runtime is rejected",
			config: map[string]string{
				"harnesses/cursor-test.yaml": "runtime: cursor\ndir: ~/.cursor-test\n",
			},
		},
		{
			name: "dir is required",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\n",
			},
		},
		{
			name: "relative dir is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: .claude-test\n",
			},
		},
		{
			name: "relative bin is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nbin: my-claude\n",
			},
		},
		{
			name: "unknown skill is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [missing]\n",
			},
		},
		{
			name: "duplicate skill reference is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo, foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
		},
		{
			name: "harness with bundles passes",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nbundles: [base]\nskills: [foo]\n",
				"catalog/bundles.yaml":        "base:\n  skills: [foo, bar]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
				"catalog/skills/bar/SKILL.md": "bar\n",
			},
		},
		{
			name: "unknown bundle is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nbundles: [missing]\n",
			},
		},
		{
			name: "duplicate bundle reference is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nbundles: [base, base]\n",
				"catalog/bundles.yaml":        "base:\n  skills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
		},
		{
			name: "unknown bundle member is rejected",
			config: map[string]string{
				"catalog/bundles.yaml":        "base:\n  skills: [foo, missing]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
		},
		{
			name: "duplicate bundle member is rejected",
			config: map[string]string{
				"catalog/bundles.yaml":        "base:\n  skills: [foo, foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
		},
		{
			name: "bundle referencing another bundle is rejected",
			config: map[string]string{
				"catalog/bundles.yaml":        "base:\n  skills: [foo]\nall:\n  bundles: [base]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
		},
		{
			name: "bundle naming another bundle as a skill is rejected",
			config: map[string]string{
				"catalog/bundles.yaml":        "base:\n  skills: [foo]\nall:\n  skills: [base]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
		},
		{
			name: "unknown bundle agent is rejected",
			config: map[string]string{
				"catalog/bundles.yaml": "base:\n  agents: [david]\n",
			},
		},
		{
			name: "duplicate bundle agent is rejected",
			config: map[string]string{
				"catalog/bundles.yaml":    "base:\n  agents: [david, david]\n",
				"catalog/agents/david.md": "---\nname: david\ndescription: Reviews code\n---\nYou review code.\n",
			},
		},
		{
			name: "unknown bundle mcp member is rejected",
			config: map[string]string{
				"catalog/bundles.yaml": "base:\n  mcp: [github]\n",
			},
		},
		{
			name: "unknown bundle field is rejected",
			config: map[string]string{
				"catalog/bundles.yaml": "base:\n  skill: [foo]\n",
			},
		},
		{
			name: "duplicate bundle name is rejected",
			config: map[string]string{
				"catalog/bundles.yaml":        "base:\n  skills: [foo]\nbase:\n  skills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
		},
		{
			name:   "empty bundles file passes",
			config: map[string]string{"catalog/bundles.yaml": ""},
		},
		{
			name: "bundle without members passes",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nbundles: [base]\n",
				"catalog/bundles.yaml":       "base:\n",
			},
		},
		{
			name:   "bundle without a name is rejected",
			config: map[string]string{"catalog/bundles.yaml": "\"\":\n  skills: []\n"},
		},
		{
			name:   "bundles file that is not a mapping is rejected",
			config: map[string]string{"catalog/bundles.yaml": "- base\n"},
		},
		{
			name: "valid agents pass",
			config: map[string]string{
				"harnesses/codex-test.yaml":  "runtime: codex\ndir: ~/.codex-test\nagents: [reviewer]\n",
				"catalog/agents/reviewer.md": "---\nname: reviewer\ndescription: Reviews code\nmodel: opus\n---\nYou review code.\n",
			},
		},
		{
			name: "unknown agent is rejected",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [missing]\n",
			},
		},
		{
			name: "duplicate agent reference is rejected",
			config: map[string]string{
				"harnesses/codex-test.yaml":  "runtime: codex\ndir: ~/.codex-test\nagents: [reviewer, reviewer]\n",
				"catalog/agents/reviewer.md": "---\nname: reviewer\ndescription: Reviews code\n---\nYou review code.\n",
			},
		},
		{
			name: "agent without a name is rejected",
			config: map[string]string{
				"catalog/agents/reviewer.md": "---\ndescription: Reviews code\n---\nYou review code.\n",
			},
		},
		{
			name: "agent with empty frontmatter is rejected",
			config: map[string]string{
				"catalog/agents/reviewer.md": "---\n---\nYou review code.\n",
			},
		},
		{
			name: "agent with a description that is not a string is rejected",
			config: map[string]string{
				"catalog/agents/reviewer.md": "---\nname: reviewer\ndescription: [a, b]\n---\nYou review code.\n",
			},
		},
		{
			name: "agent without a description is rejected",
			config: map[string]string{
				"catalog/agents/reviewer.md": "---\nname: reviewer\n---\nYou review code.\n",
			},
		},
		{
			name: "agent with an empty description is rejected",
			config: map[string]string{
				"catalog/agents/reviewer.md": "---\nname: reviewer\ndescription: \"  \"\n---\nYou review code.\n",
			},
		},
		{
			name: "agent without a body is rejected",
			config: map[string]string{
				"catalog/agents/reviewer.md": "---\nname: reviewer\ndescription: Reviews code\n---\n  \n",
			},
		},
		{
			name: "agent ending after its frontmatter is rejected",
			config: map[string]string{
				"catalog/agents/reviewer.md": "---\nname: reviewer\ndescription: Reviews code\n---",
			},
		},
		{
			name: "agent without frontmatter is rejected",
			config: map[string]string{
				"catalog/agents/reviewer.md": "You review code.\n",
			},
		},
		{
			name: "agent with unclosed frontmatter is rejected",
			config: map[string]string{
				"catalog/agents/reviewer.md": "---\nname: reviewer\ndescription: Reviews code\nYou review code.\n",
			},
		},
		{
			name: "agent with a name other than its file name is rejected",
			config: map[string]string{
				"catalog/agents/reviewer.md": "---\nname: critic\ndescription: Reviews code\n---\nYou review code.\n",
			},
		},
		{
			name: "agent with invalid frontmatter is rejected",
			config: map[string]string{
				"catalog/agents/reviewer.md": "---\nname: reviewer\ndescription: [\n---\nYou review code.\n",
			},
		},
		{
			name: "mcp servers and their references pass",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nbundles: [base]\nmcp: [github]\n",
				"catalog/bundles.yaml":       "base:\n  mcp: [github, local]\n",
				"catalog/mcp.yaml":           "github:\n  type: http\n  url: https://api.example.com/mcp\nlocal:\n  type: stdio\n  command: local-mcp\n  args: [--verbose]\n  env:\n    LOG_LEVEL: debug\n",
			},
		},
		{
			name: "unknown mcp server reference is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [github]\n",
			},
		},
		{
			name: "duplicate mcp server reference is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [github, github]\n",
				"catalog/mcp.yaml":           "github:\n  type: http\n  url: https://api.example.com/mcp\n",
			},
		},
		{
			name: "mcp server without a type is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "github:\n  url: https://api.example.com/mcp\n",
			},
		},
		{
			name: "mcp server of an unsupported type is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "github:\n  type: sse\n  url: https://api.example.com/mcp\n",
			},
		},
		{
			name: "http mcp server without a url is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "github:\n  type: http\n",
			},
		},
		{
			name: "http mcp server with a command is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "github:\n  type: http\n  url: https://api.example.com/mcp\n  command: github-mcp\n",
			},
		},
		{
			name: "http mcp server with removed bearerTokenEnv is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "github:\n  type: http\n  url: https://api.example.com/mcp\n  bearerTokenEnv: TOKEN\n",
			},
		},
		{
			name: "stdio mcp server without a command is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  args: [--verbose]\n",
			},
		},
		{
			name: "stdio mcp server with a url is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  url: https://api.example.com/mcp\n",
			},
		},
		{
			name: "stdio mcp env literal with dollar reference is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  env:\n    TOKEN: 'prefix-${SECRET}-suffix'\n",
			},
		},
		{
			name: "stdio mcp env literal with env reference is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  env:\n    TOKEN: 'Bearer {env:SECRET}'\n",
			},
		},
		{
			name: "stdio mcp env literal with file reference is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  env:\n    TOKEN: '{file:/private/token}'\n",
			},
		},
		{
			name: "stdio mcp env value with removed fromEnv is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  env:\n    GH_TOKEN: {fromEnv: GH_TOKEN}\n",
			},
		},
		{
			name: "stdio mcp env value from an empty file path is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  env:\n    GITHUB_TOKEN: {fromFile: \"\"}\n",
			},
		},
		{
			name: "stdio mcp env value from a file under an invalid shell name is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  env:\n    \"GITHUB}TOKEN\": {fromFile: ~/token}\n",
			},
		},
		{
			name: "stdio mcp env value from a missing file is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  env:\n    GITHUB_TOKEN: {fromFile: ~/.secrets/github}\n",
			},
		},
		{
			name: "mcp bearer token file with newline only content is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "github:\n  type: http\n  url: https://api.example.com/mcp\n  bearerTokenFile: ~/token\n",
			},
			home:  map[string]string{"token": "\n"},
			modes: map[string]os.FileMode{"token": 0600},
		},
		{
			name: "mcp bearer token file with two trailing newlines content is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "github:\n  type: http\n  url: https://api.example.com/mcp\n  bearerTokenFile: ~/token\n",
			},
			home:  map[string]string{"token": "token\n\n"},
			modes: map[string]os.FileMode{"token": 0600},
		},
		{
			name: "mcp bearer token file with control character content is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "github:\n  type: http\n  url: https://api.example.com/mcp\n  bearerTokenFile: ~/token\n",
			},
			home:  map[string]string{"token": "one\ttwo"},
			modes: map[string]os.FileMode{"token": 0600},
		},
		{
			name: "mcp bearer token file with backslash content is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "github:\n  type: http\n  url: https://api.example.com/mcp\n  bearerTokenFile: ~/token\n",
			},
			home:  map[string]string{"token": "one\\two"},
			modes: map[string]os.FileMode{"token": 0600},
		},
		{
			name: "mcp bearer token file with double quoted content is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "github:\n  type: http\n  url: https://api.example.com/mcp\n  bearerTokenFile: ~/token\n",
			},
			home:  map[string]string{"token": "\"token\""},
			modes: map[string]os.FileMode{"token": 0600},
		},
		{
			name: "mcp bearer token file with multiline content is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "github:\n  type: http\n  url: https://api.example.com/mcp\n  bearerTokenFile: ~/token\n",
			},
			home:  map[string]string{"token": "one\ntwo"},
			modes: map[string]os.FileMode{"token": 0600},
		},
		{
			name: "mcp bearer token file with group readable content is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "github:\n  type: http\n  url: https://api.example.com/mcp\n  bearerTokenFile: ~/token\n",
			},
			home:  map[string]string{"token": "token"},
			modes: map[string]os.FileMode{"token": 0640},
		},
		{
			name: "stdio mcp env value that is a number is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  env:\n    RETRIES: 3\n",
			},
		},
		{
			name: "mcp headers, cwd and timeouts pass",
			config: map[string]string{
				"catalog/mcp.yaml": "api:\n  type: http\n  url: https://api.example.com/mcp\n  headers:\n    X-Tenant: hearth\n    X-Api-Key: {fromFile: ~/key}\n  startupTimeout: 30s\n  toolTimeout: 5m\nlocal:\n  type: stdio\n  command: uv\n  args: [run, server]\n  cwd: ~/src/server\n  toolTimeout: 1s\n",
			},
			home:  map[string]string{"key": "sk-key\n"},
			modes: map[string]os.FileMode{"key": 0600},
		},
		{
			name: "mcp bearer token file with an authorization header is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "github:\n  type: http\n  url: https://api.example.com/mcp\n  bearerTokenFile: ~/token\n  headers:\n    authorization: Basic abc\n",
			},
			home:  map[string]string{"token": "token"},
			modes: map[string]os.FileMode{"token": 0600},
		},
		{
			name: "mcp headers that differ only in case are rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "api:\n  type: http\n  url: https://api.example.com/mcp\n  headers:\n    X-Tenant: one\n    x-tenant: two\n",
			},
		},
		{
			name: "mcp header with an invalid name is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "api:\n  type: http\n  url: https://api.example.com/mcp\n  headers:\n    \"X Tenant\": hearth\n",
			},
		},
		{
			name: "mcp header literal with a control character is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "api:\n  type: http\n  url: https://api.example.com/mcp\n  headers:\n    X-Tenant: \"one\\r\\nX-Injected: two\"\n",
			},
		},
		{
			name: "mcp header literal with non-ascii characters is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "api:\n  type: http\n  url: https://api.example.com/mcp\n  headers:\n    X-Name: Müller\n",
			},
		},
		{
			name: "mcp tool timeout finer than a millisecond is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  toolTimeout: 1500500us\n",
			},
		},
		{
			name: "mcp header literal with env reference is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "api:\n  type: http\n  url: https://api.example.com/mcp\n  headers:\n    X-Api-Key: '{env:API_KEY}'\n",
			},
		},
		{
			name: "mcp header value from a group readable file is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "api:\n  type: http\n  url: https://api.example.com/mcp\n  headers:\n    X-Api-Key: {fromFile: ~/key}\n",
			},
			home:  map[string]string{"key": "sk-key"},
			modes: map[string]os.FileMode{"key": 0640},
		},
		{
			name: "mcp header value that is a number is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "api:\n  type: http\n  url: https://api.example.com/mcp\n  headers:\n    X-Retries: 3\n",
			},
		},
		{
			name: "stdio mcp server with headers is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  headers:\n    X-Tenant: hearth\n",
			},
		},
		{
			name: "http mcp server with a cwd is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "api:\n  type: http\n  url: https://api.example.com/mcp\n  cwd: ~/src\n",
			},
		},
		{
			name: "stdio mcp server with a relative cwd is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  cwd: src/server\n",
			},
		},
		{
			name: "mcp tool timeout under one second is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  toolTimeout: 500ms\n",
			},
		},
		{
			name: "mcp startup timeout under one millisecond is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  startupTimeout: 500us\n",
			},
		},
		{
			name: "mcp timeout without a unit is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "local:\n  type: stdio\n  command: local-mcp\n  toolTimeout: 300\n",
			},
		},
		{
			name: "unknown mcp server field is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "github:\n  type: http\n  url: https://api.example.com/mcp\n  token: secret\n",
			},
		},
		{
			name: "mcp server without a name is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "\"\":\n  type: http\n  url: https://api.example.com/mcp\n",
			},
		},
		{
			name: "mcp file that is not a mapping is rejected",
			config: map[string]string{
				"catalog/mcp.yaml": "- github\n",
			},
		},
		{
			name: "settings, instructions and a private api key file pass",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\napiKeyFile: ~/key\ninstructions: instructions.md\nsettings:\n  model: opus\n  permissions:\n    deny: null\n",
				"instructions.md":            "Be concise.\n",
			},
			home: map[string]string{
				"key": "sk-test\n",
			},
			modes: map[string]os.FileMode{
				"key": 0600,
			},
		},
		{
			name: "missing api key file is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\napiKeyFile: ~/key\n",
			},
		},
		{
			name: "empty api key file is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\napiKeyFile: ~/key\n",
			},
			home: map[string]string{
				"key": "",
			},
			modes: map[string]os.FileMode{
				"key": 0600,
			},
		},
		{
			name: "api key file readable by its group is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\napiKeyFile: ~/key\n",
			},
			home: map[string]string{
				"key": "sk-test\n",
			},
			modes: map[string]os.FileMode{
				"key": 0640,
			},
		},
		{
			name: "api key file readable by others is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\napiKeyFile: ~/key\n",
			},
			home: map[string]string{
				"key": "sk-test\n",
			},
			modes: map[string]os.FileMode{
				"key": 0604,
			},
		},
		{
			name: "api key file that is a dir is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\napiKeyFile: ~/key\n",
			},
			home: map[string]string{
				"key/file": "sk-test\n",
			},
			modes: map[string]os.FileMode{
				"key": 0700,
			},
		},
		{
			name: "relative api key file is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\napiKeyFile: key\n",
			},
		},
		{
			name: "api key file of a codex harness is rejected",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\napiKeyFile: ~/key\n",
			},
			home: map[string]string{
				"key": "sk-test\n",
			},
			modes: map[string]os.FileMode{
				"key": 0600,
			},
		},
		{
			name: "apiKeyHelper setting next to an api key file is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\napiKeyFile: ~/key\nsettings:\n  apiKeyHelper: cat ~/other\n",
			},
			home: map[string]string{
				"key": "sk-test\n",
			},
			modes: map[string]os.FileMode{
				"key": 0600,
			},
		},
		{
			name: "mcpServers setting of a claude harness is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  mcpServers:\n    github:\n      type: http\n",
			},
		},
		{
			name: "mcp_servers setting of a codex harness is rejected",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nsettings:\n  mcp_servers:\n    github:\n      url: https://api.example.com/mcp\n",
			},
		},
		{
			name: "mcp setting of an opencode harness is rejected",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nsettings:\n  mcp: null\n",
			},
		},
		{
			name: "settings that are not a mapping are rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings: [model]\n",
			},
		},
		{
			name: "null in a settings list is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  permissions:\n    allow: [Read, null]\n",
			},
		},
		{
			name: "timestamp in settings is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  since: 2026-01-01\n",
			},
		},
		{
			name: "api key file writable by others is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\napiKeyFile: ~/key\n",
			},
			home:  map[string]string{"key": "sk-test\n"},
			modes: map[string]os.FileMode{"key": 0602},
		},
		{
			name: "empty map in settings is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  permissions: {}\n",
			},
		},
		{
			name: "null in a map in a settings list is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  hooks:\n  - matcher: null\n",
			},
		},
		{
			name: "nan in settings is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  ratio: .nan\n",
			},
		},
		{
			name: "integer too large for settings is rejected",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nsettings:\n  limit: 18446744073709551615\n",
			},
		},
		{
			name: "non-string key in settings is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  env:\n    1: one\n",
			},
		},
		{
			name: "t3 enabled rejects a quoted boolean",
			config: map[string]string{
				"harnesses/work.yaml": "runtime: codex\ndir: ~/.work\nt3: {enabled: 'false'}\n",
			},
		},
		{
			name: "t3 enabled rejects null",
			config: map[string]string{
				"harnesses/work.yaml": "runtime: codex\ndir: ~/.work\nt3: {enabled: null}\n",
			},
		},
		{
			name: "t3 enabled rejects yes",
			config: map[string]string{
				"harnesses/work.yaml": "runtime: codex\ndir: ~/.work\nt3: {enabled: yes}\n",
			},
		},
		{
			name: "t3 enabled rejects a number",
			config: map[string]string{
				"harnesses/work.yaml": "runtime: codex\ndir: ~/.work\nt3: {enabled: 1}\n",
			},
		},
		{
			name: "empty t3 block passes",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nt3: {}\n",
			},
		},
		{
			name: "env without a t3 block is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nenv:\n  LOG_LEVEL: debug\n",
			},
		},
		{
			name: "literal harness env with t3 is rejected without its value",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nenv:\n  TOKEN: sk-secret\nt3: {}\n",
			},
		},
		{
			name: "harness env fromFile with t3 is rejected without reading the file",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nenv:\n  TOKEN: {fromFile: ~/missing}\nt3: {}\n",
			},
		},
		{
			name: "harness name that is not a t3 instance id is rejected",
			config: map[string]string{
				"harnesses/1claude.yaml": "runtime: claude\ndir: ~/.claude-test\nt3: {}\n",
			},
		},
		{
			name: "explicit t3 id replaces invalid default",
			config: map[string]string{
				"harnesses/1claude.yaml": "runtime: claude\ndir: ~/.1claude\nt3: {id: claudeAgent_enmass}\n",
			},
		},
		{
			name: "invalid t3 id",
			config: map[string]string{
				"harnesses/a.yaml": "runtime: claude\ndir: ~/.a\nt3: {id: bad.id}\n",
			},
		},
		{
			name: "empty t3 id",
			config: map[string]string{
				"harnesses/a.yaml": "runtime: claude\ndir: ~/.a\nt3: {id: ''}\n",
			},
		},
		{
			name: "duplicate explicit t3 ids",
			config: map[string]string{
				"harnesses/a.yaml": "runtime: claude\ndir: ~/.a\nt3: {id: shared}\n",
				"harnesses/b.yaml": "runtime: claude\ndir: ~/.b\nt3: {id: shared}\n",
			},
		},
		{
			name: "explicit t3 id collides with default",
			config: map[string]string{
				"harnesses/a.yaml":     "runtime: claude\ndir: ~/.a\nt3: {id: codex}\n",
				"harnesses/codex.yaml": "runtime: codex\ndir: ~/.codex\nt3: {}\n",
			},
		},
		{
			name: "duplicate t3 favorite is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nt3:\n  favorites: [claude-opus-4-6, claude-opus-4-6]\n",
			},
		},
		{
			name: "empty t3 model is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nt3:\n  hiddenModels: [\" \"]\n",
			},
		},
		{
			name: "unknown t3 field is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nt3:\n  accentColor: blue\n",
			},
		},
		{
			name: "missing instructions file is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\ninstructions: instructions.md\n",
			},
		},
		{
			name: "instructions outside the config dir are rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\ninstructions: ../instructions.md\n",
			},
		},
		{
			name: "absolute instructions path is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\ninstructions: /etc/instructions.md\n",
			},
		},
		{
			name: "two harnesses sharing a dir are rejected",
			config: map[string]string{
				"harnesses/a.yaml": "runtime: claude\ndir: ~/.claude-test\n",
				"harnesses/b.yaml": "runtime: claude\ndir: ~/.claude-test/\n",
			},
		},
		{
			name: "field of the wrong type is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: foo\n",
			},
		},
		{
			name: "unknown field is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskill: [foo]\n",
			},
		},
		{
			name: "field in the wrong case is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "Runtime: claude\ndir: ~/.claude-test\n",
			},
		},
		{
			name: "second document is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n---\nskill: [foo]\n",
			},
		},
		{
			name: "duplicate field is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\ndir: ~/.claude-other\n",
			},
		},
		{
			name: "home dir as dir is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/\n",
			},
		},
		{
			name: "home dir with a trailing slash as dir is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/\n",
			},
			env: map[string]string{"HOME": "$HOME/"},
		},
		{
			name: "config dir as dir is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: $CONFIG\n",
			},
		},
		{
			name: "dir inside the config dir is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: $CONFIG/harnesses/claude-test\n",
			},
		},
		{
			name: "dir containing home is rejected",
			config: map[string]string{
				"harnesses/test.yaml": "runtime: codex\ndir: /\n",
			},
		},
		{
			name: "dir containing config is rejected",
			config: map[string]string{
				"harnesses/one.yaml": "runtime: codex\ndir: ~/parent\n",
			},
			home: map[string]string{"parent/config": "-> $CONFIG"},
			env:  map[string]string{"HARNESSY_CONFIG": "$HOME/parent/config"},
		},
		{
			name: "dir containing state is rejected",
			config: map[string]string{
				"harnesses/one.yaml": "runtime: codex\ndir: ~/.local\n",
			},
		},
		{
			name: "dir inside cache is rejected",
			config: map[string]string{
				"harnesses/one.yaml": "runtime: codex\ndir: ~/.cache/harnessy/new\n",
			},
		},
		{
			name: "nested harness dirs are rejected",
			config: map[string]string{
				"harnesses/one.yaml": "runtime: codex\ndir: ~/new\n",
				"harnesses/two.yaml": "runtime: codex\ndir: ~/new/sub\n",
			},
		},
		{
			name: "parent harness declared last is rejected",
			config: map[string]string{
				"harnesses/one.yaml": "runtime: codex\ndir: ~/new/sub\n",
				"harnesses/two.yaml": "runtime: codex\ndir: ~/new\n",
			},
		},
		{
			name: "alias of home is rejected",
			config: map[string]string{
				"harnesses/one.yaml": "runtime: codex\ndir: ~/alias\n",
			},
			home: map[string]string{"alias": "-> ."},
		},
		{
			name: "missing dir below config alias is rejected",
			config: map[string]string{
				"harnesses/one.yaml": "runtime: codex\ndir: ~/alias/new\n",
			},
			home: map[string]string{"alias": "-> $CONFIG"},
		},
		{
			name: "alias of missing state is rejected",
			config: map[string]string{
				"harnesses/one.yaml": "runtime: codex\ndir: ~/alias\n",
			},
			home: map[string]string{"alias": "-> .local/state/harnessy"},
		},
		{
			name: "harness nested via symlink is rejected",
			config: map[string]string{
				"harnesses/one.yaml": "runtime: codex\ndir: ~/real/new\n",
				"harnesses/two.yaml": "runtime: codex\ndir: ~/alias/new/sub\n",
			},
			home: map[string]string{"alias": "-> real", "real/file": ""},
		},
		{
			name: "cache reached through symlink is rejected",
			config: map[string]string{
				"harnesses/one.yaml": "runtime: codex\ndir: ~/real/harnessy\n",
			},
			home: map[string]string{".cache": "-> real", "real/file": ""},
		},
		{
			name: "alias containing linked config is rejected",
			config: map[string]string{
				"harnesses/one.yaml": "runtime: codex\ndir: ~/alias\n",
			},
			home: map[string]string{"parent/config": "-> $CONFIG", "alias": "-> parent"},
			env:  map[string]string{"HARNESSY_CONFIG": "$HOME/parent/config"},
		},
		{
			name: "sources and their lock pass without fetching",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo, baz]\n",
				"catalog/sources.yaml":       "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  paths:\n  - path: skills/foo\n  - path: skills/bar\n    as: baz\n",
				"harnessy.lock":              "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n    skills/bar: sha256:fb8d0dc93147af691b798f66392f03f4632f9221e53711949fad85d8426673aa\n",
			},
		},
		{
			name: "source without a lock entry is rejected",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  paths:\n  - path: skills/foo\n",
			},
		},
		{
			name: "lock entry with a different ref is rejected as stale",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: v2\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
		},
		{
			name: "lock entry with different paths is rejected as stale",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  paths:\n  - path: skills/foo\n  - path: skills/bar\n",
				"harnessy.lock":        "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
		},
		{
			name: "unknown field in the sources file is rejected",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  branch: main\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
		},
		{
			name: "unknown field in the lock file is rejected",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  date: today\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
		},
		{
			name: "source path outside the repo is rejected",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  paths:\n  - path: ../foo\n",
				"harnessy.lock":        "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    ../foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
		},
		{
			name: "source skill named like an own skill is rejected",
			config: map[string]string{
				"catalog/skills/foo/SKILL.md": "own\n",
				"catalog/sources.yaml":        "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":               "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
		},
		{
			name: "two source skills with the same name are rejected",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  paths:\n  - path: skills/foo\n  - path: skills/bar\n    as: foo\n",
				"harnessy.lock":        "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n    skills/bar: sha256:fb8d0dc93147af691b798f66392f03f4632f9221e53711949fad85d8426673aa\n",
			},
		},
		{
			name: "source ref read as a git option is rejected",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: '--upload-pack=touch pwned'\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: https://example.com/skills.git\n  ref: '--upload-pack=touch pwned'\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
		},
		{
			name: "source ref that is a revision expression is rejected",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: v1~1\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: https://example.com/skills.git\n  ref: v1~1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
		},
		{
			name: "source repo read as a git option is rejected",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: --config=x\n  ref: v1\n  paths:\n  - path: skills/foo\n",
			},
		},
		{
			name: "source path inside .git is rejected",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  paths:\n  - path: .git/hooks\n",
				"harnessy.lock":        "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    .git/hooks: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
		},
		{
			name: "source path with a glob character is rejected",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  paths:\n  - path: skills/*\n",
				"harnessy.lock":        "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    skills/*: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
		},
		{
			name: "lock commit that is not a full commit SHA is rejected",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: ../../escape\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
		},
		{
			name: "source with two lock entries is rejected",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
		},
		{
			name: "duplicate field in the sources file is rejected",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  ref: v2\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
		},
		{
			name: "second document in the lock file is rejected",
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: https://example.com/skills.git\n  ref: v1\n  commit: 0123456789abcdef0123456789abcdef01234567\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n---\nsources: []\n",
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, tt.config)
			s.populate(tt.home)
			for path, mode := range tt.modes {
				if err := os.Chmod(filepath.Join(s.home, path), mode); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("PATH", "")
			expand := strings.NewReplacer("$HOME", s.home, "$CONFIG", s.config)
			for key, value := range tt.env {
				t.Setenv(key, expand.Replace(value))
			}
			home, config := s.snapshot(s.home), s.snapshot(s.config)
			out := s.run("check")
			if diff := cmp.Diff(home, s.snapshot(s.home)); len(diff) > 0 {
				t.Errorf("check changed the home dir (-before +after):\n%s", diff)
			}
			if diff := cmp.Diff(config, s.snapshot(s.config)); len(diff) > 0 {
				t.Errorf("check changed the config dir (-before +after):\n%s", diff)
			}
			assertGolden(t, out)
		})
	}
}

func TestCheckDirCase(t *testing.T) {
	for _, tt := range []struct{ name, first, second, probe, alias string }{
		{"ascii", "Real/New", "real/new/sub", "Real", "real"},
		{"unicode", "Σ/New", "ς/new/sub", "Σ", "ς"},
		{"missing", "Real/Σ", "Real/ς/sub", "Real", "real"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, map[string]string{
				"harnesses/one.yaml": "runtime: codex\ndir: ~/" + tt.first + "\n",
				"harnesses/two.yaml": "runtime: codex\ndir: ~/" + tt.second + "\n",
			})
			s.populate(map[string]string{tt.probe + "/file": ""})
			name := "insensitive"
			if _, err := os.Stat(filepath.Join(s.home, tt.alias)); os.IsNotExist(err) {
				name = "sensitive"
			} else if err != nil {
				t.Fatal(err)
			}
			t.Run(name, func(t *testing.T) { assertGolden(t, s.run("check")) })
		})
	}
}
