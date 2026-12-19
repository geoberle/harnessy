package cmd_test

import (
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
			name: "bundle with agents is rejected until agents are supported",
			config: map[string]string{
				"catalog/bundles.yaml": "base:\n  agents: [david]\n",
			},
		},
		{
			name: "bundle with mcp servers is rejected until mcp servers are supported",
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
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, tt.config)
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
