package cmd_test

import (
	"os"
	"strings"
	"testing"
)

// TestSources rolls out skills from a source: an upstream git repo created
// in the test and fetched over file://. Each case compares the command
// output plus the resulting home tree, cache included, with a golden
// fixture. The pseudo-command "rm-upstream" deletes the upstream repo, so
// later commands run offline. The home may hold a second config dir.
func TestSources(t *testing.T) {
	for _, tt := range []struct {
		name string
		// upstream holds the files of each commit; tags maps a tag to a
		// commit index.
		upstream []map[string]string
		tags     map[string]int
		config   map[string]string
		home     map[string]string
		// env overrides environment variables; placeholders are expanded.
		env      map[string]string
		commands [][]string
	}{
		{
			name: "apply fetches only the declared paths and links source skills from the cache",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md":   "foo\n",
				"skills/bar/SKILL.md":   "bar\n",
				"skills/other/SKILL.md": "other\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo, baz]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n  - path: skills/bar\n    as: baz\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n    skills/bar: sha256:fb8d0dc93147af691b798f66392f03f4632f9221e53711949fad85d8426673aa\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "plan lists source skill links and fetches nothing",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/bar/SKILL.md": "bar\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"plan"}},
		},
		{
			name: "apply links source skills into a codex harness",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/bar/SKILL.md": "bar\n",
			}},
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nskills: [foo]\n",
				"catalog/sources.yaml":      "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":             "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply links source skills into an opencode harness",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/bar/SKILL.md": "bar\n",
			}},
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nskills: [foo]\n",
				"catalog/sources.yaml":         "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":                "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "tag ref fetches the commit the lock pins",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n"},
				{"skills/foo/SKILL.md": "foo v2\n"},
			},
			tags: map[string]int{"v1": 0},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: v1\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: v1\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"apply", "-v", "1"}},
		},
		{
			name: "warm cache rolls out offline and re-running apply plans no changes",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/bar/SKILL.md": "bar\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"apply"}, {"rm-upstream"}, {"apply"}, {"plan"}},
		},
		{
			name: "content that differs from the lock fails apply before anything is written",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/bar/SKILL.md": "bar\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:fb8d0dc93147af691b798f66392f03f4632f9221e53711949fad85d8426673aa\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "tampered warm cache fails apply",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/bar/SKILL.md": "bar\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			home: map[string]string{
				".cache/harnessy/sources/$KEY/$COMMIT0/skills/foo/SKILL.md": "tampered\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "tag moved away from the locked commit fails apply",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n"},
				{"skills/foo/SKILL.md": "foo v2\n"},
			},
			tags: map[string]int{"v1": 1},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: v1\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: v1\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "path missing at the locked commit fails apply",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/bar/SKILL.md": "bar\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [missing]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/missing\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/missing: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "source skills are bundle members",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/bar/SKILL.md": "bar\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nbundles: [upstream]\n",
				"catalog/bundles.yaml":       "upstream:\n  skills: [foo, bar]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n  - path: skills/bar\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n    skills/bar: sha256:fb8d0dc93147af691b798f66392f03f4632f9221e53711949fad85d8426673aa\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			// Rollout records are per machine, so each config dir tears down
			// the other's harness; the offline apply that follows only works
			// if the checkout kept foo when it was fetched again for bar.
			name: "two config dirs pinning the same commit share its checkout",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/bar/SKILL.md": "bar\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			home: map[string]string{
				"other-config/harnesses/claude-other.yaml": "runtime: claude\ndir: ~/.claude-other\nskills: [bar]\n",
				"other-config/catalog/sources.yaml":        "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/bar\n",
				"other-config/harnessy.lock":               "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/bar: sha256:fb8d0dc93147af691b798f66392f03f4632f9221e53711949fad85d8426673aa\n",
			},
			commands: [][]string{{"apply"}, {"apply", "--config", "$HOME/other-config", "--allow-teardown"}, {"rm-upstream"}, {"apply", "--allow-teardown"}},
		},
		{
			name: "symlink inside the skill dir is hashed by its target",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/foo/ref.md":   "-> SKILL.md",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:2cfef1190f259c4a8977fdce04a6d8dcd7738e0349da48df6d9b3dbdc0651415\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "symlink pointing outside the skill dir fails apply",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/foo/leak.md":  "-> ../../secret.md",
				"secret.md":           "secret\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "GIT_DIR in the environment does not redirect the fetch",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/bar/SKILL.md": "bar\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			env: map[string]string{
				"GIT_DIR": "$REPO/.git",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "dropping a source skill reference removes its link and keeps the cache",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/bar/SKILL.md": "bar\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n  - path: skills/bar\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n    skills/bar: sha256:fb8d0dc93147af691b798f66392f03f4632f9221e53711949fad85d8426673aa\n",
			},
			home: map[string]string{
				".claude-test/skills/foo":                        "-> $HOME/.cache/harnessy/sources/$KEY/$COMMIT0/skills/foo",
				".claude-test/skills/bar":                        "-> $HOME/.cache/harnessy/sources/$KEY/$COMMIT0/skills/bar",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "links": [{"path": "skills/bar", "target": "$HOME/.cache/harnessy/sources/$KEY/$COMMIT0/skills/bar"}, {"path": "skills/foo", "target": "$HOME/.cache/harnessy/sources/$KEY/$COMMIT0/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"apply"}, {"plan"}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, nil)
			s.upstream(tt.upstream, tt.tags)
			s.configure(tt.config)
			s.populate(tt.home)
			for key, value := range tt.env {
				t.Setenv(key, s.expand(value))
			}
			var out strings.Builder
			for _, args := range tt.commands {
				if len(args) == 1 && args[0] == "rm-upstream" {
					if err := os.RemoveAll(s.repo); err != nil {
						t.Fatal(err)
					}
					out.WriteString("$ rm-upstream\n")
					continue
				}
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
