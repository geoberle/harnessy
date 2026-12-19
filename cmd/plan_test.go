package cmd_test

import (
	"strings"
	"testing"
)

func TestPlanDiff(t *testing.T) {
	type rollout struct {
		config, home map[string]string
	}
	for _, tt := range []struct {
		name     string
		rollouts []rollout
	}{
		{
			name: "claims and grouped warnings",
			rollouts: []rollout{{
				config: map[string]string{
					"harnesses/codex.yaml":    "runtime: codex\ndir: ~/.codex\nagents: [david, steve]\nt3:\n  favorites: [gpt-6.1-sol, gpt-6.3-astra]\n  hiddenModels: [gpt-6-astra]\n",
					"catalog/agents/david.md": "---\nname: david\ndescription: Review\ntools: Read\n---\nReview.\n",
					"catalog/agents/steve.md": "---\nname: steve\ndescription: Review\ntools: Read\n---\nReview.\n",
				},
				home: map[string]string{".t3/userdata/settings.json": `{"providerInstances":{"codex":{"driver":"codex"}},"favorites":[{"provider":"codex","model":"gpt-6.1-sol"},{"provider":"codex","model":"gpt-6.3-astra"}],"providerModelPreferences":{"codex":{"hiddenModels":["gpt-6-astra"]}}}`},
			}},
		},
		{
			name: "t3 enabled claim update and removal",
			rollouts: []rollout{
				{
					config: map[string]string{"harnesses/work.yaml": "runtime: claude\ndir: ~/.work\nt3: {enabled: true}\n"},
					home:   map[string]string{".t3/userdata/settings.json": `{"providerInstances":{"work":{"enabled":true}}}`},
				},
				{config: map[string]string{"harnesses/work.yaml": "runtime: claude\ndir: ~/.work\nt3: {enabled: false}\n"}},
				{config: map[string]string{"harnesses/work.yaml": "runtime: claude\ndir: ~/.work\nt3: {}\n"}},
			},
		},
		{
			name: "model membership and order",
			rollouts: []rollout{
				{config: map[string]string{"harnesses/claude-personal.yaml": `runtime: claude
dir: ~/.claude-personal
t3:
  id: claudeAgent_claude_personal
  displayName: Claude Personal
  favorites: [claude-opus-4-6, keep]
  hiddenModels: [a, b, claude-sonnet-4-6]
  customModels: [first, second]
`}},
				{config: map[string]string{"harnesses/claude-personal.yaml": `runtime: claude
dir: ~/.claude-personal
t3:
  id: claudeAgent_claude_personal
  displayName: Claude-Personal
  favorites: [keep, claude-fable-5-2]
  hiddenModels: [b, a, claude-haiku-4-5]
  customModels: [second, first]
`}},
				{config: map[string]string{"harnesses/claude-personal.yaml": "runtime: claude\ndir: ~/.claude-personal\nt3: {id: claudeAgent_claude_personal}\n"}},
			},
		},
		{
			name: "drifted favorites and model names with commas",
			rollouts: []rollout{
				{config: map[string]string{"harnesses/work.yaml": "runtime: codex\ndir: ~/.work\nt3: {favorites: ['a, b', c], customModels: ['a, b']}\n"}},
				{home: map[string]string{".t3/userdata/settings.json": `{"favorites":[{"provider":"work","model":"a, b","extra":"sentinel-first"},{"provider":"work","model":"c","extra":"sentinel-second"}]}`}},
			},
		},
		{
			name: "redaction on claim drift and removal",
			rollouts: []rollout{
				{
					config: map[string]string{
						"catalog/mcp.yaml": "local: {type: stdio, command: sentinel-mcp}\n",
						"harnesses/work.yaml": `runtime: claude
dir: ~/.work
mcp: [local]
settings:
  env: {FOO: sentinel-new}
  token: sentinel-token
  "permissions.allow": [sentinel-dotted]
  hooks: [{env: {ANY: sentinel-nested}}]
  permissions: {allow: [Read], deny: [Write, "Bash(KEY=sentinel-new tool)"]}
  model: opus
t3: {displayName: Work, hiddenModels: [small]}
`},
					home: map[string]string{".work/settings.json": `{"token":"sentinel-token"}`},
				},
				{home: map[string]string{
					".work/settings.json":        `{"env":{"FOO":"sentinel-old"},"permissions":{"allow":[{"env":{"ANY":"sentinel-list"}}],"deny":["Read","Bash(KEY=sentinel-drift tool)"]},"model":"sonnet"}`,
					".t3/userdata/settings.json": `{"providerInstances":{"work":{"displayName":{"value":"sentinel-display"}}},"providerModelPreferences":{"work":{"hiddenModels":[{"token":"sentinel-model"}]}}}`,
				}},
				{config: map[string]string{"harnesses/work.yaml": "runtime: claude\ndir: ~/.work\nsettings: {env: null, token: null, hooks: null, permissions: {deny: null}}\n"}},
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, nil)
			var out strings.Builder
			for _, r := range tt.rollouts {
				s.configure(r.config)
				s.populate(r.home)
				out.WriteString(s.run("plan"))
				out.WriteString(s.run("apply"))
			}
			out.WriteString(s.run("plan"))
			got := out.String()
			if strings.Contains(got, "sentinel") || strings.Contains(got, "\x1b") || strings.Contains(got, "error:") {
				t.Fatal(got)
			}
			assertGolden(t, got)
		})
	}
}
