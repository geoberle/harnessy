package cmd_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// TestStateDirLock runs commands in a sandbox whose state dir another apply
// may hold locked, the way a run for a second config dir would. The golden
// shows the command output and the home tree: an apply that finds the
// lock held writes nothing, and one that ran, failed or not, leaves the
// lock free for the next.
func TestStateDirLock(t *testing.T) {
	for _, tt := range []struct {
		name   string
		config map[string]string
		home   map[string]string
		// held locks the state dir before the commands run, and keeps it
		// locked until they are done.
		held     bool
		commands [][]string
	}{
		{
			name: "apply fails fast while another apply holds the lock and writes nothing",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\nt3: {}\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/kept":          "kept\n",
				".t3/userdata/settings.json": `{"providerInstances":{"other":{"driver":"codex"}}}` + "\n",
			},
			held:     true,
			commands: [][]string{{"apply"}},
		},
		{
			name: "transfer fails fast while another apply holds the lock and writes nothing",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$HOME/real-config", "dir": "$HOME/.claude-test"}` + "\n",
			},
			held:     true,
			commands: [][]string{{"transfer", "claude-test"}},
		},
		{
			name:   "forget fails fast while another apply holds the lock and writes nothing",
			config: map[string]string{},
			home: map[string]string{
				".local/state/harnessy/records/claude-test.json": `{"configDir": "$HOME/real-config", "dir": "$HOME/.claude-test"}` + "\n",
			},
			held:     true,
			commands: [][]string{{"forget", "claude-test"}},
		},
		{
			name: "plan, check and update run while another apply holds the lock",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			held:     true,
			commands: [][]string{{"plan"}, {"check"}, {"update"}},
		},
		{
			name: "apply releases the lock after it rolls out",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			commands: [][]string{{"apply"}, {"apply"}},
		},
		{
			name: "apply releases the lock when it fails",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home: map[string]string{
				".claude-test/skills/foo/SKILL.md": "hand-made\n",
			},
			commands: [][]string{{"apply"}, {"apply"}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, tt.config)
			s.populate(tt.home)
			if tt.held {
				dir := filepath.Join(s.home, ".local", "state", "harnessy")
				if err := os.MkdirAll(dir, 0755); err != nil {
					t.Fatal(err)
				}
				lock, err := os.Open(dir)
				if err != nil {
					t.Fatal(err)
				}
				defer lock.Close()
				if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB); err != nil {
					t.Fatal(err)
				}
			}
			var out strings.Builder
			for _, args := range tt.commands {
				out.WriteString(s.run(args...))
			}
			out.WriteString("--- home\n")
			out.WriteString(s.tree())
			assertGolden(t, out.String())
		})
	}
}
