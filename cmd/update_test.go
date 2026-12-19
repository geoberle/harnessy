package cmd_test

import (
	"strings"
	"testing"
)

// TestUpdate moves sources to upstream HEAD, or only locks their current
// ref, against an upstream git repo created in the test and fetched over
// file://. Its last commit is upstream HEAD, so a source pinned to an
// earlier commit sees the repo as having gained commits since. Each case
// compares the command output plus the resulting config dir and home tree,
// cache included, with a golden fixture.
func TestUpdate(t *testing.T) {
	for _, tt := range []struct {
		name string
		// upstream holds the files of each commit; tags maps a tag to a
		// commit index.
		upstream []map[string]string
		tags     map[string]int
		config   map[string]string
		home     map[string]string
		commands [][]string
	}{
		{
			name: "update moves the ref to upstream HEAD, prints the diff of the declared paths only, and apply then updates the links of a claude harness",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n", "skills/bar/SKILL.md": "bar\n", "skills/other/SKILL.md": "other\n"},
				{"skills/foo/SKILL.md": "foo v2\n", "skills/foo/NEW.md": "new\n", "skills/bar/SKILL.md": "bar\n", "skills/other/SKILL.md": "other v2\n"},
			},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo, baz]\n",
				"catalog/sources.yaml":       "# Upstream skills.\nsources:\n- repo: file://$REPO\n  ref: $COMMIT0 # reviewed\n  paths:\n  - path: skills/foo\n  - path: skills/bar\n    as: baz\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n    skills/bar: sha256:fb8d0dc93147af691b798f66392f03f4632f9221e53711949fad85d8426673aa\n",
			},
			commands: [][]string{{"apply"}, {"update"}, {"plan"}, {"apply"}},
		},
		{
			name: "update moves the ref to upstream HEAD, prints the diff of the declared paths only, and apply then updates the links of a codex harness",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n", "skills/bar/SKILL.md": "bar\n", "skills/other/SKILL.md": "other\n"},
				{"skills/foo/SKILL.md": "foo v2\n", "skills/foo/NEW.md": "new\n", "skills/bar/SKILL.md": "bar\n", "skills/other/SKILL.md": "other v2\n"},
			},
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nskills: [foo, baz]\n",
				"catalog/sources.yaml":      "# Upstream skills.\nsources:\n- repo: file://$REPO\n  ref: $COMMIT0 # reviewed\n  paths:\n  - path: skills/foo\n  - path: skills/bar\n    as: baz\n",
				"harnessy.lock":             "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n    skills/bar: sha256:fb8d0dc93147af691b798f66392f03f4632f9221e53711949fad85d8426673aa\n",
			},
			commands: [][]string{{"apply"}, {"update"}, {"plan"}, {"apply"}},
		},
		{
			name: "update moves the ref to upstream HEAD, prints the diff of the declared paths only, and apply then updates the links of an opencode harness",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n", "skills/bar/SKILL.md": "bar\n", "skills/other/SKILL.md": "other\n"},
				{"skills/foo/SKILL.md": "foo v2\n", "skills/foo/NEW.md": "new\n", "skills/bar/SKILL.md": "bar\n", "skills/other/SKILL.md": "other v2\n"},
			},
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nskills: [foo, baz]\n",
				"catalog/sources.yaml":         "# Upstream skills.\nsources:\n- repo: file://$REPO\n  ref: $COMMIT0 # reviewed\n  paths:\n  - path: skills/foo\n  - path: skills/bar\n    as: baz\n",
				"harnessy.lock":                "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n    skills/bar: sha256:fb8d0dc93147af691b798f66392f03f4632f9221e53711949fad85d8426673aa\n",
			},
			commands: [][]string{{"apply"}, {"update"}, {"plan"}, {"apply"}},
		},
		{
			name: "update moves the ref of a skill that uses CLAUDE_PLUGIN_ROOT, and apply then refreshes its copy",
			upstream: []map[string]string{
				{"plugins/ci/skills/foo/SKILL.md": "Read ${CLAUDE_PLUGIN_ROOT}/skills/foo/notes.md.\n", "plugins/ci/skills/foo/notes.md": "notes\n"},
				{"plugins/ci/skills/foo/SKILL.md": "Read ${CLAUDE_PLUGIN_ROOT}/skills/foo/notes.md first.\n", "plugins/ci/skills/foo/notes.md": "notes\n"},
			},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: plugins/ci/skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    plugins/ci/skills/foo: sha256:5e72fa29f8e201947f7b5548f523f466dcfbdf8f7d9bd52aa33b9ae55ac62d9d\n",
			},
			commands: [][]string{{"apply"}, {"update"}, {"plan"}, {"apply"}},
		},
		{
			name: "update of a named source moves a tag ref to the commit SHA at upstream HEAD",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n"},
				{"skills/foo/SKILL.md": "foo v2\n"},
			},
			tags: map[string]int{"v1": 0},
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: file://$REPO\n  ref: v1\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: file://$REPO\n  ref: v1\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"update", "file://$REPO"}, {"check"}},
		},
		{
			name: "update of a source already at upstream HEAD changes nothing",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n"},
			},
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"update"}},
		},
		{
			name: "update without a lock entry diffs from the old ref",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n"},
				{"skills/foo/SKILL.md": "foo v2\n"},
			},
			tags: map[string]int{"v1": 0},
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: file://$REPO\n  ref: v1\n  paths:\n  - path: skills/foo\n",
			},
			commands: [][]string{{"update"}, {"check"}},
		},
		{
			name: "update --lock-only creates the lock for a hand-written sources file and keeps the ref",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n"},
				{"skills/foo/SKILL.md": "foo v2\n"},
			},
			tags: map[string]int{"v1": 0},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: v1\n  paths:\n  - path: skills/foo\n",
			},
			commands: [][]string{{"apply"}, {"update", "--lock-only"}, {"check"}, {"apply"}},
		},
		{
			name: "update --lock-only of a named source refreshes its stale lock entry",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n", "skills/bar/SKILL.md": "bar\n"},
				{"skills/foo/SKILL.md": "foo v2\n", "skills/bar/SKILL.md": "bar\n"},
			},
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n  - path: skills/bar\n",
				"harnessy.lock":        "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"check"}, {"update", "--lock-only", "file://$REPO"}, {"check"}},
		},
		{
			name: "update of an unknown source fails and writes nothing",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n"},
				{"skills/foo/SKILL.md": "foo v2\n"},
			},
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"update", "file://$REPO/"}},
		},
		{
			name: "update fails and writes nothing to the config dir when upstream HEAD lost a declared path",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n", "skills/bar/SKILL.md": "bar\n"},
				{"skills/foo/SKILL.md": "foo v2\n"},
			},
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n  - path: skills/bar\n",
				"harnessy.lock":        "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n    skills/bar: sha256:fb8d0dc93147af691b798f66392f03f4632f9221e53711949fad85d8426673aa\n",
			},
			commands: [][]string{{"update"}},
		},
		{
			name: "update --lock-only refuses a tag moved away from the locked commit and writes nothing",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n"},
				{"skills/foo/SKILL.md": "foo v2\n"},
			},
			tags: map[string]int{"v1": 1},
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: file://$REPO\n  ref: v1\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: file://$REPO\n  ref: v1\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"update", "--lock-only"}},
		},
		{
			name: "update escapes control characters from upstream in the diff",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n"},
				{"skills/foo/SKILL.md": "foo\x1b[1A\x1b[2K\r\u009b\x9bhidden\n"},
			},
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"update"}},
		},
		{
			name: "update of a ref written as a YAML anchor fails and writes nothing",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n"},
				{"skills/foo/SKILL.md": "foo v2\n"},
			},
			config: map[string]string{
				"catalog/sources.yaml": "sources:\n- repo: file://$REPO\n  ref: &pin $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"update"}},
		},
		{
			name: "owned link changed since the last rollout stays a conflict after update",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n"},
				{"skills/foo/SKILL.md": "foo v2\n"},
			},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			home: map[string]string{
				".claude-test/skills/foo":                        "-> $HOME/elsewhere/foo",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "links": [{"path": "skills/foo", "target": "$HOME/.cache/harnessy/sources/$KEY/$COMMIT0/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"update"}, {"plan"}, {"apply"}},
		},
		{
			name: "symlink escaping the skill dir through another link fails update --lock-only and apply, and writes nothing",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/foo/s":        "-> .",
				"skills/foo/leak":     "-> s/s/s/s/s/s/s/../../../../../../../secret",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:5a88b972cc5c257d4392f0f0d24122464ec7606fe98710ee9b5667bebcd8276a\n",
			},
			home: map[string]string{
				"secret": "home secret\n",
			},
			commands: [][]string{{"update", "--lock-only"}, {"apply"}},
		},
		{
			name:     "update without sources reports none",
			upstream: []map[string]string{{"skills/foo/SKILL.md": "foo\n"}},
			config: map[string]string{
				"catalog/skills/bar/SKILL.md": "bar\n",
			},
			commands: [][]string{{"update"}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, nil)
			s.upstream(tt.upstream, tt.tags, nil)
			s.configure(tt.config)
			s.populate(tt.home)
			var out strings.Builder
			for _, args := range tt.commands {
				var expanded []string
				for _, arg := range args {
					expanded = append(expanded, s.expand(arg))
				}
				out.WriteString(s.run(expanded...))
			}
			out.WriteString("--- config\n")
			out.WriteString(s.treeOf(s.config))
			out.WriteString("--- home\n")
			out.WriteString(s.tree())
			assertGolden(t, out.String())
		})
	}
}
