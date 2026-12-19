package cmd_test

import (
	"strings"
	"testing"
)

func TestPlanClaims(t *testing.T) {
	s := newSandbox(t, map[string]string{
		"harnesses/codex.yaml":    "runtime: codex\ndir: ~/.codex\nagents: [david, steve]\nt3:\n  favorites: [gpt-6.1-sol, gpt-6.3-astra]\n  hiddenModels: [gpt-6-astra]\n",
		"catalog/agents/david.md": "---\nname: david\ndescription: Review\ntools: Read\n---\nReview.\n",
		"catalog/agents/steve.md": "---\nname: steve\ndescription: Review\ntools: Read\n---\nReview.\n",
	})
	s.populate(map[string]string{".t3/userdata/settings.json": `{"providerInstances":{"codex":{"driver":"codex"}},"favorites":[{"provider":"codex","model":"gpt-6.1-sol"},{"provider":"codex","model":"gpt-6.3-astra"}],"providerModelPreferences":{"codex":{"hiddenModels":["gpt-6-astra"]}}}`})
	out := s.run("plan") + s.run("apply") + s.run("plan")
	if strings.Count(out, "= driver") != 2 || strings.Contains(out, "\x1b") {
		t.Fatal(out)
	}
	assertGolden(t, out)
}

func TestPlanModelChanges(t *testing.T) {
	s := newSandbox(t, map[string]string{"harnesses/claude-personal.yaml": `runtime: claude
dir: ~/.claude-personal
t3:
  id: claudeAgent_claude_personal
  displayName: Claude Personal
  favorites: [claude-opus-4-6, keep]
  hiddenModels: [claude-sonnet-4-6]
  customModels: [first, second]
`})
	if out := s.run("apply"); strings.Contains(out, "error:") {
		t.Fatal(out)
	}
	s.configure(map[string]string{"harnesses/claude-personal.yaml": `runtime: claude
dir: ~/.claude-personal
t3:
  id: claudeAgent_claude_personal
  displayName: Claude-Personal
  favorites: [keep, claude-fable-5-2]
  hiddenModels: [claude-haiku-4-5]
  customModels: [second, first]
`})
	out := s.run("plan") + s.run("apply") + s.run("plan")
	s.configure(map[string]string{"harnesses/claude-personal.yaml": "runtime: claude\ndir: ~/.claude-personal\nt3: {id: claudeAgent_claude_personal}\n"})
	out += s.run("plan") + s.run("apply")
	if !strings.Contains(out, "- claude-sonnet-4-6") || !strings.Contains(out, "first, second → second, first") || strings.Contains(out, "keep,") {
		t.Fatal(out)
	}
	assertGolden(t, out)
}

func TestPlanRedaction(t *testing.T) {
	s := newSandbox(t, map[string]string{
		"catalog/mcp.yaml": "local: {type: stdio, command: sentinel-mcp}\n",
		"harnesses/work.yaml": `runtime: claude
dir: ~/.work
mcp: [local]
settings:
  env: {FOO: sentinel-new}
  token: sentinel-token
  hooks: [{env: {ANY: sentinel-nested}}]
  permissions: {allow: [Read]}
  model: opus
t3: {displayName: Work, hiddenModels: [small]}
`})
	s.populate(map[string]string{".work/settings.json": `{"token":"sentinel-token"}`})
	out := s.run("plan") + s.run("apply")
	s.populate(map[string]string{
		".work/settings.json":        `{"env":{"FOO":"sentinel-old"},"permissions":{"allow":[{"env":{"ANY":"sentinel-list"}}]},"model":"sonnet"}`,
		".t3/userdata/settings.json": `{"providerInstances":{"work":{"displayName":{"value":"sentinel-display"}}},"providerModelPreferences":{"work":{"hiddenModels":[{"token":"sentinel-model"}]}}}`,
	})
	out += s.run("plan") + s.run("apply")
	s.configure(map[string]string{"harnesses/work.yaml": `runtime: claude
dir: ~/.work
settings: {env: null, token: null, hooks: null}
`})
	out += s.run("plan") + s.run("apply")
	if strings.Contains(out, "sentinel") || strings.Contains(out, "error:") || !strings.Contains(out, `"sonnet" → "opus"`) {
		t.Fatal(out)
	}
	assertGolden(t, out)
}
