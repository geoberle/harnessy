package cmd_test

import (
	"strings"
	"testing"
)

// TestForget runs forget, and the applies around it, in a sandbox whose
// home may hold other config dirs. The golden shows the command output and
// the home tree, rollout records and their backups included.
func TestForget(t *testing.T) {
	for _, tt := range []struct {
		name   string
		config map[string]string
		// home holds files and links (values starting with "-> ") to create
		// below the home dir first; $HOME and $CONFIG are expanded.
		home map[string]string
		// commands have $HOME and $CONFIG expanded in their arguments.
		commands [][]string
	}{
		{
			name: "forget backs up and deletes the rollout record and prints what it owned",
			config: map[string]string{
				"harnesses/other.yaml": "runtime: claude\ndir: ~/.other\n",
			},
			home: map[string]string{
				".claude-test/skills/foo":                        "-> $HOME/real-config/catalog/skills/foo",
				".claude-test/agents/steve.md":                   "steve\n",
				".claude-test/settings.json":                     `{"model": "opus"}` + "\n",
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$HOME/real-config", "dir": "$HOME/.claude-test", "links": [{"path": "skills/foo", "target": "$HOME/real-config/catalog/skills/foo"}], "files": [{"path": "agents/steve.md", "hash": "sha256:00"}], "entries": [{"path": "settings.json", "key": ["model"], "hash": "sha256:01", "setting": true}, {"path": "settings.json", "key": ["mcpServers", "list"], "match": {"name": "jira"}, "hash": "sha256:03"}], "copyDirs": ["skills/baz"], "t3Entries": [{"path": "settings.json", "key": ["providerInstances", "claude-test"], "hash": "sha256:02"}]}` + "\n",
			},
			commands: [][]string{{"forget", "claude-test"}},
		},
		{
			name:   "forget keeps the earlier backups of a rollout record",
			config: map[string]string{},
			home: map[string]string{
				".local/state/harnessy/backups/records/claude-test.json.1": "earlier\n",
				".local/state/harnessy/records/claude-test.json":           `{"dir": "$HOME/.claude-test"}` + "\n",
			},
			commands: [][]string{{"forget", "claude-test"}},
		},
		{
			name:   "forget deletes a rollout record that is no JSON and says why it is unreadable",
			config: map[string]string{},
			home: map[string]string{
				".local/state/harnessy/records/claude-test.json": "{not json\n",
			},
			commands: [][]string{{"forget", "claude-test"}, {"forget", "claude-test"}},
		},
		{
			name:   "forget deletes a rollout record with a relative dir and says why it is unreadable",
			config: map[string]string{},
			home: map[string]string{
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$HOME/real-config", "dir": "claude-test"}` + "\n",
			},
			commands: [][]string{{"forget", "claude-test"}},
		},
		{
			name: "forget refuses a harness the config dir declares",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$CONFIG", "dir": "$HOME/.claude-test"}` + "\n",
			},
			commands: [][]string{{"forget", "claude-test"}},
		},
		{
			name:   "forget refuses a harness the config dir declares with a dangling link",
			config: map[string]string{},
			home: map[string]string{
				"config/harnesses/claude-test.yaml":              "-> $HOME/missing.yaml",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test"}` + "\n",
			},
			commands: [][]string{{"forget", "claude-test", "--config", "$HOME/config"}},
		},
		{
			name:     "forget refuses a harness without a rollout record",
			config:   map[string]string{},
			commands: [][]string{{"forget", "claude-test"}},
		},
		{
			name:   "forget refuses a name that is no harness name",
			config: map[string]string{},
			home: map[string]string{
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test"}` + "\n",
			},
			commands: [][]string{{"forget", "../records/claude-test"}, {"forget", ".."}, {"forget", "."}, {"forget", ""}},
		},
		{
			name: "after forget another config dir rolls out to the harness name and dir",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				"gone-config-owner/harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo, bar]\n",
				"gone-config-owner/catalog/skills/foo/SKILL.md": "foo\n",
				"gone-config-owner/catalog/skills/bar/SKILL.md": "bar\n",
				"third-config/harnesses/other.yaml":             "runtime: claude\ndir: ~/.other\n",
			},
			commands: [][]string{
				{"apply", "--config", "$HOME/gone-config-owner"},
				{"apply"},
				{"forget", "claude-test", "--config", "$HOME/third-config"},
				{"apply"},
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, tt.config)
			s.populate(tt.home)
			var out strings.Builder
			for _, args := range tt.commands {
				var expanded []string
				for _, arg := range args {
					expanded = append(expanded, s.expand(arg))
				}
				out.WriteString(s.run(expanded...))
			}
			out.WriteString("--- home\n")
			out.WriteString(s.tree())
			assertGolden(t, out.String())
		})
	}
}
