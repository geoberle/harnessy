package cmd_test

import (
	"errors"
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
		// stdin is what every command reads; empty is a non-interactive run.
		stdin string
		// stdinFile delivers stdin through a regular file, not a terminal.
		stdinFile bool
		commands  [][]string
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
			name: "apply rolls out a bundle to a codex harness without individual skills",
			config: map[string]string{
				"harnesses/codex-test.yaml":   "runtime: codex\ndir: ~/.codex-test\nbundles: [base]\n",
				"catalog/bundles.yaml":        "base:\n  skills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			commands: [][]string{{"apply"}},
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
			name: "plan shows a teardown for a rollout record without a harness file",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-old/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".claude-old/skills/gone":                       "-> $CONFIG/catalog/skills/gone",
				".local/state/harnessy/records/claude-old.json": `{"dir": "$HOME/.claude-old", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}, {"path": "skills/missing", "target": "$CONFIG/catalog/skills/missing"}]}` + "\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "teardown confirmed interactively removes owned links and the record",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-old/settings.json":                     "{}\n",
				".claude-old/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".claude-old/skills/hand-made/SKILL.md":         "hand-made\n",
				".local/state/harnessy/records/claude-old.json": `{"dir": "$HOME/.claude-old", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			stdin:    "y\n",
			commands: [][]string{{"apply"}},
		},
		{
			name: "teardown declined interactively writes nothing",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-old/settings.json":                     "{}\n",
				".claude-old/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".claude-old/skills/hand-made/SKILL.md":         "hand-made\n",
				".local/state/harnessy/records/claude-old.json": `{"dir": "$HOME/.claude-old", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			stdin:    "n\n",
			commands: [][]string{{"apply"}},
		},
		{
			name: "non-interactive apply with a teardown pending fails and writes nothing",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-old/settings.json":                     "{}\n",
				".claude-old/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".claude-old/skills/hand-made/SKILL.md":         "hand-made\n",
				".local/state/harnessy/records/claude-old.json": `{"dir": "$HOME/.claude-old", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "allow-teardown tears down without asking",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-old/settings.json":                     "{}\n",
				".claude-old/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".claude-old/skills/hand-made/SKILL.md":         "hand-made\n",
				".local/state/harnessy/records/claude-old.json": `{"dir": "$HOME/.claude-old", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"apply", "--allow-teardown"}},
		},
		{
			name: "allow-teardown tears down a codex harness",
			home: map[string]string{
				".codex-old/config.toml":                       "model = \"x\"\n",
				".codex-old/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".local/state/harnessy/records/codex-old.json": `{"dir": "$HOME/.codex-old", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"apply", "--allow-teardown"}},
		},
		{
			name: "allow-teardown tears down an opencode harness",
			home: map[string]string{
				".opencode-old/config/opencode/opencode.json":     "{}\n",
				".opencode-old/config/opencode/skills/foo":        "-> $CONFIG/catalog/skills/foo",
				".local/state/harnessy/records/opencode-old.json": `{"dir": "$HOME/.opencode-old", "links": [{"path": "config/opencode/skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"apply", "--allow-teardown"}},
		},
		{
			name: "renaming a harness file hands its links over to the new harness",
			config: map[string]string{
				"harnesses/claude-new.yaml":   "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".claude-test/skills/bar":                        "-> $CONFIG/catalog/skills/bar",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "links": [{"path": "skills/bar", "target": "$CONFIG/catalog/skills/bar"}, {"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"apply", "--allow-teardown"}},
		},
		{
			name: "teardown answer is not case-sensitive",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-old/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".local/state/harnessy/records/claude-old.json": `{"dir": "$HOME/.claude-old", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			stdin:    "Yes\n",
			commands: [][]string{{"apply"}},
		},
		{
			name: "teardown answer from a file that is not a terminal is refused",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-old/skills/foo":                        "-> $CONFIG/catalog/skills/foo",
				".local/state/harnessy/records/claude-old.json": `{"dir": "$HOME/.claude-old", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			stdin:     "y\n",
			stdinFile: true,
			commands:  [][]string{{"apply"}},
		},
		{
			name: "rollout record with a link path outside the harness dir is rejected",
			home: map[string]string{
				".local/state/harnessy/records/claude-old.json": `{"dir": "$HOME/.claude-old", "links": [{"path": "../x", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "rollout record with a relative dir is rejected",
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
			name: "teardown of an owned link changed since the last rollout stops the rollout",
			home: map[string]string{
				".claude-old/skills/foo":                        "-> $HOME/elsewhere",
				".local/state/harnessy/records/claude-old.json": `{"dir": "$HOME/.claude-old", "links": [{"path": "skills/foo", "target": "$CONFIG/catalog/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"apply", "--allow-teardown"}},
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
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, tt.config)
			s.populate(tt.home)
			s.stdin = tt.stdin
			s.stdinFile = tt.stdinFile
			var out strings.Builder
			for _, args := range tt.commands {
				out.WriteString(s.run(args...))
			}
			if _, err := os.Lstat(filepath.Join(s.home, ".agents")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("$HOME/.agents must never exist, Lstat: %v", err)
			}
			out.WriteString("--- home\n")
			out.WriteString(s.tree())
			assertGolden(t, out.String())
		})
	}
}

// TestReapplyChangesNothing checks that a second apply leaves every entry
// in the home dir byte for byte as it was, with the same mtimes and links.
func TestReapplyChangesNothing(t *testing.T) {
	for _, tt := range []struct {
		name   string
		config map[string]string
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
			name: "no skills",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, tt.config)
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
