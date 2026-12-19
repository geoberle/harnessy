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
// later commands run offline, and "reconfigure" writes the next entry of
// reconfigure into the config dir. The home may hold a second config dir.
func TestSources(t *testing.T) {
	for _, tt := range []struct {
		name string
		// upstream holds the files of each commit; tags maps a tag to a
		// commit index.
		upstream []map[string]string
		tags     map[string]int
		// executables are upstream files with the execute bits set.
		executables []string
		config      map[string]string
		home        map[string]string
		// reconfigure holds the config dir files each "reconfigure" writes,
		// in order; placeholders are expanded.
		reconfigure []map[string]string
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
			name: "plan with a cold cache lists source skills as pending fetch and fetches nothing",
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
			// Rollout records are per machine, and each config dir ignores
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
			commands: [][]string{{"apply"}, {"apply", "--config", "$HOME/other-config"}, {"rm-upstream"}, {"apply"}},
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
			name: "symlink inside the skill dir through another link is hashed by its target",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/foo/s":        "-> .",
				"skills/foo/ref.md":   "-> s/s/SKILL.md",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:608ec1d77a71c4df573dab305cd6c3e653f5df4046eb71e53bc30ea50516d0ee\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "dangling symlink whose target climbs out of the skill dir fails apply",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/foo/leak":     "-> missing/../../../secret",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "symlink with an absolute target fails apply",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/foo/hosts":    "-> /etc/hosts",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "symlink escaping the skill dir through another link in the cache fails check, plan and apply",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:5a88b972cc5c257d4392f0f0d24122464ec7606fe98710ee9b5667bebcd8276a\n",
			},
			home: map[string]string{
				"secret": "home secret\n",
				".cache/harnessy/sources/$KEY/$COMMIT0/skills/foo/SKILL.md": "foo\n",
				".cache/harnessy/sources/$KEY/$COMMIT0/skills/foo/s":        "-> .",
				".cache/harnessy/sources/$KEY/$COMMIT0/skills/foo/leak":     "-> s/s/s/s/s/s/s/../../../../../../../secret",
			},
			commands: [][]string{{"check"}, {"plan"}, {"apply"}},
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
		{
			name: "apply copies a skill that uses CLAUDE_PLUGIN_ROOT with the variable rewritten to its plugin root",
			upstream: []map[string]string{{
				"plugins/ci/.claude-plugin/plugin.json": "{\"name\": \"ci\"}\n",
				"plugins/ci/skills/analyze/SKILL.md":    "Take a snapshot with ${CLAUDE_PLUGIN_ROOT}/skills/snapshot/snap.sh, then run ${CLAUDE_PLUGIN_ROOT}/skills/analyze/run.sh.\n",
				"plugins/ci/skills/analyze/run.sh":      "#!/bin/sh\nexec \"${CLAUDE_PLUGIN_ROOT}/skills/snapshot/snap.sh\" \"$@\"\n",
				"plugins/ci/skills/analyze/logo.bin":    "\xff\xfe${CLAUDE_PLUGIN_ROOT}\n",
				"plugins/ci/skills/snapshot/SKILL.md":   "Run snap.sh.\n",
				"plugins/ci/skills/snapshot/snap.sh":    "#!/bin/sh\necho snapshot\n",
			}},
			executables: []string{"plugins/ci/skills/analyze/run.sh", "plugins/ci/skills/snapshot/snap.sh"},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [analyze, snapshot]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: plugins/ci/skills/analyze\n  - path: plugins/ci/skills/snapshot\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    plugins/ci/skills/analyze: sha256:ac2ae92c9be69abfe5dfc346cd8621bdd14e2d14eaa0d108e3e07c8e3610296c\n    plugins/ci/skills/snapshot: sha256:044ec1d9f0c78e4f491fc1f089581ed7f872347dcd3bc4a55bc482d3f5fc84b9\n",
			},
			commands: [][]string{{"apply"}, {"check"}, {"plan"}},
		},
		{
			name: "apply copies a rewritten skill into a codex harness",
			upstream: []map[string]string{{
				"plugins/ci/.claude-plugin/plugin.json": "{\"name\": \"ci\"}\n",
				"plugins/ci/skills/analyze/SKILL.md":    "Take a snapshot with ${CLAUDE_PLUGIN_ROOT}/skills/snapshot/snap.sh, then run ${CLAUDE_PLUGIN_ROOT}/skills/analyze/run.sh.\n",
				"plugins/ci/skills/analyze/run.sh":      "#!/bin/sh\nexec \"${CLAUDE_PLUGIN_ROOT}/skills/snapshot/snap.sh\" \"$@\"\n",
				"plugins/ci/skills/analyze/logo.bin":    "\xff\xfe${CLAUDE_PLUGIN_ROOT}\n",
				"plugins/ci/skills/snapshot/SKILL.md":   "Run snap.sh.\n",
				"plugins/ci/skills/snapshot/snap.sh":    "#!/bin/sh\necho snapshot\n",
			}},
			executables: []string{"plugins/ci/skills/analyze/run.sh", "plugins/ci/skills/snapshot/snap.sh"},
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\nskills: [analyze, snapshot]\n",
				"catalog/sources.yaml":      "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: plugins/ci/skills/analyze\n  - path: plugins/ci/skills/snapshot\n",
				"harnessy.lock":             "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    plugins/ci/skills/analyze: sha256:ac2ae92c9be69abfe5dfc346cd8621bdd14e2d14eaa0d108e3e07c8e3610296c\n    plugins/ci/skills/snapshot: sha256:044ec1d9f0c78e4f491fc1f089581ed7f872347dcd3bc4a55bc482d3f5fc84b9\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply copies a rewritten skill into an opencode harness",
			upstream: []map[string]string{{
				"plugins/ci/.claude-plugin/plugin.json": "{\"name\": \"ci\"}\n",
				"plugins/ci/skills/analyze/SKILL.md":    "Take a snapshot with ${CLAUDE_PLUGIN_ROOT}/skills/snapshot/snap.sh, then run ${CLAUDE_PLUGIN_ROOT}/skills/analyze/run.sh.\n",
				"plugins/ci/skills/analyze/run.sh":      "#!/bin/sh\nexec \"${CLAUDE_PLUGIN_ROOT}/skills/snapshot/snap.sh\" \"$@\"\n",
				"plugins/ci/skills/analyze/logo.bin":    "\xff\xfe${CLAUDE_PLUGIN_ROOT}\n",
				"plugins/ci/skills/snapshot/SKILL.md":   "Run snap.sh.\n",
				"plugins/ci/skills/snapshot/snap.sh":    "#!/bin/sh\necho snapshot\n",
			}},
			executables: []string{"plugins/ci/skills/analyze/run.sh", "plugins/ci/skills/snapshot/snap.sh"},
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\nskills: [analyze, snapshot]\n",
				"catalog/sources.yaml":         "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: plugins/ci/skills/analyze\n  - path: plugins/ci/skills/snapshot\n",
				"harnessy.lock":                "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    plugins/ci/skills/analyze: sha256:ac2ae92c9be69abfe5dfc346cd8621bdd14e2d14eaa0d108e3e07c8e3610296c\n    plugins/ci/skills/snapshot: sha256:044ec1d9f0c78e4f491fc1f089581ed7f872347dcd3bc4a55bc482d3f5fc84b9\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "check and plan with a cold cache leave the references to apply",
			upstream: []map[string]string{{
				"plugins/ci/.claude-plugin/plugin.json": "{\"name\": \"ci\"}\n",
				"plugins/ci/skills/analyze/SKILL.md":    "Take a snapshot with ${CLAUDE_PLUGIN_ROOT}/skills/snapshot/snap.sh, then run ${CLAUDE_PLUGIN_ROOT}/skills/analyze/run.sh.\n",
				"plugins/ci/skills/analyze/run.sh":      "#!/bin/sh\nexec \"${CLAUDE_PLUGIN_ROOT}/skills/snapshot/snap.sh\" \"$@\"\n",
				"plugins/ci/skills/analyze/logo.bin":    "\xff\xfe${CLAUDE_PLUGIN_ROOT}\n",
				"plugins/ci/skills/snapshot/SKILL.md":   "Run snap.sh.\n",
				"plugins/ci/skills/snapshot/snap.sh":    "#!/bin/sh\necho snapshot\n",
			}},
			executables: []string{"plugins/ci/skills/analyze/run.sh", "plugins/ci/skills/snapshot/snap.sh"},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [analyze, snapshot]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: plugins/ci/skills/analyze\n  - path: plugins/ci/skills/snapshot\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    plugins/ci/skills/analyze: sha256:ac2ae92c9be69abfe5dfc346cd8621bdd14e2d14eaa0d108e3e07c8e3610296c\n    plugins/ci/skills/snapshot: sha256:044ec1d9f0c78e4f491fc1f089581ed7f872347dcd3bc4a55bc482d3f5fc84b9\n",
			},
			commands: [][]string{{"check"}, {"plan"}},
		},
		{
			name: "reference to an undeclared sibling skill fails apply before anything is written and then check",
			upstream: []map[string]string{{
				"plugins/ci/.claude-plugin/plugin.json": "{\"name\": \"ci\"}\n",
				"plugins/ci/skills/analyze/SKILL.md":    "Take a snapshot with ${CLAUDE_PLUGIN_ROOT}/skills/snapshot/snap.sh, then run ${CLAUDE_PLUGIN_ROOT}/skills/analyze/run.sh.\n",
				"plugins/ci/skills/analyze/run.sh":      "#!/bin/sh\nexec \"${CLAUDE_PLUGIN_ROOT}/skills/snapshot/snap.sh\" \"$@\"\n",
				"plugins/ci/skills/analyze/logo.bin":    "\xff\xfe${CLAUDE_PLUGIN_ROOT}\n",
				"plugins/ci/skills/snapshot/SKILL.md":   "Run snap.sh.\n",
				"plugins/ci/skills/snapshot/snap.sh":    "#!/bin/sh\necho snapshot\n",
			}},
			executables: []string{"plugins/ci/skills/analyze/run.sh", "plugins/ci/skills/snapshot/snap.sh"},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [analyze]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: plugins/ci/skills/analyze\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    plugins/ci/skills/analyze: sha256:ac2ae92c9be69abfe5dfc346cd8621bdd14e2d14eaa0d108e3e07c8e3610296c\n",
			},
			commands: [][]string{{"apply"}, {"check"}},
		},
		{
			name: "reference outside the skills dir of the plugin fails apply",
			upstream: []map[string]string{{
				"plugins/ci/skills/foo/SKILL.md": "Run ${CLAUDE_PLUGIN_ROOT}/scripts/foo.sh.\n",
				"plugins/ci/scripts/foo.sh":      "#!/bin/sh\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: plugins/ci/skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    plugins/ci/skills/foo: sha256:7b096af3749d852629672c8fc1a2347237b637fd04a90791e413c43a7a055d61\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "skill outside a skills dir that uses CLAUDE_PLUGIN_ROOT fails apply",
			upstream: []map[string]string{{
				"tools/foo/SKILL.md": "Run ${CLAUDE_PLUGIN_ROOT}/skills/foo/run.sh.\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: tools/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    tools/foo: sha256:d54c048b88a02bbc6671ee59115e93e39620f931336802f9509b208bfedd3285\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "symlink in a skill that uses CLAUDE_PLUGIN_ROOT fails apply",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "Run ${CLAUDE_PLUGIN_ROOT}/skills/foo/run.sh.\n",
				"skills/foo/run.sh":   "-> SKILL.md",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:8cec6e853d083d59854fa22dcb704d7a125531a5e20d2dd7cc7371edb9c4a56d\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			// Reconfiguring pins the next commit, as an update of the lock
			// would.
			name: "new source commit refreshes the copies of a skill in the skills dir at the repo root",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "Run ${CLAUDE_PLUGIN_ROOT}/skills/foo/run.sh.\n", "skills/foo/run.sh": "#!/bin/sh\necho v1\n"},
				{"skills/foo/SKILL.md": "Run ${CLAUDE_PLUGIN_ROOT}/skills/foo/run.sh.\n", "skills/foo/run.sh": "#!/bin/sh\necho v2\n"},
			},
			executables: []string{"skills/foo/run.sh"},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:c926b6a36442cb3a90339e45c9044f59e37fa2b4823d41dfe22537a94753f22b\n",
			},
			reconfigure: []map[string]string{{
				"catalog/sources.yaml": "sources:\n- repo: file://$REPO\n  ref: $COMMIT1\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":        "sources:\n- repo: file://$REPO\n  ref: $COMMIT1\n  commit: $COMMIT1\n  paths:\n    skills/foo: sha256:a61c2405e6850ed007f5324684e03624a44ed22be8f3733e1594686d2d9b2731\n",
			}},
			commands: [][]string{{"apply"}, {"reconfigure"}, {"apply"}},
		},
		{
			name: "link becomes a copy once the skill uses CLAUDE_PLUGIN_ROOT and a link again once it no longer does",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n"},
				{"skills/foo/SKILL.md": "Read ${CLAUDE_PLUGIN_ROOT}/skills/foo/ref/notes.md.\n", "skills/foo/ref/notes.md": "notes\n"},
			},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			reconfigure: []map[string]string{
				{
					"catalog/sources.yaml": "sources:\n- repo: file://$REPO\n  ref: $COMMIT1\n  paths:\n  - path: skills/foo\n",
					"harnessy.lock":        "sources:\n- repo: file://$REPO\n  ref: $COMMIT1\n  commit: $COMMIT1\n  paths:\n    skills/foo: sha256:9660f5617ef8ca3fe87cdd20dde3053a9adec5dea2c51505431ab0917f946244\n",
				},
				{
					"catalog/sources.yaml": "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
					"harnessy.lock":        "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
				},
			},
			commands: [][]string{{"apply"}, {"reconfigure"}, {"apply"}, {"reconfigure"}, {"apply", "-v", "1"}},
		},
		{
			name: "dropping a rewritten skill removes its copy and dir",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "Read ${CLAUDE_PLUGIN_ROOT}/skills/foo/ref/notes.md.\n", "skills/foo/ref/notes.md": "notes\n"},
			},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:9660f5617ef8ca3fe87cdd20dde3053a9adec5dea2c51505431ab0917f946244\n",
			},
			reconfigure: []map[string]string{{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			}},
			commands: [][]string{{"apply"}, {"reconfigure"}, {"apply"}},
		},
		{
			name: "copy edited since the last rollout stops apply",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "Read ${CLAUDE_PLUGIN_ROOT}/skills/foo/ref/notes.md.\n", "skills/foo/ref/notes.md": "notes\n"},
			},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:9660f5617ef8ca3fe87cdd20dde3053a9adec5dea2c51505431ab0917f946244\n",
			},
			home: map[string]string{
				".claude-test/skills/foo/SKILL.md":               "edited\n",
				".claude-test/skills/foo/ref/notes.md":           "notes\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "copyDirs": ["skills/foo"], "files": [{"path": "skills/foo/SKILL.md", "hash": "sha256:0000000000000000000000000000000000000000000000000000000000000000"}, {"path": "skills/foo/ref/notes.md", "hash": "sha256:444e0fffbd825e9610ff5b199485707a0c895339ae80c15cc8a8aee41b106fda"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "reference that climbs out of a skill dir fails apply",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "Run ${CLAUDE_PLUGIN_ROOT}/skills/foo/../../scripts/foo.sh.\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:13eb9b8dc5aaa400a5ae66c73561b8d5d7af549453609f76434d791b4808029d\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			// An earlier apply removed the link and wrote one of the files,
			// then stopped before it stored the record.
			name: "interrupted switch from link to copy completes on the next apply",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "Read ${CLAUDE_PLUGIN_ROOT}/skills/foo/ref/notes.md.\n", "skills/foo/ref/notes.md": "notes\n"},
			},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:9660f5617ef8ca3fe87cdd20dde3053a9adec5dea2c51505431ab0917f946244\n",
			},
			home: map[string]string{
				".claude-test/skills/foo/ref/notes.md":           "notes\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "links": [{"path": "skills/foo", "target": "$HOME/.cache/harnessy/sources/$KEY/old/skills/foo"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			// An earlier apply removed the copy and created the link, then
			// stopped before it stored the record.
			name: "interrupted switch from copy to link completes on the next apply without touching the cache",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n"},
			},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			home: map[string]string{
				".claude-test/skills/foo":                        "-> $HOME/.cache/harnessy/sources/$KEY/$COMMIT0/skills/foo",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "copyDirs": ["skills/foo"], "files": [{"path": "skills/foo/SKILL.md", "hash": "sha256:b5bb9d8014a0f9b1d61e21e796d78dccdf1352f23cd32812f4850b878ae4944c"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "copy dir holding a file Harnessy doesn't own stops the switch back to a link",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "foo\n"},
			},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			home: map[string]string{
				".claude-test/skills/foo/SKILL.md":               "foo\n",
				".claude-test/skills/foo/mine.md":                "mine\n",
				".local/state/harnessy/records/claude-test.json": `{"dir": "$HOME/.claude-test", "copyDirs": ["skills/foo"], "files": [{"path": "skills/foo/SKILL.md", "hash": "sha256:b5bb9d8014a0f9b1d61e21e796d78dccdf1352f23cd32812f4850b878ae4944c"}]}` + "\n",
			},
			commands: [][]string{{"apply"}},
		},
		{
			name: "copy is not written through a symlinked skill dir Harnessy doesn't own",
			upstream: []map[string]string{
				{"skills/foo/SKILL.md": "Read ${CLAUDE_PLUGIN_ROOT}/skills/foo/ref/notes.md.\n", "skills/foo/ref/notes.md": "notes\n"},
			},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:9660f5617ef8ca3fe87cdd20dde3053a9adec5dea2c51505431ab0917f946244\n",
			},
			home: map[string]string{
				".claude-test/skills/foo": "-> $HOME/elsewhere",
				"elsewhere/other.md":      "other\n",
			},
			commands: [][]string{{"apply"}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, nil)
			s.upstream(tt.upstream, tt.tags, tt.executables)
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
			out.WriteString("--- home\n")
			out.WriteString(s.tree())
			assertGolden(t, out.String())
		})
	}
}
