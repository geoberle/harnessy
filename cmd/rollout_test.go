package cmd_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// TestRollout runs commands against a fresh sandbox and compares their
// output plus the resulting home tree with a golden fixture.
func TestRollout(t *testing.T) {
	for _, tt := range []struct {
		name   string
		config map[string]string
		// home holds files and links (values starting with "-> ") to create
		// below the home dir first; $HOME and $CONFIG are expanded.
		home map[string]string
		// modes sets the permission bits of home entries after they are
		// created.
		modes map[string]os.FileMode
		// hashed lists string values, with $HOME and $CONFIG expanded,
		// whose content hash in the rollout record depends on the sandbox
		// dirs; the golden shows hash("<value>") in its place.
		hashed []string
		// changedAfterPlan holds files and links to put below the home dir
		// once apply planned, before it writes anything; $HOME and $CONFIG
		// are expanded.
		changedAfterPlan map[string]string
		// hashedJSON lists values as compact JSON with sorted keys, with
		// $HOME and $CONFIG expanded, whose content hash in the rollout
		// record depends on the sandbox dirs; the golden shows
		// hash(<value>) in its place.
		hashedJSON []string
		// secrets lists values that no command may print and that neither
		// T3's settings file nor a rollout record may hold.
		secrets  []string
		commands [][]string
	}{
		{
			name: "plan lists skill links and writes nothing",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo, bar]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
				"catalog/skills/bar/SKILL.md": "bar\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "apply creates the harness dir skill links and rollout record",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo, bar]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
				"catalog/skills/bar/SKILL.md": "bar\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "own skill that uses CLAUDE_PLUGIN_ROOT is linked as-is",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "Run ${CLAUDE_PLUGIN_ROOT}/scripts/foo.sh.\n",
			},
			commands: [][]string{{"check"}, {"apply"}},
		},
		{
			name: "apply rolls out skills to a codex harness in its own skills dir",
			config: map[string]string{
				"harnesses/codex-test.yaml":   "runtime: codex\ndir: ~/.codex-test\nskills: [foo, bar]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
				"catalog/skills/bar/SKILL.md": "bar\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply rolls out skills to an opencode harness in its isolated config dir",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nskills: [foo, bar]\n",
				"catalog/skills/foo/SKILL.md":  "foo\n",
				"catalog/skills/bar/SKILL.md":  "bar\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply rolls out the skills of a bundle plus individual skills once each",
			config: map[string]string{
				"harnesses/claude-test.yaml":     "runtime: claude\ndir: ~/.claude-test\nbundles: [base, review]\nskills: [foo, qux]\n",
				"catalog/bundles.yaml":           "base:\n  skills: [foo, bar]\nreview:\n  skills: [bar, baz]\n",
				"catalog/skills/foo/SKILL.md":    "foo\n",
				"catalog/skills/bar/SKILL.md":    "bar\n",
				"catalog/skills/baz/SKILL.md":    "baz\n",
				"catalog/skills/qux/SKILL.md":    "qux\n",
				"catalog/skills/unused/SKILL.md": "unused\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply rolls out the agents of a bundle plus individual agents once each",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nbundles: [review]\nagents: [steve]\n",
				"catalog/bundles.yaml":      "review:\n  agents: [david, steve]\n",
				"catalog/agents/david.md":   "---\nname: david\ndescription: Reviews APIs\ntools: Read\n---\nYou review APIs.\n",
				"catalog/agents/steve.md":   "---\nname: steve\ndescription: Reviews design\nmodel: opus\n---\nYou review design.\n",
				"catalog/agents/unused.md":  "---\nname: unused\ndescription: Unused\n---\nUnused.\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply rolls out a bundle to a codex harness without individual skills",
			config: map[string]string{
				"harnesses/codex-test.yaml":   "runtime: codex\ndir: ~/.codex-test\nbundles: [base]\n",
				"catalog/bundles.yaml":        "base:\n  skills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply links agents into a claude harness as-is",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nagents: [reviewer]\n",
				"catalog/agents/reviewer.md": "---\nname: reviewer\ndescription: Reviews code\nmodel: opus\ntools: Read, Grep\ncolor: blue\n---\n\nYou review code.\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "apply converts agents to toml in a codex harness and reports dropped fields",
			config: map[string]string{
				"harnesses/codex-test.yaml":  "runtime: codex\ndir: ~/.codex-test\nagents: [reviewer]\n",
				"catalog/agents/reviewer.md": "---\nname: reviewer\ndescription: Reviews code\nmodel: opus\ntools: Read, Grep\ncolor: blue\n---\n\nYou review code.\n\nBe \"strict\" about \\\\ escapes.\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "apply converts agents to opencode markdown in its isolated config dir and reports dropped fields",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nagents: [reviewer]\n",
				"catalog/agents/reviewer.md":   "---\nname: reviewer\ndescription: Reviews code\nmodel: opus\ntools: Read, Grep\ncolor: blue\n---\n\nYou review code.\n\nBe \"strict\" about \\\\ escapes.\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "agent without other fields drops nothing",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "editing a catalog agent updates the converted file",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: New\n---\nDo it.\n",
			},
			home: map[string]string{
				".codex-test/agents/plain.toml":                 "name = 'plain'\ndescription = 'Old'\ndeveloper_instructions = \"\"\"\nDo it.\n\"\"\"\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "agents/plain.toml", "hash": "sha256:09b0574b59befc72bb2d0fd609111502931a5f31cb3ed5e141deb3900ae2d227"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "owned agent file changed since the last rollout stops the rollout",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".codex-test/agents/plain.toml":                 "hand-edited\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "agents/plain.toml", "hash": "sha256:0000000000000000000000000000000000000000000000000000000000000000"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "unowned file at an agent path stops the rollout",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".codex-test/agents/plain.toml": "hand-made\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "symlink at an agent path stops the rollout",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".codex-test/agents/plain.toml": "-> $HOME/elsewhere.toml",
				"elsewhere.toml":                "elsewhere\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "identical unowned agent file is adopted",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nagents: [plain]\n",
				"catalog/agents/plain.md":      "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".opencode-test/config/opencode/agents/plain.md": "---\ndescription: Plain\nmode: subagent\n---\n\nDo it.\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "dropping an agent reference removes its link from a claude harness",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
				"catalog/agents/plain.md":    "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".claude-test/agents/plain.md":                   "-> $CONFIG/catalog/agents/plain.md",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "links": [{"path": "agents/plain.md", "target": "$CONFIG/catalog/agents/plain.md"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "dropping an agent reference removes its file from a codex harness",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".codex-test/agents/plain.toml":                 "x\n",
				".codex-test/agents/hand-made.toml":             "hand-made\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "agents/plain.toml", "hash": "sha256:73cb3858a687a8494ca3323053016282f3dad39d42cf62ca4e79dda2aac7d9ac"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "dropping an agent reference removes its file from an opencode harness",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\n",
				"catalog/agents/plain.md":      "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".opencode-test/config/opencode/agents/plain.md":   "x\n",
				".local/state/harnessy/records/opencode-test.json": `{"dir": "$HOME/.opencode-test", "files": [{"path": "config/opencode/agents/plain.md", "hash": "sha256:73cb3858a687a8494ca3323053016282f3dad39d42cf62ca4e79dda2aac7d9ac"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "dropped agent whose file changed since the last rollout stops the rollout",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\n",
			},
			home: map[string]string{
				".codex-test/agents/plain.toml":                 "hand-edited\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "agents/plain.toml", "hash": "sha256:73cb3858a687a8494ca3323053016282f3dad39d42cf62ca4e79dda2aac7d9ac"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "dropped agent whose file became a symlink stops the rollout",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\n",
			},
			home: map[string]string{
				".codex-test/agents/plain.toml":                 "-> $HOME/elsewhere.toml",
				"elsewhere.toml":                                "x\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "agents/plain.toml", "hash": "sha256:73cb3858a687a8494ca3323053016282f3dad39d42cf62ca4e79dda2aac7d9ac"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "dropped agent whose file is already gone is dropped from the record",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\n",
			},
			home: map[string]string{
				".codex-test/config.toml":                       "",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "agents/plain.toml", "hash": "sha256:73cb3858a687a8494ca3323053016282f3dad39d42cf62ca4e79dda2aac7d9ac"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "owned agent file whose mode changed is written again",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".codex-test/agents/plain.toml":                 "name = 'plain'\ndescription = 'Plain'\ndeveloper_instructions = \"\"\"\nDo it.\n\"\"\"\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "agents/plain.toml", "hash": "sha256:678265ec9d5e300d059d101db1fca892aeac369699274527bdb7644e1b15a315"}]}` + "\n",
			},
			modes:    map[string]os.FileMode{".codex-test/agents/plain.toml": 0600},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "unowned agent file with the same content but another mode stops the rollout",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".codex-test/agents/plain.toml": "name = 'plain'\ndescription = 'Plain'\ndeveloper_instructions = \"\"\"\nDo it.\n\"\"\"\n",
			},
			modes:    map[string]os.FileMode{".codex-test/agents/plain.toml": 0600},
			commands: [][]string{{"apply"}},
		},
		{
			name: "owned agent file deleted by hand is created again",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".codex-test/config.toml":                       "",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "agents/plain.toml", "hash": "sha256:678265ec9d5e300d059d101db1fca892aeac369699274527bdb7644e1b15a315"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "moving a harness dir removes the owned agent files from the old dir",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nagents: [plain]\n",
				"catalog/agents/plain.md":      "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".opencode-old/config/opencode/opencode.json":      "{}\n",
				".opencode-old/config/opencode/agents/plain.md":    "---\ndescription: Plain\nmode: subagent\n---\n\nDo it.\n",
				".local/state/harnessy/records/opencode-test.json": `{"dir": "$HOME/.opencode-old", "files": [{"path": "config/opencode/agents/plain.md", "hash": "sha256:1bcafbb24b801dba3745f06fd7c7d973bd6a7ea3ee10904381e9e9d14251370d"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "identical agent file already in a moved harness dir is adopted",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".codex-test/agents/plain.toml":                 "name = 'plain'\ndescription = 'Plain'\ndeveloper_instructions = \"\"\"\nDo it.\n\"\"\"\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-old", "files": [{"path": "agents/plain.toml", "hash": "sha256:678265ec9d5e300d059d101db1fca892aeac369699274527bdb7644e1b15a315"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "rollout record with a file path outside the harness dir is rejected",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "../victim.toml", "hash": "sha256:73cb3858a687a8494ca3323053016282f3dad39d42cf62ca4e79dda2aac7d9ac"}]}` + "\n",
				"victim.toml": "x\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "agent body keeps the indentation of its first line",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nagents: [plain]\n",
				"catalog/agents/plain.md":      "---\nname: plain\ndescription: Plain\n---\n\n    indented code\n\nDo it.\n\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "agent without a description is rejected",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":   "---\nname: plain\n---\nDo it.\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "agent without a body is rejected",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: Plain\n---\n\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "unknown agent is rejected",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [missing]\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply merges mcp servers into a claude harness and keeps unowned entries",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [github, local]\n",
				"catalog/mcp.yaml":           "github:\n  type: http\n  url: https://api.example.com/mcp\nlocal:\n  type: stdio\n  command: local-mcp\n  args: [--verbose]\n  env:\n    LOG_LEVEL: debug\n",
			},
			home: map[string]string{
				".claude-test/.claude.json": `{"numStartups": 3, "mcpServers": {"hand-made": {"type": "stdio", "command": "hand-made-mcp"}}, "userID": "abc"}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "apply merges mcp servers into a codex harness and keeps unowned entries",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nmcp: [github, local]\n",
				"catalog/mcp.yaml":          "github:\n  type: http\n  url: https://api.example.com/mcp\nlocal:\n  type: stdio\n  command: local-mcp\n  args: [--verbose]\n  env:\n    LOG_LEVEL: debug\n",
			},
			home: map[string]string{
				".codex-test/config.toml": "model = \"gpt-5\"\n\n# hand-made\n[mcp_servers.hand-made]\ncommand = \"hand-made-mcp\"\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "apply merges mcp servers into an opencode harness and keeps unowned entries",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nmcp: [github, local]\n",
				"catalog/mcp.yaml":             "github:\n  type: http\n  url: https://api.example.com/mcp\nlocal:\n  type: stdio\n  command: local-mcp\n  args: [--verbose]\n  env:\n    LOG_LEVEL: debug\n",
			},
			home: map[string]string{
				".opencode-test/config/opencode/opencode.json": `{"$schema": "https://opencode.ai/config.json", "mcp": {"servers": {"hand-made": {"type": "local", "command": ["hand-made-mcp"]}}}}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "apply rolls out the mcp servers of a bundle into a new native file",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nbundles: [base]\nmcp: [local]\n",
				"catalog/bundles.yaml":       "base:\n  mcp: [github, local]\n",
				"catalog/mcp.yaml":           "github:\n  type: http\n  url: https://api.example.com/mcp\nlocal:\n  type: stdio\n  command: local-mcp\n  args: [--verbose]\n  env:\n    LOG_LEVEL: debug\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "mcp secrets from files in a claude harness",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [github, literal, from-file, mixed]\n",
				"catalog/mcp.yaml":           "github:\n  type: http\n  url: https://api.example.com/mcp\n  bearerTokenFile: ~/it's private\nliteral:\n  type: stdio\n  command: literal-mcp\n  env:\n    LOG_LEVEL: debug\nfrom-file:\n  type: stdio\n  command: local-mcp\n  env:\n    GITHUB_TOKEN: {fromFile: ~/it's private}\nmixed:\n  type: stdio\n  command: mixed-mcp\n  args: [--verbose, hello world]\n  env:\n    LOG_LEVEL: debug\n    GITHUB_TOKEN: {fromFile: ~/it's private}\n    API_KEY: {fromFile: $HOME/key}\n",
			},
			home:    map[string]string{"it's private": "sk-private-token\n", "key": "sk-private-key"},
			modes:   map[string]os.FileMode{"it's private": 0600, "key": 0600},
			secrets: []string{"sk-private-token", "sk-private-key"},
			hashedJSON: []string{
				`{"headersHelper":"token=$(cat '$HOME/it'\\''s private') \u0026\u0026 printf '{\"Authorization\":\"Bearer %s\"}\\n' \"$token\"","type":"http","url":"https://api.example.com/mcp"}`,
				`{"args":["-c","GITHUB_TOKEN=$(cat '$HOME/it'\\''s private') || exit 1; export GITHUB_TOKEN; exec \"$0\" \"$@\"","local-mcp"],"command":"/bin/sh","type":"stdio"}`,
				`{"args":["-c","API_KEY=$(cat '$HOME/key') || exit 1; export API_KEY; GITHUB_TOKEN=$(cat '$HOME/it'\\''s private') || exit 1; export GITHUB_TOKEN; exec \"$0\" \"$@\"","mixed-mcp","--verbose","hello world"],"command":"/bin/sh","env":{"LOG_LEVEL":"debug"},"type":"stdio"}`,
			},
			commands: [][]string{{"apply"}, {"plan"}},
		},
		{
			name: "mcp secrets from files in a codex harness",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nmcp: [github, literal, from-file, mixed]\n",
				"catalog/mcp.yaml":          "github:\n  type: http\n  url: https://api.example.com/mcp\n  bearerTokenFile: ~/it's private\nliteral:\n  type: stdio\n  command: literal-mcp\n  env:\n    LOG_LEVEL: debug\nfrom-file:\n  type: stdio\n  command: local-mcp\n  env:\n    GITHUB_TOKEN: {fromFile: ~/it's private}\nmixed:\n  type: stdio\n  command: mixed-mcp\n  args: [--verbose, hello world]\n  env:\n    LOG_LEVEL: debug\n    GITHUB_TOKEN: {fromFile: ~/it's private}\n    API_KEY: {fromFile: $HOME/key}\n",
			},
			home:    map[string]string{"it's private": "sk-private-token\n", "key": "sk-private-key"},
			modes:   map[string]os.FileMode{"it's private": 0600, "key": 0600},
			secrets: []string{"sk-private-token", "sk-private-key"},
			hashedJSON: []string{
				`{"http_headers_helper":"token=$(cat '$HOME/it'\\''s private') \u0026\u0026 printf '{\"Authorization\":\"Bearer %s\"}\\n' \"$token\"","url":"https://api.example.com/mcp"}`,
				`{"args":["-c","GITHUB_TOKEN=$(cat '$HOME/it'\\''s private') || exit 1; export GITHUB_TOKEN; exec \"$0\" \"$@\"","local-mcp"],"command":"/bin/sh"}`,
				`{"args":["-c","API_KEY=$(cat '$HOME/key') || exit 1; export API_KEY; GITHUB_TOKEN=$(cat '$HOME/it'\\''s private') || exit 1; export GITHUB_TOKEN; exec \"$0\" \"$@\"","mixed-mcp","--verbose","hello world"],"command":"/bin/sh","env":{"LOG_LEVEL":"debug"}}`,
			},
			commands: [][]string{{"apply"}, {"plan"}},
		},
		{
			name: "mcp secrets from files in an opencode harness",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nmcp: [github, literal, from-file, mixed]\n",
				"catalog/mcp.yaml":             "github:\n  type: http\n  url: https://api.example.com/mcp\n  bearerTokenFile: ~/it's private\nliteral:\n  type: stdio\n  command: literal-mcp\n  env:\n    LOG_LEVEL: debug\nfrom-file:\n  type: stdio\n  command: local-mcp\n  env:\n    GITHUB_TOKEN: {fromFile: ~/it's private}\nmixed:\n  type: stdio\n  command: mixed-mcp\n  args: [--verbose, hello world]\n  env:\n    LOG_LEVEL: debug\n    GITHUB_TOKEN: {fromFile: ~/it's private}\n    API_KEY: {fromFile: $HOME/key}\n",
			},
			home:    map[string]string{"it's private": "sk-private-token\n", "key": "sk-private-key"},
			modes:   map[string]os.FileMode{"it's private": 0600, "key": 0600},
			secrets: []string{"sk-private-token", "sk-private-key"},
			hashedJSON: []string{
				`{"headers":{"Authorization":"Bearer {file:$HOME/it's private}"},"oauth":false,"type":"remote","url":"https://api.example.com/mcp"}`,
				`{"command":["local-mcp"],"environment":{"GITHUB_TOKEN":"{file:$HOME/it's private}"},"type":"local"}`,
				`{"command":["mixed-mcp","--verbose","hello world"],"environment":{"API_KEY":"{file:$HOME/key}","GITHUB_TOKEN":"{file:$HOME/it's private}","LOG_LEVEL":"debug"},"type":"local"}`,
			},
			commands: [][]string{{"apply"}, {"plan"}},
		},
		{
			name: "mcp headers, cwd and timeouts in a claude harness",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [api, secured, local, plain]\n",
				"catalog/mcp.yaml":           "api:\n  type: http\n  url: https://api.example.com/mcp\n  headers:\n    X-Tenant: hearth\n  startupTimeout: 30s\n  toolTimeout: 10m\nsecured:\n  type: http\n  url: https://secure.example.com/mcp\n  bearerTokenFile: ~/token\n  headers:\n    X-Quote: 'say \"hi\" 100%'\n    X-Api-Key: {fromFile: ~/key}\n  toolTimeout: 1500ms\nlocal:\n  type: stdio\n  command: uv\n  args: [run, server]\n  cwd: ~/src/it's server\n  env:\n    API_KEY: {fromFile: ~/key}\n  startupTimeout: 30s\nplain:\n  type: stdio\n  command: plain-mcp\n  cwd: ~/src\n",
			},
			home:    map[string]string{"token": "sk-private-token\n", "key": "sk-private-key"},
			modes:   map[string]os.FileMode{"token": 0600, "key": 0600},
			secrets: []string{"sk-private-token", "sk-private-key"},
			hashedJSON: []string{
				`{"args":["-c","cd '$HOME/src/it'\\''s server' || exit 1; API_KEY=$(cat '$HOME/key') || exit 1; export API_KEY; exec \"$0\" \"$@\"","uv","run","server"],"command":"/bin/sh","type":"stdio"}`,
				`{"args":["-c","cd '$HOME/src' || exit 1; exec \"$0\" \"$@\"","plain-mcp"],"command":"/bin/sh","type":"stdio"}`,
				`{"headersHelper":"token=$(cat '$HOME/token') \u0026\u0026 h1=$(cat '$HOME/key') \u0026\u0026 printf '{\"Authorization\":\"Bearer %s\",\"X-Api-Key\":\"%s\",\"X-Quote\":%s}\\n' \"$token\" \"$h1\" '\"say \\\"hi\\\" 100%\"'","timeout":1500,"type":"http","url":"https://secure.example.com/mcp"}`,
			},
			commands: [][]string{{"apply"}, {"plan"}},
		},
		{
			name: "mcp headers, cwd and timeouts in a codex harness",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nmcp: [api, secured, local, plain]\n",
				"catalog/mcp.yaml":          "api:\n  type: http\n  url: https://api.example.com/mcp\n  headers:\n    X-Tenant: hearth\n  startupTimeout: 30s\n  toolTimeout: 10m\nsecured:\n  type: http\n  url: https://secure.example.com/mcp\n  bearerTokenFile: ~/token\n  headers:\n    X-Quote: 'say \"hi\" 100%'\n    X-Api-Key: {fromFile: ~/key}\n  toolTimeout: 1500ms\nlocal:\n  type: stdio\n  command: uv\n  args: [run, server]\n  cwd: ~/src/it's server\n  env:\n    API_KEY: {fromFile: ~/key}\n  startupTimeout: 30s\nplain:\n  type: stdio\n  command: plain-mcp\n  cwd: ~/src\n",
			},
			home:    map[string]string{"token": "sk-private-token\n", "key": "sk-private-key"},
			modes:   map[string]os.FileMode{"token": 0600, "key": 0600},
			secrets: []string{"sk-private-token", "sk-private-key"},
			hashedJSON: []string{
				`{"args":["-c","API_KEY=$(cat '$HOME/key') || exit 1; export API_KEY; exec \"$0\" \"$@\"","uv","run","server"],"command":"/bin/sh","cwd":"$HOME/src/it's server","startup_timeout_sec":30}`,
				`{"command":"plain-mcp","cwd":"$HOME/src"}`,
				`{"http_headers_helper":"token=$(cat '$HOME/token') \u0026\u0026 h1=$(cat '$HOME/key') \u0026\u0026 printf '{\"Authorization\":\"Bearer %s\",\"X-Api-Key\":\"%s\",\"X-Quote\":%s}\\n' \"$token\" \"$h1\" '\"say \\\"hi\\\" 100%\"'","tool_timeout_sec":1.5,"url":"https://secure.example.com/mcp"}`,
			},
			commands: [][]string{{"apply"}, {"plan"}},
		},
		{
			name: "mcp headers, cwd and timeouts in an opencode harness",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nmcp: [api, secured, local, plain]\n",
				"catalog/mcp.yaml":             "api:\n  type: http\n  url: https://api.example.com/mcp\n  headers:\n    X-Tenant: hearth\n  startupTimeout: 30s\n  toolTimeout: 10m\nsecured:\n  type: http\n  url: https://secure.example.com/mcp\n  bearerTokenFile: ~/token\n  headers:\n    X-Quote: 'say \"hi\" 100%'\n    X-Api-Key: {fromFile: ~/key}\n  toolTimeout: 1500ms\nlocal:\n  type: stdio\n  command: uv\n  args: [run, server]\n  cwd: ~/src/it's server\n  env:\n    API_KEY: {fromFile: ~/key}\n  startupTimeout: 30s\nplain:\n  type: stdio\n  command: plain-mcp\n  cwd: ~/src\n",
			},
			home:    map[string]string{"token": "sk-private-token\n", "key": "sk-private-key"},
			modes:   map[string]os.FileMode{"token": 0600, "key": 0600},
			secrets: []string{"sk-private-token", "sk-private-key"},
			hashedJSON: []string{
				`{"command":["uv","run","server"],"cwd":"$HOME/src/it's server","environment":{"API_KEY":"{file:$HOME/key}"},"timeout":{"startup":30000},"type":"local"}`,
				`{"command":["plain-mcp"],"cwd":"$HOME/src","type":"local"}`,
				`{"headers":{"Authorization":"Bearer {file:$HOME/token}","X-Api-Key":"{file:$HOME/key}","X-Quote":"say \"hi\" 100%"},"oauth":false,"timeout":{"execution":1500},"type":"remote","url":"https://secure.example.com/mcp"}`,
			},
			commands: [][]string{{"apply"}, {"plan"}},
		},
		{
			name: "dropping an mcp reference removes its entry from a claude harness",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
				"catalog/mcp.yaml":           "old:\n  type: stdio\n  command: old-mcp\n",
			},
			home: map[string]string{
				".claude-test/.claude.json":                      `{"mcpServers": {"old": {"type": "stdio", "command": "old-mcp"}}, "userID": "abc"}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "entries": [{"path": ".claude.json", "key": ["mcpServers", "old"], "hash": "sha256:59fae2dfa2db05ad7e62f8a9e33643c359f1411bebefe88bce66d6f80f036a32"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "dropping an mcp reference removes its entry from a codex harness",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\n",
				"catalog/mcp.yaml":          "old:\n  type: stdio\n  command: old-mcp\n",
			},
			home: map[string]string{
				".codex-test/config.toml":                       "model = \"gpt-5\"\n\n[mcp_servers.hand-made]\ncommand = \"hand-made-mcp\"\n\n[mcp_servers.old]\ncommand = \"old-mcp\"\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "entries": [{"path": "config.toml", "key": ["mcp_servers", "old"], "hash": "sha256:775fb88679a5ab920bedbe3c61a9225a3d9c406fe35c3f16c0f5150b099a4f4c"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "dropping an mcp reference removes its entry from an opencode harness",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\n",
				"catalog/mcp.yaml":             "old:\n  type: stdio\n  command: old-mcp\n",
			},
			home: map[string]string{
				".opencode-test/config/opencode/opencode.json":     `{"mcp": {"servers": {"hand-made": {"type": "local", "command": ["hand-made-mcp"]}, "old": {"type": "local", "command": ["old-mcp"]}}}}` + "\n",
				".local/state/harnessy/records/opencode-test.json": `{"dir": "$HOME/.opencode-test", "entries": [{"path": "config/opencode/opencode.json", "key": ["mcp", "servers", "old"], "hash": "sha256:6bbda5c5c30470a4c0c5331dd042eb3c13566dafa93f2b4583cd950b3f89b0f2"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "dropped mcp entry that is already gone is dropped from the record",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-test/.claude.json":                      `{"userID": "abc"}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "entries": [{"path": ".claude.json", "key": ["mcpServers", "old"], "hash": "sha256:59fae2dfa2db05ad7e62f8a9e33643c359f1411bebefe88bce66d6f80f036a32"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "changing an mcp server in the catalog updates its entry in a codex harness",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nmcp: [github]\n",
				"catalog/mcp.yaml":          "github:\n  type: http\n  url: https://new.example.com/mcp\n",
			},
			home: map[string]string{
				".codex-test/config.toml":                       "model = \"gpt-5\"\n\n[mcp_servers.github]\nurl = \"https://old.example.com/mcp\"\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "entries": [{"path": "config.toml", "key": ["mcp_servers", "github"], "hash": "sha256:542e7e1283f8ff85803259f76e2a34c5bcf852a909af65f2fdf84a535f6a6012"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "owned mcp entry edited by hand is reset to the declaration",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nmcp: [github]\n",
				"catalog/mcp.yaml":          "github:\n  type: http\n  url: https://old.example.com/mcp\n",
			},
			home: map[string]string{
				".codex-test/config.toml":                       "[mcp_servers.github]\nurl = \"https://hand-edited.example.com/mcp\"\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "entries": [{"path": "config.toml", "key": ["mcp_servers", "github"], "hash": "sha256:542e7e1283f8ff85803259f76e2a34c5bcf852a909af65f2fdf84a535f6a6012"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "dropped mcp entry changed since the last rollout stops the rollout",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-test/.claude.json":                      `{"mcpServers": {"old": {"type": "stdio", "command": "hand-edited-mcp"}}}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "entries": [{"path": ".claude.json", "key": ["mcpServers", "old"], "hash": "sha256:59fae2dfa2db05ad7e62f8a9e33643c359f1411bebefe88bce66d6f80f036a32"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "unowned mcp entry that differs stops the rollout of an opencode harness",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nmcp: [local]\n",
				"catalog/mcp.yaml":             "github:\n  type: http\n  url: https://api.example.com/mcp\nlocal:\n  type: stdio\n  command: local-mcp\n  args: [--verbose]\n  env:\n    LOG_LEVEL: debug\n",
			},
			home: map[string]string{
				".opencode-test/config/opencode/opencode.json": `{"mcp": {"servers": {"local": {"type": "local", "command": ["hand-made-mcp"]}}}}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "identical unowned mcp entry is adopted",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nmcp: [old]\n",
				"catalog/mcp.yaml":          "old:\n  type: stdio\n  command: old-mcp\n",
			},
			home: map[string]string{
				".codex-test/config.toml": "# hand-made\n[mcp_servers.old]\ncommand = \"old-mcp\"\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "moving a harness dir removes the owned mcp entries from the old dir",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [old]\n",
				"catalog/mcp.yaml":           "old:\n  type: stdio\n  command: old-mcp\n",
			},
			home: map[string]string{
				".claude-old/.claude.json":                       `{"mcpServers": {"old": {"type": "stdio", "command": "old-mcp"}}, "userID": "abc"}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-old", "entries": [{"path": ".claude.json", "key": ["mcpServers", "old"], "hash": "sha256:59fae2dfa2db05ad7e62f8a9e33643c359f1411bebefe88bce66d6f80f036a32"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "native file that is not valid json stops the rollout",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nmcp: [local]\n",
				"catalog/mcp.yaml":             "github:\n  type: http\n  url: https://api.example.com/mcp\nlocal:\n  type: stdio\n  command: local-mcp\n  args: [--verbose]\n  env:\n    LOG_LEVEL: debug\n",
			},
			home: map[string]string{
				".opencode-test/config/opencode/opencode.json": "{\n  // a comment\n}\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "mcp servers key that is not a map stops the rollout",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [local]\n",
				"catalog/mcp.yaml":           "github:\n  type: http\n  url: https://api.example.com/mcp\nlocal:\n  type: stdio\n  command: local-mcp\n  args: [--verbose]\n  env:\n    LOG_LEVEL: debug\n",
			},
			home: map[string]string{
				".claude-test/.claude.json": `{"mcpServers": []}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply logs each mcp entry operation at verbosity 1",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [local]\n",
				"catalog/mcp.yaml":           "github:\n  type: http\n  url: https://api.example.com/mcp\nlocal:\n  type: stdio\n  command: local-mcp\n  args: [--verbose]\n  env:\n    LOG_LEVEL: debug\n",
			},
			home: map[string]string{
				".claude-test/.claude.json":                      `{"mcpServers": {"old": {"type": "stdio", "command": "old-mcp"}}}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "entries": [{"path": ".claude.json", "key": ["mcpServers", "old"], "hash": "sha256:59fae2dfa2db05ad7e62f8a9e33643c359f1411bebefe88bce66d6f80f036a32"}]}` + "\n",
			},
			commands: [][]string{{"apply", "-v", "1"}},
		},
		{
			name: "changing an mcp server in the catalog updates its entry in a claude harness",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [github]\n",
				"catalog/mcp.yaml":           "github:\n  type: http\n  url: https://new.example.com/mcp\n",
			},
			home: map[string]string{
				".claude-test/.claude.json":                      `{"mcpServers": {"github": {"type": "http", "url": "https://old.example.com/mcp"}}, "userID": "abc"}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "entries": [{"path": ".claude.json", "key": ["mcpServers", "github"], "hash": "sha256:57e9aa4f4c720f1f6ec27d574bb077f885b0a16ea8d9499ad517c910d0a7ff28"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "changing an mcp server in the catalog updates its entry in an opencode harness",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nmcp: [github]\n",
				"catalog/mcp.yaml":             "github:\n  type: http\n  url: https://new.example.com/mcp\n",
			},
			home: map[string]string{
				".opencode-test/config/opencode/opencode.json":     `{"mcp": {"servers": {"github": {"type": "remote", "url": "https://old.example.com/mcp"}}}}` + "\n",
				".local/state/harnessy/records/opencode-test.json": `{"dir": "$HOME/.opencode-test", "entries": [{"path": "config/opencode/opencode.json", "key": ["mcp", "servers", "github"], "hash": "sha256:252ecb38c48365d7251eba9954dfb9fa44bff3bcb3685cccff5f257854024ad2"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "unowned mcp entry that differs stops the rollout of a claude harness",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [local]\n",
				"catalog/mcp.yaml":           "github:\n  type: http\n  url: https://api.example.com/mcp\nlocal:\n  type: stdio\n  command: local-mcp\n  args: [--verbose]\n  env:\n    LOG_LEVEL: debug\n",
			},
			home: map[string]string{
				".claude-test/.claude.json": `{"mcpServers": {"local": {"type": "stdio", "command": "hand-made-mcp"}}}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "unowned mcp entry that differs stops the rollout of a codex harness",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nmcp: [local]\n",
				"catalog/mcp.yaml":          "github:\n  type: http\n  url: https://api.example.com/mcp\nlocal:\n  type: stdio\n  command: local-mcp\n  args: [--verbose]\n  env:\n    LOG_LEVEL: debug\n",
			},
			home: map[string]string{
				".codex-test/config.toml": "[mcp_servers.local]\ncommand = \"hand-made-mcp\"\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "owned mcp entry deleted by hand is created again",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [old]\n",
				"catalog/mcp.yaml":           "old:\n  type: stdio\n  command: old-mcp\n",
			},
			home: map[string]string{
				".claude-test/.claude.json":                      `{"mcpServers": {}}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "entries": [{"path": ".claude.json", "key": ["mcpServers", "old"], "hash": "sha256:59fae2dfa2db05ad7e62f8a9e33643c359f1411bebefe88bce66d6f80f036a32"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "rewriting a native file keeps the numbers it does not own as written",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [old]\n",
				"catalog/mcp.yaml":           "old:\n  type: stdio\n  command: old-mcp\n",
			},
			home: map[string]string{
				".claude-test/.claude.json": `{"numStartups": 3, "firstStartTime": 1797708121590, "big": 12345678901234567890, "ratio": 1.50, "html": "<a&b>"}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "symlinked native file stops the rollout",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [old]\n",
				"catalog/mcp.yaml":           "old:\n  type: stdio\n  command: old-mcp\n",
			},
			home: map[string]string{
				".claude-test/.claude.json": "-> $HOME/elsewhere.json",
				"elsewhere.json":            "{}\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply merges settings into a claude harness and keeps unowned keys",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  model: opus\n  permissions:\n    allow: [Read, Grep]\n    deny: null\n  statusLine: null\n  env:\n    FOO: bar\n",
			},
			home: map[string]string{
				".claude-test/settings.json": `{"permissions": {"ask": ["Edit"], "deny": ["WebFetch"]}, "statusLine": {"type": "command", "command": "status"}, "theme": "dark"}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "apply merges settings into a codex harness next to its mcp entries",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nmcp: [local]\nsettings:\n  model: gpt-5\n  model_reasoning_effort: high\n  features:\n    web_search_request: true\n  notify: [notify-send, done]\n  approval_policy: null\n",
				"catalog/mcp.yaml":          "local:\n  type: stdio\n  command: local-mcp\n",
			},
			home: map[string]string{
				".codex-test/config.toml": "approval_policy = \"never\"\nmodel_provider = \"openai\"\n\n[features]\nunified_exec = true\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "apply merges settings into an opencode harness next to its mcp entries",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nmcp: [local]\nsettings:\n  theme: dark\n  autoupdate: false\n  share: null\n  tui:\n    scroll_speed: 3\n",
				"catalog/mcp.yaml":             "local:\n  type: stdio\n  command: local-mcp\n",
			},
			home: map[string]string{
				".opencode-test/config/opencode/opencode.json": `{"$schema": "https://opencode.ai/config.json", "share": "manual", "tui": {"diff_style": "stacked"}}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "changing a setting updates it and plan shows the old and new value",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  model: opus\n",
			},
			home: map[string]string{
				".claude-test/settings.json":                     `{"model": "sonnet", "theme": "dark"}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "entries": [{"path": "settings.json", "key": ["model"], "hash": "sha256:64cf7274ef5e9d5b9655b1fc69bb348cebe0d6dbe5fd531286991d6b05be3c00", "setting": true}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "dropping a setting stops managing it and leaves it in place",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\n",
			},
			home: map[string]string{
				".codex-test/config.toml":                       "# hand-made\nmodel = \"gpt-4\"\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "entries": [{"path": "config.toml", "key": ["model"], "hash": "sha256:ebbc08cdd1e0074d82ca8670cdf0d03d493176e83e59f227fd5de9033501b898", "setting": true}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "owned setting declared null is removed",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  model: null\n",
			},
			home: map[string]string{
				".claude-test/settings.json":                     `{"model": "sonnet", "theme": "dark"}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "entries": [{"path": "settings.json", "key": ["model"], "hash": "sha256:64cf7274ef5e9d5b9655b1fc69bb348cebe0d6dbe5fd531286991d6b05be3c00", "setting": true}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "unowned setting that differs stops the rollout",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  model: opus\n",
			},
			home: map[string]string{
				".claude-test/settings.json": `{"model": "sonnet"}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "owned setting changed by the runtime is reset and plan shows the old and new value",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  model: opus\n",
			},
			home: map[string]string{
				".claude-test/settings.json":                     `{"model": "haiku"}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "entries": [{"path": "settings.json", "key": ["model"], "hash": "sha256:64cf7274ef5e9d5b9655b1fc69bb348cebe0d6dbe5fd531286991d6b05be3c00", "setting": true}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "owned list setting the runtime appended to is reset",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  permissions:\n    allow: [Read]\n",
			},
			home: map[string]string{
				".claude-test/settings.json":                     `{"permissions": {"allow": ["Read", "Bash(ls)"]}, "theme": "dark"}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "entries": [{"path": "settings.json", "key": ["permissions", "allow"], "hash": "sha256:fd3226ebfe0637690c23e8d6b13336b1efc88897a7368308ba8903904ab7133d", "setting": true}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "owned setting changed by the runtime is reset in a codex harness",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nsettings:\n  model: gpt-5\n",
			},
			home: map[string]string{
				".codex-test/config.toml":                       "model = \"o3\"\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "entries": [{"path": "config.toml", "key": ["model"], "hash": "sha256:8e5489c9c5c3b51bc9c0da7b76d7f0b257ca0036f76dca1902763972c06fd275", "setting": true}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "owned setting changed by the runtime is reset in an opencode harness",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nsettings:\n  model: anthropic/claude-sonnet-4-5\n",
			},
			home: map[string]string{
				".opencode-test/config/opencode/opencode.json":     `{"model": "anthropic/claude-opus-4-1"}` + "\n",
				".opencode-test/config/opencode/service.json":      `{"disabled":true}` + "\n",
				".local/state/harnessy/records/opencode-test.json": `{"dir": "$HOME/.opencode-test", "entries": [{"path": "config/opencode/opencode.json", "key": ["model"], "hash": "sha256:b1a21fda6e86067743c54cb617d8eaf238e6b57e89ed3050e91dc1218b764714", "setting": true}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "identical unowned setting in another formatting is adopted without a rewrite",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  permissions:\n    allow: [Read, Grep]\n",
			},
			home: map[string]string{
				".claude-test/settings.json": "{\n    \"theme\":\"dark\",\n    \"permissions\": {\"allow\": [ \"Read\",\n \"Grep\" ]}\n}\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "moving a harness dir leaves the owned settings in the old dir",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  model: sonnet\n",
			},
			home: map[string]string{
				".claude-old/settings.json":                      `{"model": "sonnet"}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-old", "entries": [{"path": "settings.json", "key": ["model"], "hash": "sha256:64cf7274ef5e9d5b9655b1fc69bb348cebe0d6dbe5fd531286991d6b05be3c00", "setting": true}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "moving a harness dir removes a setting declared null from the new dir only",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  model: null\n",
			},
			home: map[string]string{
				".claude-old/settings.json":                      `{"model": "sonnet"}` + "\n",
				".claude-test/settings.json":                     `{"model": "sonnet", "theme": "dark"}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-old", "entries": [{"path": "settings.json", "key": ["model"], "hash": "sha256:64cf7274ef5e9d5b9655b1fc69bb348cebe0d6dbe5fd531286991d6b05be3c00", "setting": true}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "owned setting declared null that is already gone is dropped",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  model: null\n",
			},
			home: map[string]string{
				".claude-test/settings.json":                     `{"theme": "dark"}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "entries": [{"path": "settings.json", "key": ["model"], "hash": "sha256:64cf7274ef5e9d5b9655b1fc69bb348cebe0d6dbe5fd531286991d6b05be3c00", "setting": true}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "dropping the api key file removes the apiKeyHelper setting",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-test/settings.json":                     `{"apiKeyHelper": "cat '/run/secrets/key'", "theme": "dark"}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "entries": [{"path": "settings.json", "key": ["apiKeyHelper"], "hash": "sha256:c62c3ddf679f9e2a7acedb48fc96a5a4ef6ab3c5ed447f1691476b6e128b1ad5"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "apply writes the instructions of a claude harness to CLAUDE.md",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\ninstructions: instructions/personal.md\n",
				"instructions/personal.md":   "Be concise.\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "apply writes the instructions of a codex harness to AGENTS.md",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\ninstructions: instructions/personal.md\n",
				"instructions/personal.md":  "Be concise.\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "apply writes the instructions of an opencode harness to AGENTS.md in its isolated config dir",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\ninstructions: instructions/personal.md\n",
				"instructions/personal.md":     "Be concise.\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "editing the instructions file updates the generated file",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\ninstructions: instructions/personal.md\n",
				"instructions/personal.md":   "Be concise.\n",
			},
			home: map[string]string{
				".claude-test/CLAUDE.md":                         "Old.\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "files": [{"path": "CLAUDE.md", "hash": "sha256:7763c8ca8f464e6eb9f819d7c77f68ec682c592024646d3b239f449a2d86e1e2"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "dropping the instructions removes the generated file",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\n",
			},
			home: map[string]string{
				".codex-test/AGENTS.md":                         "Be concise.\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "AGENTS.md", "hash": "sha256:f06035e1c8efe836f95ef6287060ff940639c2ba63a572588174e6d6af74f4a7"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "unowned instructions file that differs stops the rollout",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\ninstructions: instructions/personal.md\n",
				"instructions/personal.md":   "Be concise.\n",
			},
			home: map[string]string{
				".claude-test/CLAUDE.md": "Hand-made.\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply writes the api key file of a claude harness as its apiKeyHelper setting",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\napiKeyFile: \"~/secrets/it's a key\"\nsettings:\n  model: opus\n",
			},
			home: map[string]string{
				"secrets/it's a key": "sk-test\n",
			},
			modes: map[string]os.FileMode{
				"secrets/it's a key": 0600,
			},
			hashed:   []string{`cat '$HOME/secrets/it'\''s a key'`},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "apply disables the background service of an opencode harness",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "apply logs each operation at verbosity 1",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			commands: [][]string{{"apply", "-v", "1"}},
		},
		{
			name: "re-running apply plans no changes",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			commands: [][]string{{"apply"}, {"apply"}, {"plan"}},
		},
		{
			name: "harness without skills gets its dir and an empty rollout record",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name:     "config dir without harness files plans nothing",
			config:   map[string]string{"catalog/skills/foo/SKILL.md": "foo\n"},
			commands: [][]string{{"plan"}},
		},
		{
			name: "runtime is required",
			config: map[string]string{
				"harnesses/claude-test.yaml": "dir: ~/.claude-test\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "dir is required",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "relative dir is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: .claude-test\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "unsupported runtime is rejected",
			config: map[string]string{
				"harnesses/cursor-test.yaml": "runtime: cursor\ndir: ~/.cursor-test\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "unknown skill is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [missing]\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "unknown field is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskill: [foo]\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "duplicate skill reference is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo, foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "unowned item at a skill link path stops the rollout",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo/SKILL.md": "hand-made\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "owned link changed since the last rollout stops the rollout",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo":                        "-> $HOME/elsewhere",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "identical unowned link left by an interrupted apply is adopted",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo": "-> $CONFIG/catalog/skills/foo",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "dropping a skill reference removes its link and updates the record",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
				"catalog/skills/bar/SKILL.md": "bar\n",
			},
			home: map[string]string{
				".claude-test/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".claude-test/skills/bar":                        "-> $CONFIG/catalog/skills/bar",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "links": [{"path": "skills/bar", "target": "$CONFIG/catalog/skills/bar"}, {"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "dropping a skill reference removes its link from a codex harness",
			config: map[string]string{
				"harnesses/codex-test.yaml":   "runtime: codex\ndir: ~/.codex-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
				"catalog/skills/bar/SKILL.md": "bar\n",
			},
			home: map[string]string{
				".codex-test/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".codex-test/skills/bar":                        "-> $CONFIG/catalog/skills/bar",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "links": [{"path": "skills/bar", "target": "$CONFIG/catalog/skills/bar"}, {"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "dropping a skill reference removes its link from an opencode harness",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md":  "foo\n",
				"catalog/skills/bar/SKILL.md":  "bar\n",
			},
			home: map[string]string{
				".opencode-test/config/opencode/skills/foo":        "-> $CONFIG/catalog/skills/foo",
				".opencode-test/config/opencode/skills/bar":        "-> $CONFIG/catalog/skills/bar",
				".local/state/harnessy/records/opencode-test.json": `{"dir": "$HOME/.opencode-test", "links": [{"path": "config/opencode/skills/bar", "target": "$CONFIG/catalog/skills/bar"}, {"path": "config/opencode/skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "dropping a bundle reference removes only the skills the harness no longer gets",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nbundles: [base]\nskills: [qux]\n",
				"catalog/bundles.yaml":        "base:\n  skills: [foo, bar]\nreview:\n  skills: [bar, baz, qux]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
				"catalog/skills/bar/SKILL.md": "bar\n",
				"catalog/skills/baz/SKILL.md": "baz\n",
				"catalog/skills/qux/SKILL.md": "qux\n",
			},
			home: map[string]string{
				".claude-test/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".claude-test/skills/bar":                        "-> $CONFIG/catalog/skills/bar",
				".claude-test/skills/baz":                        "-> $CONFIG/catalog/skills/baz",
				".claude-test/skills/qux":                        "-> $CONFIG/catalog/skills/qux",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "links": [{"path": "skills/bar", "target": "$CONFIG/catalog/skills/bar"}, {"path": "skills/baz", "target": "$CONFIG/catalog/skills/baz"}, {"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}, {"path": "skills/qux", "target": "$CONFIG/catalog/skills/qux"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "dropped skill whose link changed since the last rollout stops the rollout",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-test/skills/bar":                        "-> $HOME/elsewhere",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "links": [{"path": "skills/bar", "target": "$CONFIG/catalog/skills/bar"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "dropped skill whose link is already gone is dropped from the record",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-test/settings.json":                     "{}\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "links": [{"path": "skills/bar", "target": "$CONFIG/catalog/skills/bar"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "moving a harness dir removes the owned links from the old dir",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-old/settings.json":                      "{}\n",
				".claude-old/skills/foo":                         "-> $CONFIG/catalog/skills/foo",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-old", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "identical link already in a moved harness dir is adopted",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-old", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "rollout record without a harness file is ignored by a claude harness",
			home: map[string]string{
				".claude-old/.claude.json":                      `{"mcpServers": {"old": {"type": "stdio", "command": "old-mcp"}}, "userID": "abc"}` + "\n",
				".claude-old/settings.json":                     `{"model": "opus"}` + "\n",
				".claude-old/CLAUDE.md":                         "Be concise.\n",
				".claude-old/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".claude-old/skills/bar/SKILL.md":               "bar\n",
				".local/state/harnessy/records/claude-old.json": `{"dir": "$HOME/.claude-old", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}], "files": [{"path": "CLAUDE.md", "hash": "sha256:f06035e1c8efe836f95ef6287060ff940639c2ba63a572588174e6d6af74f4a7"}, {"path": "skills/bar/SKILL.md", "hash": "sha256:7d865e959b2466918c9863afca942d0fb89d7c9ac0c99bafc3749504ded97730"}], "entries": [{"path": ".claude.json", "key": ["mcpServers", "old"], "hash": "sha256:59fae2dfa2db05ad7e62f8a9e33643c359f1411bebefe88bce66d6f80f036a32"}, {"path": "settings.json", "key": ["model"], "hash": "sha256:242dbbf670c011d544cda19dacb3c55bfe51a769e1cc083b365e792538ceb90e", "setting": true}], "copyDirs": ["skills/bar"]}` + "\n",
			},
			commands: [][]string{{"check"}, {"plan"}, {"apply"}},
		},
		{
			name: "rollout record without a harness file is ignored by a codex harness",
			home: map[string]string{
				".codex-old/config.toml":                       "model = \"opus\"\n\n[mcp_servers.old]\ncommand = \"old-mcp\"\n",
				".codex-old/AGENTS.md":                         "Be concise.\n",
				".codex-old/agents/plain.toml":                 "x\n",
				".local/state/harnessy/records/codex-old.json": `{"dir": "$HOME/.codex-old", "files": [{"path": "AGENTS.md", "hash": "sha256:f06035e1c8efe836f95ef6287060ff940639c2ba63a572588174e6d6af74f4a7"}, {"path": "agents/plain.toml", "hash": "sha256:73cb3858a687a8494ca3323053016282f3dad39d42cf62ca4e79dda2aac7d9ac"}], "entries": [{"path": "config.toml", "key": ["mcp_servers", "old"], "hash": "sha256:775fb88679a5ab920bedbe3c61a9225a3d9c406fe35c3f16c0f5150b099a4f4c"}, {"path": "config.toml", "key": ["model"], "hash": "sha256:242dbbf670c011d544cda19dacb3c55bfe51a769e1cc083b365e792538ceb90e", "setting": true}]}` + "\n",
			},
			commands: [][]string{{"check"}, {"plan"}, {"apply"}},
		},
		{
			name: "rollout record without a harness file is ignored by an opencode harness",
			home: map[string]string{
				".opencode-old/config/opencode/opencode.json":     `{"$schema": "https://opencode.ai/config.json", "mcp": {"servers": {"old": {"type": "local", "command": ["old-mcp"]}}}, "model": "opus"}` + "\n",
				".opencode-old/config/opencode/AGENTS.md":         "Be concise.\n",
				".opencode-old/config/opencode/service.json":      `{"disabled":true}` + "\n",
				".opencode-old/config/opencode/skills/foo":        "-> $CONFIG/catalog/skills/foo",
				".opencode-old/config/opencode/agents/plain.md":   "x\n",
				".local/state/harnessy/records/opencode-old.json": `{"dir": "$HOME/.opencode-old", "links": [{"path": "config/opencode/skills/foo", "target": "$CONFIG/catalog/skills/foo"}], "files": [{"path": "config/opencode/AGENTS.md", "hash": "sha256:f06035e1c8efe836f95ef6287060ff940639c2ba63a572588174e6d6af74f4a7"}, {"path": "config/opencode/agents/plain.md", "hash": "sha256:73cb3858a687a8494ca3323053016282f3dad39d42cf62ca4e79dda2aac7d9ac"}, {"path": "config/opencode/service.json", "hash": "sha256:eb02d34487ad9f05859fdf900d4f4086c54b4d99a8781c4aab7ab4ff58012b56"}], "entries": [{"path": "config/opencode/opencode.json", "key": ["mcp", "servers", "old"], "hash": "sha256:6bbda5c5c30470a4c0c5331dd042eb3c13566dafa93f2b4583cd950b3f89b0f2"}, {"path": "config/opencode/opencode.json", "key": ["model"], "hash": "sha256:242dbbf670c011d544cda19dacb3c55bfe51a769e1cc083b365e792538ceb90e", "setting": true}]}` + "\n",
			},
			commands: [][]string{{"check"}, {"plan"}, {"apply"}},
		},
		{
			name: "harness file that comes back resumes from its kept rollout record",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".claude-test/skills/bar":                        "-> $CONFIG/catalog/skills/bar",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "links": [{"path": "skills/bar", "target": "$CONFIG/catalog/skills/bar"}, {"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "renaming a claude harness file adopts its identical links and mcp entries",
			config: map[string]string{
				"harnesses/claude-new.yaml":   "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\nmcp: [old]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
				"catalog/mcp.yaml":            "old:\n  type: stdio\n  command: old-mcp\n",
			},
			home: map[string]string{
				".claude-test/.claude.json":                      `{"mcpServers": {"old": {"type": "stdio", "command": "old-mcp"}}}` + "\n",
				".claude-test/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".claude-test/skills/bar":                        "-> $CONFIG/catalog/skills/bar",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "links": [{"path": "skills/bar", "target": "$CONFIG/catalog/skills/bar"}, {"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}], "entries": [{"path": ".claude.json", "key": ["mcpServers", "old"], "hash": "sha256:59fae2dfa2db05ad7e62f8a9e33643c359f1411bebefe88bce66d6f80f036a32"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "renaming a codex harness file adopts its identical agent files and mcp entries",
			config: map[string]string{
				"harnesses/codex-new.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\nmcp: [old]\n",
				"catalog/agents/plain.md":  "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
				"catalog/mcp.yaml":         "old:\n  type: stdio\n  command: old-mcp\n",
			},
			home: map[string]string{
				".codex-test/config.toml":                       "[mcp_servers.old]\ncommand = \"old-mcp\"\n",
				".codex-test/agents/plain.toml":                 "name = 'plain'\ndescription = 'Plain'\ndeveloper_instructions = \"\"\"\nDo it.\n\"\"\"\n",
				".codex-test/agents/other.toml":                 "x\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "agents/other.toml", "hash": "sha256:73cb3858a687a8494ca3323053016282f3dad39d42cf62ca4e79dda2aac7d9ac"}, {"path": "agents/plain.toml", "hash": "sha256:678265ec9d5e300d059d101db1fca892aeac369699274527bdb7644e1b15a315"}], "entries": [{"path": "config.toml", "key": ["mcp_servers", "old"], "hash": "sha256:775fb88679a5ab920bedbe3c61a9225a3d9c406fe35c3f16c0f5150b099a4f4c"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "renaming an opencode harness file adopts its identical links and mcp entries",
			config: map[string]string{
				"harnesses/opencode-new.yaml": "runtime: opencode\ndir: ~/.opencode-test\nskills: [foo]\nmcp: [old]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
				"catalog/mcp.yaml":            "old:\n  type: stdio\n  command: old-mcp\n",
			},
			home: map[string]string{
				".opencode-test/config/opencode/opencode.json":     `{"mcp": {"servers": {"old": {"type": "local", "command": ["old-mcp"]}}}}` + "\n",
				".opencode-test/config/opencode/skills/foo":        "-> $CONFIG/catalog/skills/foo",
				".local/state/harnessy/records/opencode-test.json": `{"dir": "$HOME/.opencode-test", "links": [{"path": "config/opencode/skills/foo", "target": "$CONFIG/catalog/skills/foo"}], "entries": [{"path": "config/opencode/opencode.json", "key": ["mcp", "servers", "old"], "hash": "sha256:6bbda5c5c30470a4c0c5331dd042eb3c13566dafa93f2b4583cd950b3f89b0f2"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "renaming a harness file stops the rollout on an owned agent file that differs",
			config: map[string]string{
				"harnesses/codex-new.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":  "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".codex-test/agents/plain.toml":                 "x\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "agents/plain.toml", "hash": "sha256:73cb3858a687a8494ca3323053016282f3dad39d42cf62ca4e79dda2aac7d9ac"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "harness whose rollout record another config dir owns is refused",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-scratch\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-real/skills/foo":                        "-> $HOME/real-config/catalog/skills/foo",
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$HOME/real-config", "dir": "$HOME/.claude-real", "links": [{"path": "skills/foo", "target": "$HOME/real-config/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "harness in the dir of a harness another config dir owns is refused",
			config: map[string]string{
				"harnesses/claude-scratch.yaml": "runtime: claude\ndir: ~/.claude-real\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md":   "foo\n",
			},
			home: map[string]string{
				".claude-real/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".local/state/harnessy/records/claude-real.json": `{"configDir": "$HOME/real-config", "dir": "$HOME/.claude-real", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "harness dir inside the dir of a harness another config dir owns is refused",
			config: map[string]string{
				"harnesses/claude-scratch.yaml": "runtime: claude\ndir: ~/.claude-real/sub\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/claude-real.json": `{"configDir": "$HOME/real-config", "dir": "$HOME/.claude-real"}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "harness dir containing the dir of a harness another config dir owns is refused",
			config: map[string]string{
				"harnesses/claude-scratch.yaml": "runtime: claude\ndir: ~/nest\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/claude-real.json": `{"configDir": "$HOME/real-config", "dir": "$HOME/nest/.claude-real"}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "harness dir inside another config dir that owns a rollout record is refused",
			config: map[string]string{
				"harnesses/work.yaml": "runtime: claude\ndir: ~/personal-config/work\n",
			},
			home: map[string]string{
				"personal-config/harnesses/personal.yaml":     "runtime: claude\ndir: ~/.personal\n",
				".local/state/harnessy/records/personal.json": `{"configDir": "$HOME/personal-config", "dir": "$HOME/.personal"}` + "\n",
			},
			commands: [][]string{{"check"}, {"plan"}, {"apply"}},
		},
		{
			name: "harness dir reaching the dir of a harness another config dir owns through a link is refused",
			config: map[string]string{
				"harnesses/claude-scratch.yaml": "runtime: claude\ndir: ~/.claude/sub\n",
			},
			home: map[string]string{
				".claude-real/file": "",
				".claude":           "-> $HOME/.claude-real",
				".local/state/harnessy/records/claude-real.json": `{"configDir": "$HOME/real-config", "dir": "$HOME/.claude-real"}` + "\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "harness dir that is another config dir that owns a rollout record is refused",
			config: map[string]string{
				"harnesses/work.yaml": "runtime: claude\ndir: ~/personal-config\n",
			},
			home: map[string]string{
				"personal-config/harnesses/personal.yaml":     "runtime: claude\ndir: ~/.personal\n",
				".local/state/harnessy/records/personal.json": `{"configDir": "$HOME/personal-config", "dir": "$HOME/.personal"}` + "\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "config dir holding the dir of a harness another config dir rolled out first is refused",
			config: map[string]string{
				"harnesses/personal.yaml": "runtime: claude\ndir: ~/.personal\n",
			},
			home: map[string]string{
				"work-config/harnesses/work.yaml": "runtime: claude\ndir: $CONFIG/work\n",
			},
			commands: [][]string{{"apply", "--config", "$HOME/work-config"}, {"plan"}, {"apply"}},
		},
		{
			name: "harness dir containing another config dir that owns a rollout record is refused",
			config: map[string]string{
				"harnesses/work.yaml": "runtime: claude\ndir: ~/nest\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/personal.json": `{"configDir": "$HOME/nest/personal-config", "dir": "$HOME/.personal"}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "harness dir reaching another config dir through a link is refused",
			config: map[string]string{
				"harnesses/work.yaml": "runtime: claude\ndir: ~/personal-link/work\n",
			},
			home: map[string]string{
				"personal-config/harnesses/personal.yaml": "runtime: claude\ndir: ~/.personal\n",
				"personal-link": "-> $HOME/personal-config",
				".local/state/harnessy/records/personal.json": `{"configDir": "$HOME/personal-config", "dir": "$HOME/.personal"}` + "\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "harness dir inside the dir of a harness the same config dir owns under another name is planned",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-old/sub\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/claude-old.json": `{"configDir": "$CONFIG", "dir": "$HOME/.claude-old"}` + "\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "harness dir inside the dir of a rollout record without an owner is planned",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-old/sub\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/claude-old.json": `{"dir": "$HOME/.claude-old"}` + "\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "config dir reached through another path owns its rollout records",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				"config-link":             "-> $CONFIG",
				".claude-test/skills/foo": "-> $CONFIG/catalog/skills/foo",
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$HOME/config-link", "dir": "$HOME/.claude-test", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "rollout record with a relative config dir is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/claude-test.json": `{"configDir": "config", "dir": "$HOME/.claude-test"}` + "\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "moving a harness dir within the config dir that owns its record removes owned links from the old dir",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-old/skills/foo":                         "-> $CONFIG/catalog/skills/foo",
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$CONFIG", "dir": "$HOME/.claude-old", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "rollout record with a link path outside the harness dir is rejected",
			config: map[string]string{
				"harnesses/claude-old.yaml": "runtime: claude\ndir: ~/.claude-old\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/claude-old.json": `{"dir": "$HOME/.claude-old", "links": [{"path": "../x", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "rollout record with a relative dir is rejected",
			config: map[string]string{
				"harnesses/claude-old.yaml": "runtime: claude\ndir: ~/.claude-old\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/claude-old.json": `{"dir": ".claude-old", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "rollout record with an unclean dir is rejected",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test/"}` + "\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "harness dir reached through another path is not a move",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test":           "-> $HOME/real-claude",
				"real-claude/skills/foo": "-> $CONFIG/catalog/skills/foo",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/real-claude", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "two harnesses sharing a dir are rejected",
			config: map[string]string{
				"harnesses/a.yaml": "runtime: claude\ndir: ~/.claude-test\n",
				"harnesses/b.yaml": "runtime: claude\ndir: ~/.claude-test/\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "harness file without a name is rejected",
			config: map[string]string{
				"harnesses/.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "symlinked skills dir stops the rollout",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills": "-> $HOME/elsewhere",
				"elsewhere/keep":      "keep\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "dropped skill behind a symlinked skills dir stops the rollout",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills": "-> $HOME/elsewhere",
				"elsewhere/foo":       "-> $CONFIG/catalog/skills/foo",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "moving an opencode harness whose old config dir is a symlink stops the rollout",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\n",
			},
			home: map[string]string{
				".opencode-old/config":                             "-> $HOME/elsewhere",
				"elsewhere/opencode/opencode.json":                 `{"mcp": {"servers": {"old": {"type": "local", "command": ["old-mcp"]}}}}` + "\n",
				".local/state/harnessy/records/opencode-test.json": `{"dir": "$HOME/.opencode-old", "entries": [{"path": "config/opencode/opencode.json", "key": ["mcp", "servers", "old"], "hash": "sha256:6bbda5c5c30470a4c0c5331dd042eb3c13566dafa93f2b4583cd950b3f89b0f2"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "skills dir replaced by a symlink after planning stops the apply",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/settings.json": "{}\n",
			},
			changedAfterPlan: map[string]string{
				".claude-test/skills": "-> $HOME/elsewhere",
				"elsewhere/keep":      "keep\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "native file dir replaced by a symlink after planning stops the apply",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nmcp: [local]\n",
				"catalog/mcp.yaml":             "local:\n  type: stdio\n  command: local-mcp\n",
			},
			home: map[string]string{
				".opencode-test/config/opencode/service.json":      `{"disabled":true}` + "\n",
				".local/state/harnessy/records/opencode-test.json": `{"dir": "$HOME/.opencode-test", "files": [{"path": "config/opencode/service.json", "hash": "sha256:eb02d34487ad9f05859fdf900d4f4086c54b4d99a8781c4aab7ab4ff58012b56"}]}` + "\n",
			},
			changedAfterPlan: map[string]string{
				".opencode-test/config":            "-> $HOME/elsewhere",
				"elsewhere/opencode/opencode.json": "{}\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply backs up every existing file it replaces under the state dir",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\nmcp: [local]\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: New\n---\nDo it.\n",
				"catalog/mcp.yaml":          "local:\n  type: stdio\n  command: local-mcp\n",
			},
			home: map[string]string{
				".codex-test/config.toml":                       "model = \"gpt-5\" # hand-made\n",
				".codex-test/agents/plain.toml":                 "name = 'plain'\ndescription = 'Old'\ndeveloper_instructions = \"\"\"\nDo it.\n\"\"\"\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "agents/plain.toml", "hash": "sha256:09b0574b59befc72bb2d0fd609111502931a5f31cb3ed5e141deb3900ae2d227"}]}` + "\n",
			},
			commands: [][]string{{"apply", "-v", "1"}},
		},
		{
			name: "a new backup of a file keeps the earlier ones",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nmcp: [local]\n",
				"catalog/mcp.yaml":          "local:\n  type: stdio\n  command: local-mcp\n",
			},
			home: map[string]string{
				".codex-test/config.toml":                                "model = \"gpt-5\"\n",
				".local/state/harnessy/backups/codex-test/config.toml.1": "model = \"gpt-4\"\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "owned agent file edited after planning stops the apply",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: New\n---\nDo it.\n",
			},
			home: map[string]string{
				".codex-test/agents/plain.toml":                 "name = 'plain'\ndescription = 'Old'\ndeveloper_instructions = \"\"\"\nDo it.\n\"\"\"\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "agents/plain.toml", "hash": "sha256:09b0574b59befc72bb2d0fd609111502931a5f31cb3ed5e141deb3900ae2d227"}]}` + "\n",
			},
			changedAfterPlan: map[string]string{
				".codex-test/agents/plain.toml": "hand-edited\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "identical unowned agent file edited after planning is not adopted",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".codex-test/agents/plain.toml": "name = 'plain'\ndescription = 'Plain'\ndeveloper_instructions = \"\"\"\nDo it.\n\"\"\"\n",
			},
			changedAfterPlan: map[string]string{
				".codex-test/agents/plain.toml": "hand-edited\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "file appearing at an agent path after planning is not overwritten",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nagents: [plain]\n",
				"catalog/agents/plain.md":   "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			changedAfterPlan: map[string]string{
				".codex-test/agents/plain.toml": "hand-made\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "identical unowned link repointed after planning is not adopted",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo": "-> $CONFIG/catalog/skills/foo",
			},
			changedAfterPlan: map[string]string{
				".claude-test/skills/foo": "-> $HOME/elsewhere",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "owned link repointed after planning stops the apply",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo":                        "-> $HOME/old",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "links": [{"path": "skills/foo", "target": "$HOME/old"}]}` + "\n",
			},
			changedAfterPlan: map[string]string{
				".claude-test/skills/foo": "-> $HOME/elsewhere",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "dropped agent whose dir became a symlink after planning stops the apply",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\n",
			},
			home: map[string]string{
				".codex-test/agents/plain.toml":                 "x\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "files": [{"path": "agents/plain.toml", "hash": "sha256:73cb3858a687a8494ca3323053016282f3dad39d42cf62ca4e79dda2aac7d9ac"}]}` + "\n",
			},
			changedAfterPlan: map[string]string{
				".codex-test/agents":   "-> $HOME/elsewhere",
				"elsewhere/plain.toml": "x\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "unowned link to an identical skill dir elsewhere is adopted and repointed in a claude harness",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo": "-> $HOME/skillshare/foo",
				"skillshare/foo/SKILL.md": "foo\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "unowned link to an identical skill dir elsewhere is adopted and repointed in a codex harness",
			config: map[string]string{
				"harnesses/codex-test.yaml":   "runtime: codex\ndir: ~/.codex-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".codex-test/skills/foo":  "-> $HOME/skillshare/foo",
				"skillshare/foo/SKILL.md": "foo\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "unowned link to an identical skill dir elsewhere is adopted and repointed in an opencode harness",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md":  "foo\n",
			},
			home: map[string]string{
				".opencode-test/config/opencode/skills/foo": "-> $HOME/skillshare/foo",
				"skillshare/foo/SKILL.md":                   "foo\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "unowned relative link to an identical agent file is adopted and repointed in a claude harness",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nagents: [plain]\n",
				"catalog/agents/plain.md":    "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".claude-test/agents/plain.md": "-> ../../skillshare/plain.md",
				"skillshare/plain.md":          "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "unowned link to a differing skill dir stops the rollout",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo": "-> $HOME/skillshare/foo",
				"skillshare/foo/SKILL.md": "foo, edited\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "unowned link to an agent file with the same content but another mode stops the rollout",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nagents: [plain]\n",
				"catalog/agents/plain.md":    "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			home: map[string]string{
				".claude-test/agents/plain.md": "-> $HOME/skillshare/plain.md",
				"skillshare/plain.md":          "---\nname: plain\ndescription: Plain\n---\nDo it.\n",
			},
			modes:    map[string]os.FileMode{"skillshare/plain.md": 0600},
			commands: [][]string{{"apply"}},
		},
		{
			name: "dangling unowned link at a skill path stops the rollout",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo": "-> $HOME/gone",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "skill dir behind an identical unowned link edited after planning is not adopted",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo": "-> $HOME/skillshare/foo",
				"skillshare/foo/SKILL.md": "foo\n",
			},
			changedAfterPlan: map[string]string{
				"skillshare/foo/SKILL.md": "foo, edited\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "owned mcp entry edited after planning stops the apply",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nmcp: [github]\n",
				"catalog/mcp.yaml":          "github:\n  type: http\n  url: https://new.example.com/mcp\n",
			},
			home: map[string]string{
				".codex-test/config.toml":                       "[mcp_servers.github]\nurl = \"https://old.example.com/mcp\"\n",
				".local/state/harnessy/records/codex-test.json": `{"dir": "$HOME/.codex-test", "entries": [{"path": "config.toml", "key": ["mcp_servers", "github"], "hash": "sha256:542e7e1283f8ff85803259f76e2a34c5bcf852a909af65f2fdf84a535f6a6012"}]}` + "\n",
			},
			changedAfterPlan: map[string]string{
				".codex-test/config.toml": "[mcp_servers.github]\nurl = \"https://hand-edited.example.com/mcp\"\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "t3 ids adopt existing providers",
			config: map[string]string{
				"harnesses/claude-personal.yaml": "runtime: claude\ndir: ~/.claude-personal\nt3:\n  id: claudeAgent_claude_personal\n  displayName: Claude-Personal\n  favorites: [opus]\n  hiddenModels: [haiku]\n  customModels: [custom]\n",
				"harnesses/enmass.yaml":          "runtime: claude\ndir: ~/.enmass\nt3: {id: claudeAgent_enmass}\n",
				"harnesses/codex.yaml":           "runtime: codex\ndir: ~/.codex\nt3: {}\n",
			},
			home: map[string]string{
				".t3/userdata/settings.json": `{"providerInstances":{"claudeAgent_claude_personal":{"driver":"claudeAgent","displayName":"Claude-Personal","config":{"homePath":"~/.claude-personal","customModels":["custom"]}},"claudeAgent_enmass":{"driver":"claudeAgent","config":{"homePath":"~/.enmass"}},"codex":{"driver":"codex","config":{"homePath":"$HOME/.codex"}},"other":{"enabled":false}},"favorites":[{"provider":"claudeAgent_claude_personal","model":"opus"}],"providerModelPreferences":{"claudeAgent_claude_personal":{"hiddenModels":["haiku"]}},"worktreesDirectory":"~/worktrees"}` + "\n",
			},
			hashed:   []string{"$HOME/.codex"},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}, {"apply"}},
		},
		{
			name: "t3 id owned by another config dir is refused",
			config: map[string]string{
				"harnesses/scratch.yaml": "runtime: claude\ndir: ~/.scratch\nt3: {id: shared}\n",
			},
			home: map[string]string{
				".t3/userdata/settings.json":              `{"providerInstances":{"shared":{"driver":"claudeAgent"}}}` + "\n",
				".local/state/harnessy/records/real.json": `{"configDir":"$HOME/real-config","dir":"$HOME/.real","t3Entries":[{"path":"settings.json","key":["providerInstances","shared","driver"],"hash":"sha256:old"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "switching t3 id leaves old provider intact",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nt3: {id: existing}\n",
			},
			home: map[string]string{
				".t3/userdata/settings.json":                     `{"favorites":[{"provider":"claude-test","model":"claude-opus-4-6"}],"providerInstances":{"claude-test":{"driver":"claudeAgent"},"existing":{"driver":"claudeAgent","config":{"homePath":"~/.claude-test"}}}}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"dir":"$HOME/.claude-test","t3Entries":[{"path":"settings.json","key":["favorites"],"match":{"model":"claude-opus-4-6","provider":"claude-test"},"hash":"sha256:5c3ab3bbb7392de8fe659461887f708e077517d08d03c28534204e1e055fec3c"},{"path":"settings.json","key":["providerInstances","claude-test","driver"],"hash":"sha256:old"}]}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "t3 id with different home conflicts",
			config: map[string]string{
				"harnesses/enmass.yaml": "runtime: claude\ndir: ~/.enmass\nt3: {id: claudeAgent_enmass}\n",
			},
			home: map[string]string{
				".t3/userdata/settings.json": `{"providerInstances":{"claudeAgent_enmass":{"driver":"claudeAgent","config":{"homePath":"~/.other"}}}}` + "\n",
			},
			commands: [][]string{{"plan"}, {"apply"}},
		},
		{
			name: "apply registers a claude harness in t3 with its dir as home path and keeps unrelated t3 settings",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nsettings:\n  env:\n    LOG_LEVEL: debug\nt3:\n  displayName: Claude test\n  favorites: [claude-opus-4-6]\n  customModels: [claude-custom]\n  hiddenModels: [claude-haiku-4-5]\n",
			},
			home: map[string]string{
				".t3/userdata/settings.json": `{"favorites": [{"provider": "codex", "model": "gpt-5"}], "providerInstances": {"codex": {"driver": "codex", "enabled": false}}, "providerModelPreferences": {"codex": {"hiddenModels": ["gpt-4"]}}, "worktreesDirectory": "~/worktrees"}` + "\n",
			},
			hashed:   []string{"$HOME/.claude-test"},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "apply registers a codex harness in t3 with its dir as home path",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nsettings:\n  shell_environment_policy:\n    set:\n      LOG_LEVEL: debug\nt3:\n  displayName: Codex test\n",
			},
			hashed:   []string{"$HOME/.codex-test"},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "t3 enabled registers Hearth and disables a custom codex id",
			config: map[string]string{
				"harnesses/hearth.yaml":   "runtime: opencode\ndir: ~/.opencode-hearth\nt3:\n  displayName: Hearth\n  enabled: true\n",
				"harnesses/work.yaml":     "runtime: codex\ndir: ~/.work\nt3: {id: codex_work, enabled: false}\n",
				"harnesses/personal.yaml": "runtime: claude\ndir: ~/.personal\nt3: {}\n",
			},
			home: map[string]string{
				".t3/userdata/settings.json": `{"providerInstances":{"personal":{"enabled":false}},"projectOverrides":{"project":{"providerInstances":{"hearth":{"enabled":false}}}},"worktreesDirectory":"~/worktrees"}` + "\n",
			},
			hashed: []string{"$HOME/.work", "$HOME/.personal"},
			hashedJSON: []string{
				`{"name":"XDG_CACHE_HOME","sensitive":false,"value":"$HOME/.opencode-hearth/cache"}`,
				`{"name":"XDG_CONFIG_HOME","sensitive":false,"value":"$HOME/.opencode-hearth/config"}`,
				`{"name":"XDG_DATA_HOME","sensitive":false,"value":"$HOME/.opencode-hearth/data"}`,
				`{"name":"XDG_STATE_HOME","sensitive":false,"value":"$HOME/.opencode-hearth/state"}`,
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "t3 enabled conflicts with an unowned flag",
			config: map[string]string{
				"harnesses/work.yaml": "runtime: codex\ndir: ~/.work\nt3: {enabled: false}\n",
			},
			home: map[string]string{
				".t3/userdata/settings.json": `{"providerInstances":{"work":{"enabled":true}}}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply registers an opencode harness in t3 with isolated xdg dirs and the claude code switch off",
			config: map[string]string{
				"harnesses/open.yaml": "runtime: opencode\ndir: ~/.opencode-test\nt3: {id: opencode-test}\n",
			},
			home: map[string]string{
				".t3/userdata/settings.json": `{"providerInstances":{"opencode-test":{"environment":[{"name":"API_TOKEN","value":"","sensitive":true,"valueRedacted":true}]}}}` + "\n",
				".t3/userdata/secrets/provider-env-b3BlbmNvZGUtdGVzdA-QVBJX1RPS0VO.bin": "sk-user",
			},
			modes:   map[string]os.FileMode{".t3/userdata/secrets/provider-env-b3BlbmNvZGUtdGVzdA-QVBJX1RPS0VO.bin": 0600},
			secrets: []string{"sk-user"},
			hashedJSON: []string{
				`{"name":"XDG_CACHE_HOME","sensitive":false,"value":"$HOME/.opencode-test/cache"}`,
				`{"name":"XDG_CONFIG_HOME","sensitive":false,"value":"$HOME/.opencode-test/config"}`,
				`{"name":"XDG_DATA_HOME","sensitive":false,"value":"$HOME/.opencode-test/data"}`,
				`{"name":"XDG_STATE_HOME","sensitive":false,"value":"$HOME/.opencode-test/state"}`,
			},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "dropping an env var stops managing it and leaves it in t3",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nt3: {}\n",
			},
			home: map[string]string{
				".claude-test/keep":          "",
				".t3/userdata/settings.json": `{"providerInstances": {"claude-test": {"driver": "claudeAgent", "config": {"homePath": "$HOME/.claude-test"}, "environment": [{"name": "OLD", "value": "x", "sensitive": false}, {"name": "API_TOKEN", "value": "", "sensitive": true, "valueRedacted": true}]}}}` + "\n",
				".t3/userdata/secrets/provider-env-Y2xhdWRlLXRlc3Q-QVBJX1RPS0VO.bin": "sk-old",
				".local/state/harnessy/records/claude-test.json":                     `{"configDir": "$CONFIG", "dir": "$HOME/.claude-test", "t3Entries": [{"path": "settings.json", "key": ["providerInstances", "claude-test", "environment"], "match": {"name": "OLD"}, "hash": "sha256:7348b980361150b89db14834d526116358a32685f01ee9efa75e793fff293e58", "setting": true}, {"path": "settings.json", "key": ["providerInstances", "claude-test", "environment"], "match": {"name": "API_TOKEN"}, "hash": "sha256:2911866b3d5b51a5d537dcaf3f40d3d1257f034c0a087919711c1835e1bf349c", "setting": true}], "t3Files": [{"path": "secrets/provider-env-Y2xhdWRlLXRlc3Q-QVBJX1RPS0VO.bin", "hash": "sha256:d3e64608f5182a4408eef248830800d9f4b82167cb91b4b193ac488aa1235fc9"}]}` + "\n",
			},
			modes:    map[string]os.FileMode{".t3/userdata/secrets/provider-env-Y2xhdWRlLXRlc3Q-QVBJX1RPS0VO.bin": 0600},
			hashed:   []string{"$HOME/.claude-test"},
			secrets:  []string{"sk-old"},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "deleting the t3 block drops the t3 instance and leaves it in place",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-test/keep":          "",
				".t3/userdata/settings.json": `{"providerInstances": {"claude-test": {"driver": "claudeAgent", "environment": [{"name": "API_TOKEN", "value": "", "sensitive": true, "valueRedacted": true}]}}}` + "\n",
				".t3/userdata/secrets/provider-env-Y2xhdWRlLXRlc3Q-QVBJX1RPS0VO.bin": "sk-old",
				".local/state/harnessy/records/claude-test.json":                     `{"configDir": "$CONFIG", "dir": "$HOME/.claude-test", "t3Entries": [{"path": "settings.json", "key": ["providerInstances", "claude-test", "driver"], "hash": "sha256:88bc07c6de1b48f0e391665e2df848004808321b1887b25a3ec4d4c6150a11cf"}, {"path": "settings.json", "key": ["providerInstances", "claude-test", "environment"], "match": {"name": "API_TOKEN"}, "hash": "sha256:2911866b3d5b51a5d537dcaf3f40d3d1257f034c0a087919711c1835e1bf349c", "setting": true}], "t3Files": [{"path": "secrets/provider-env-Y2xhdWRlLXRlc3Q-QVBJX1RPS0VO.bin", "hash": "sha256:d3e64608f5182a4408eef248830800d9f4b82167cb91b4b193ac488aa1235fc9"}]}` + "\n",
			},
			modes:    map[string]os.FileMode{".t3/userdata/secrets/provider-env-Y2xhdWRlLXRlc3Q-QVBJX1RPS0VO.bin": 0600},
			secrets:  []string{"sk-old"},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "dropping a t3 favorite removes it and keeps the others",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nt3: {}\n",
			},
			home: map[string]string{
				".claude-test/keep":                              "",
				".t3/userdata/settings.json":                     `{"favorites": [{"provider": "codex", "model": "gpt-5"}, {"provider": "claude-test", "model": "claude-opus-4-6"}, {"provider": "claude-test", "model": "hand-made"}], "providerInstances": {"claude-test": {"driver": "claudeAgent", "config": {"homePath": "$HOME/.claude-test"}}}}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$CONFIG", "dir": "$HOME/.claude-test", "t3Entries": [{"path": "settings.json", "key": ["favorites"], "match": {"model": "claude-opus-4-6", "provider": "claude-test"}, "hash": "sha256:5c3ab3bbb7392de8fe659461887f708e077517d08d03c28534204e1e055fec3c"}]}` + "\n",
			},
			hashed:   []string{"$HOME/.claude-test"},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "owned t3 entry edited in t3 is reset to the declaration",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nt3:\n  hiddenModels: [claude-haiku-4-5]\n",
			},
			home: map[string]string{
				".claude-test/keep":                              "",
				".t3/userdata/settings.json":                     `{"providerInstances": {"claude-test": {"driver": "claudeAgent", "config": {"homePath": "$HOME/.claude-test"}}}, "providerModelPreferences": {"claude-test": {"hiddenModels": ["claude-haiku-4-5", "claude-sonnet-4-5"]}}}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$CONFIG", "dir": "$HOME/.claude-test", "t3Entries": [{"path": "settings.json", "key": ["providerModelPreferences", "claude-test", "hiddenModels"], "hash": "sha256:394648ad4722d1f8b39bf525c160aca80b222f058c7aa6c21260c5ed6d05f424"}]}` + "\n",
			},
			hashed:   []string{"$HOME/.claude-test"},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
		},
		{
			name: "unowned t3 instance field that differs stops the rollout",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nt3:\n  displayName: Claude test\n",
			},
			home: map[string]string{
				".t3/userdata/settings.json": `{"providerInstances": {"claude-test": {"driver": "claudeAgent", "displayName": "Hand-made"}}}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "identical unowned t3 instance is adopted",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nt3:\n  displayName: Codex test\n",
			},
			home: map[string]string{
				".codex-test/keep":           "",
				".t3/userdata/settings.json": `{"providerInstances": {"codex-test": {"config": {"homePath": "$HOME/.codex-test"}, "displayName": "Codex test", "driver": "codex", "enabled": true, "environment": [{"name": "LOG_LEVEL", "sensitive": false, "value": "debug"}]}}}` + "\n",
			},
			hashed:   []string{"$HOME/.codex-test"},
			commands: [][]string{{"plan"}, {"apply"}, {"plan"}},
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
			s.changedAfterPlan = tt.changedAfterPlan
			var out strings.Builder
			for _, args := range tt.commands {
				var expanded []string
				for _, arg := range args {
					expanded = append(expanded, s.expand(arg))
				}
				out.WriteString(s.run(expanded...))
			}
			settings, err := os.ReadFile(filepath.Join(s.home, ".t3", "userdata", "settings.json"))
			if err != nil && !errors.Is(err, fs.ErrNotExist) {
				t.Fatal(err)
			}
			paths, err := filepath.Glob(filepath.Join(s.home, ".local", "state", "harnessy", "records", "*.json"))
			if err != nil {
				t.Fatal(err)
			}
			var records string
			for _, path := range paths {
				data, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				records += string(data)
			}
			for _, secret := range tt.secrets {
				for name, text := range map[string]string{"command output": out.String(), "T3's settings file": string(settings), "the rollout records": records} {
					if strings.Contains(text, secret) {
						t.Errorf("%s shows the secret %q:\n%s", name, secret, text)
					}
				}
			}
			if _, err := os.Lstat(filepath.Join(s.home, ".agents")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("$HOME/.agents must never exist, Lstat: %v", err)
			}
			out.WriteString("--- home\n")
			out.WriteString(s.tree())
			got := out.String()
			for _, value := range tt.hashed {
				data, err := json.Marshal(s.expand(value))
				if err != nil {
					t.Fatal(err)
				}
				sum := sha256.Sum256(data)
				got = strings.ReplaceAll(got, "sha256:"+hex.EncodeToString(sum[:]), fmt.Sprintf("hash(%q)", value))
			}
			for _, value := range tt.hashedJSON {
				sum := sha256.Sum256([]byte(s.expand(value)))
				got = strings.ReplaceAll(got, "sha256:"+hex.EncodeToString(sum[:]), fmt.Sprintf("hash(%s)", value))
			}
			assertGolden(t, got)
		})
	}
}

// TestReapplyChangesNothing checks that a second apply leaves every entry
// in the home dir byte for byte as it was, with the same mtimes and links.
func TestReapplyChangesNothing(t *testing.T) {
	for _, tt := range []struct {
		name   string
		config map[string]string
		// home holds files to create below the home dir first.
		home map[string]string
		// modes sets the permission bits of home entries after they are
		// created.
		modes map[string]os.FileMode
	}{
		{
			name: "skills",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo, bar]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
				"catalog/skills/bar/SKILL.md": "bar\n",
			},
		},
		{
			name: "codex skills",
			config: map[string]string{
				"harnesses/codex-test.yaml":   "runtime: codex\ndir: ~/.codex-test\nskills: [foo, bar]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
				"catalog/skills/bar/SKILL.md": "bar\n",
			},
		},
		{
			name: "opencode skills",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nskills: [foo, bar]\n",
				"catalog/skills/foo/SKILL.md":  "foo\n",
				"catalog/skills/bar/SKILL.md":  "bar\n",
			},
		},
		{
			name: "claude agents",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nagents: [reviewer]\n",
				"catalog/agents/reviewer.md": "---\nname: reviewer\ndescription: Reviews code\nmodel: opus\n---\nYou review code.\n",
			},
		},
		{
			name: "codex agents",
			config: map[string]string{
				"harnesses/codex-test.yaml":  "runtime: codex\ndir: ~/.codex-test\nagents: [reviewer]\n",
				"catalog/agents/reviewer.md": "---\nname: reviewer\ndescription: Reviews code\nmodel: opus\n---\nYou review code.\n",
			},
		},
		{
			name: "opencode agents",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nagents: [reviewer]\n",
				"catalog/agents/reviewer.md":   "---\nname: reviewer\ndescription: Reviews code\nmodel: opus\n---\nYou review code.\n",
			},
		},
		{
			name: "claude mcp servers",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nmcp: [github, local]\n",
				"catalog/mcp.yaml":           "github:\n  type: http\n  url: https://api.example.com/mcp\nlocal:\n  type: stdio\n  command: local-mcp\n  args: [--verbose]\n  env:\n    LOG_LEVEL: debug\n",
			},
			home: map[string]string{
				".claude-test/.claude.json": `{"mcpServers": {"hand-made": {"type": "stdio", "command": "hand-made-mcp"}}, "userID": "abc"}` + "\n",
			},
		},
		{
			name: "codex mcp servers",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nmcp: [github, local]\n",
				"catalog/mcp.yaml":          "github:\n  type: http\n  url: https://api.example.com/mcp\nlocal:\n  type: stdio\n  command: local-mcp\n  args: [--verbose]\n  env:\n    LOG_LEVEL: debug\n",
			},
			home: map[string]string{
				".codex-test/config.toml": "model = \"gpt-5\"\n\n# hand-made\n[mcp_servers.hand-made]\ncommand = \"hand-made-mcp\"\n",
			},
		},
		{
			name: "opencode mcp servers",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nmcp: [github, local]\n",
				"catalog/mcp.yaml":             "github:\n  type: http\n  url: https://api.example.com/mcp\nlocal:\n  type: stdio\n  command: local-mcp\n  args: [--verbose]\n  env:\n    LOG_LEVEL: debug\n",
			},
			home: map[string]string{
				".opencode-test/config/opencode/opencode.json": `{"mcp": {"servers": {"hand-made": {"type": "local", "command": ["hand-made-mcp"]}}}}` + "\n",
			},
		},
		{
			name: "claude settings, api key file and instructions",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\napiKeyFile: ~/key\ninstructions: instructions.md\nsettings:\n  model: opus\n  permissions:\n    allow: [Read]\n  statusLine: null\n",
				"instructions.md":            "Be concise.\n",
			},
			home: map[string]string{
				".claude-test/settings.json": `{"theme": "dark"}` + "\n",
				"key":                        "sk-test\n",
			},
			modes: map[string]os.FileMode{"key": 0600},
		},
		{
			name: "codex settings and instructions",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\ninstructions: instructions.md\nmcp: [local]\nsettings:\n  model: gpt-5\n  features:\n    web_search_request: true\n",
				"instructions.md":           "Be concise.\n",
				"catalog/mcp.yaml":          "local:\n  type: stdio\n  command: local-mcp\n",
			},
			home: map[string]string{
				".codex-test/config.toml": "# hand-made\nmodel_provider = \"openai\"\n",
			},
		},
		{
			name: "opencode settings, instructions and service",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\ninstructions: instructions.md\nsettings:\n  theme: dark\n  tui:\n    scroll_speed: 3\n",
				"instructions.md":              "Be concise.\n",
			},
		},
		{
			name: "claude t3 instance with model preferences",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nt3:\n  displayName: Claude test\n  favorites: [claude-opus-4-6]\n  customModels: [claude-custom]\n  hiddenModels: [claude-haiku-4-5]\n",
			},
			home: map[string]string{
				".t3/userdata/settings.json": `{"favorites": [{"provider": "codex", "model": "gpt-5"}], "worktreesDirectory": "~/worktrees"}` + "\n",
			},
		},
		{
			name: "codex t3 instance with native shell environment policy",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nsettings:\n  shell_environment_policy:\n    set:\n      LOG_LEVEL: debug\nt3: {}\n",
			},
		},
		{
			name: "opencode t3 instance with isolation env",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nt3:\n  displayName: OpenCode test\n",
			},
		},
		{
			name: "no skills",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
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
			s.run("apply")
			before := s.snapshot(s.home)
			// Give a rewrite a later mtime than the first apply's.
			time.Sleep(10 * time.Millisecond)
			out := s.run("apply")
			if diff := cmp.Diff(before, s.snapshot(s.home)); len(diff) > 0 {
				t.Fatalf("second apply changed the home dir (-before +after):\n%s\n%s", diff, out)
			}
		})
	}
}

// TestForeignDirCase compares a harness dir with the dir of a harness
// another config dir owns by the filesystem's case rules, like check does
// within one config dir.
func TestForeignDirCase(t *testing.T) {
	for _, tt := range []struct{ name, owned, dir, probe, alias string }{
		{"ascii", "Real/New", "real/new/sub", "Real", "real"},
		{"unicode", "Σ/New", "ς/new/sub", "Σ", "ς"},
		{"missing", "Real/Σ", "Real/ς/sub", "Real", "real"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, map[string]string{
				"harnesses/scratch.yaml": "runtime: codex\ndir: ~/" + tt.dir + "\n",
			})
			s.populate(map[string]string{
				tt.probe + "/file":                        "",
				".local/state/harnessy/records/real.json": `{"configDir": "$HOME/real-config", "dir": "$HOME/` + tt.owned + `"}` + "\n",
			})
			name := "insensitive"
			if _, err := os.Stat(filepath.Join(s.home, tt.alias)); os.IsNotExist(err) {
				name = "sensitive"
			} else if err != nil {
				t.Fatal(err)
			}
			t.Run(name, func(t *testing.T) { assertGolden(t, s.run("plan")) })
		})
	}
}
