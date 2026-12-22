package cmd_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/google/go-cmp/cmp"
	"github.com/pelletier/go-toml/v2"
)

// TestMCPCommandsRun applies a harness and runs what its native MCP
// entries make the runtime run: the header helper of an http server and
// the command of a stdio server, in the dir the entry names.
func TestMCPCommandsRun(t *testing.T) {
	const catalog = "secured:\n  type: http\n  url: https://secure.example.com/mcp\n  bearerTokenFile: ~/token\n  headers:\n    X-Quote: 'say \"hi\" \\ 100%s'\n    X-Api-Key: {fromFile: ~/key}\n    X-100%s: literal\n    X-It's: \"it's\"\nlocal:\n  type: stdio\n  command: /bin/sh\n  args: [-c, 'pwd -P && printf %s \"$API_KEY\"']\n  cwd: ~/it's dir\n  env:\n    API_KEY: {fromFile: ~/key}\n"
	for _, tt := range []struct {
		name    string
		harness string
		file    string
		servers func(doc map[string]any) map[string]any
		helper  string
	}{
		{
			name:    "claude",
			harness: "runtime: claude\ndir: ~/.claude-test\nmcp: [secured, local]\n",
			file:    ".claude-test/.claude.json",
			servers: func(doc map[string]any) map[string]any { return doc["mcpServers"].(map[string]any) },
			helper:  "headersHelper",
		},
		{
			name:    "codex",
			harness: "runtime: codex\ndir: ~/.codex-test\nmcp: [secured, local]\n",
			file:    ".codex-test/config.toml",
			servers: func(doc map[string]any) map[string]any { return doc["mcp_servers"].(map[string]any) },
			helper:  "http_headers_helper",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, map[string]string{"harnesses/test.yaml": tt.harness, "catalog/mcp.yaml": catalog})
			s.populate(map[string]string{"token": "sk-token\n", "key": "sk-key", "it's dir/.keep": ""})
			for _, name := range []string{"token", "key"} {
				if err := os.Chmod(filepath.Join(s.home, name), 0600); err != nil {
					t.Fatal(err)
				}
			}
			s.run("apply")
			data, err := os.ReadFile(filepath.Join(s.home, tt.file))
			if err != nil {
				t.Fatal(err)
			}
			doc := map[string]any{}
			if filepath.Ext(tt.file) == ".toml" {
				err = toml.Unmarshal(data, &doc)
			} else {
				err = json.Unmarshal(data, &doc)
			}
			if err != nil {
				t.Fatal(err)
			}
			servers := tt.servers(doc)

			out, err := exec.Command("/bin/sh", "-c", servers["secured"].(map[string]any)[tt.helper].(string)).Output()
			if err != nil {
				t.Fatal(err)
			}
			var headers map[string]string
			if err := json.Unmarshal(out, &headers); err != nil {
				t.Fatalf("helper output %q: %v", out, err)
			}
			want := map[string]string{"Authorization": "Bearer sk-token", "X-Api-Key": "sk-key", "X-Quote": `say "hi" \ 100%s`, "X-100%s": "literal", "X-It's": "it's"}
			if diff := cmp.Diff(want, headers); len(diff) > 0 {
				t.Errorf("helper headers (-want +got):\n%s", diff)
			}

			local := servers["local"].(map[string]any)
			command := exec.Command(local["command"].(string))
			for _, arg := range local["args"].([]any) {
				command.Args = append(command.Args, arg.(string))
			}
			command.Env = []string{"PATH=/usr/bin:/bin"}
			if cwd, ok := local["cwd"].(string); ok {
				command.Dir = cwd
			}
			out, err = command.Output()
			if err != nil {
				t.Fatal(err)
			}
			dir, err := filepath.EvalSymlinks(filepath.Join(s.home, "it's dir"))
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(dir+"\nsk-key", string(out)); len(diff) > 0 {
				t.Errorf("stdio output (-want +got):\n%s", diff)
			}
		})
	}
}
