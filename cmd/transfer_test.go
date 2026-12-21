package cmd_test

import (
	"strings"
	"testing"
)

// TestTransfer runs transfer, and the applies around it, in a sandbox whose
// home may hold a second config dir, the previous owner. The golden shows
// the command output and the home tree, rollout records included.
func TestTransfer(t *testing.T) {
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
			name: "transfer rewrites only the owner and prints the previous owner",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo":                        "-> $HOME/real-config/catalog/skills/foo",
				".claude-test/skills/bar":                        "-> $HOME/real-config/catalog/skills/bar",
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$HOME/real-config", "dir": "$HOME/.claude-test", "links": [{"path": "skills/bar", "target": "$HOME/real-config/catalog/skills/bar"}, {"path": "skills/foo", "target": "$HOME/real-config/catalog/skills/foo"}], "files": [{"path": "agents/steve.md", "hash": "sha256:00"}], "entries": [{"path": "settings.json", "key": ["model"], "hash": "sha256:01", "setting": true}], "copyDirs": ["skills/baz"], "t3Entries": [{"path": "settings.json", "key": ["providerInstances", "claude-test"], "hash": "sha256:02"}]}` + "\n",
			},
			commands: [][]string{{"transfer", "claude-test"}},
		},
		{
			name: "transfer refuses a harness the config dir has no harness file for",
			config: map[string]string{
				"harnesses/other.yaml": "runtime: claude\ndir: ~/.other\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$HOME/real-config", "dir": "$HOME/.claude-test"}` + "\n",
			},
			commands: [][]string{{"transfer", "claude-test"}, {"transfer", "../records/claude-test"}},
		},
		{
			name: "transfer refuses a harness without a rollout record",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			commands: [][]string{{"transfer", "claude-test"}},
		},
		{
			name: "transfer of a harness the config dir already owns changes nothing",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$CONFIG", "dir": "$HOME/.claude-test"}` + "\n",
			},
			commands: [][]string{{"transfer", "claude-test"}},
		},
		{
			name: "transfer of a harness the config dir owns through another path changes nothing",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				"config-link": "-> $CONFIG",
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$HOME/config-link", "dir": "$HOME/.claude-test"}` + "\n",
			},
			commands: [][]string{{"transfer", "claude-test"}},
		},
		{
			name: "transfer of a rollout record that names no owner",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test"}` + "\n",
			},
			commands: [][]string{{"transfer", "claude-test"}},
		},
		{
			name: "after transfer apply removes what the new declaration dropped and the old config dir is refused",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				"real-config/harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo, bar]\n",
				"real-config/catalog/skills/foo/SKILL.md": "foo\n",
				"real-config/catalog/skills/bar/SKILL.md": "bar\n",
			},
			commands: [][]string{
				{"apply", "--config", "$HOME/real-config"},
				{"apply"},
				{"transfer", "claude-test"},
				{"apply"},
				{"apply", "--config", "$HOME/real-config"},
			},
		},
		{
			name: "transfer from a config dir whose old path is gone",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo":                        "-> $HOME/old-config/catalog/skills/foo",
				".claude-test/skills/bar":                        "-> $HOME/old-config/catalog/skills/bar",
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$HOME/old-config", "dir": "$HOME/.claude-test", "links": [{"path": "skills/bar", "target": "$HOME/old-config/catalog/skills/bar"}, {"path": "skills/foo", "target": "$HOME/old-config/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"transfer", "claude-test"}, {"apply"}},
		},
		{
			name: "after transfer apply moves the harness to the dir the new harness file declares",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-new\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-old/skills/foo":                         "-> $HOME/real-config/catalog/skills/foo",
				".claude-old/skills/bar":                         "-> $HOME/real-config/catalog/skills/bar",
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$HOME/real-config", "dir": "$HOME/.claude-old", "links": [{"path": "skills/bar", "target": "$HOME/real-config/catalog/skills/bar"}, {"path": "skills/foo", "target": "$HOME/real-config/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"transfer", "claude-test"}, {"apply"}},
		},
		{
			name: "transfer leaves a dir another config dir owns for apply to refuse",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-other\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/claude-test.json":  `{"configDir": "$HOME/real-config", "dir": "$HOME/.claude-test"}` + "\n",
				".local/state/harnessy/records/claude-other.json": `{"configDir": "$HOME/other-config", "dir": "$HOME/.claude-other"}` + "\n",
			},
			commands: [][]string{{"transfer", "claude-test"}, {"apply"}},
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
