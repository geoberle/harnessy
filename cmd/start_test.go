package cmd_test

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStart(t *testing.T) {
	// start replaces the process, so run the CLI outside the test process.
	binary := filepath.Join(t.TempDir(), "harnessy")
	if out, err := exec.Command("go", "build", "-o", binary, "..").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	for _, tt := range []struct {
		runtime string
		vars    string
	}{
		{"claude", "$CLAUDE_CONFIG_DIR"},
		{"codex", "$CODEX_HOME"},
		{"opencode", "$XDG_CONFIG_HOME $XDG_DATA_HOME $XDG_STATE_HOME $XDG_CACHE_HOME $OPENCODE_DISABLE_CLAUDE_CODE"},
	} {
		t.Run(tt.runtime, func(t *testing.T) {
			s := newSandbox(t, map[string]string{
				"harnesses/other.yaml": "runtime: claude\ndir: ~/other\n",
				"harnesses/work.yaml":  "runtime: " + tt.runtime + "\ndir: ~/work dir\n",
			})
			s.populate(map[string]string{"work dir/existing": "untouched", "project/file": "project"})
			bin := t.TempDir()
			t.Setenv("PATH", bin)
			for _, key := range strings.Fields(tt.vars) {
				t.Setenv(strings.TrimPrefix(key, "$"), "inherited")
			}
			stub := `#!/bin/sh
read -r input
echo "$$ $input $#" >&2
pwd
echo "` + tt.vars + `"
exit 37
`
			if err := os.WriteFile(filepath.Join(bin, tt.runtime), []byte(stub), 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HARNESSY_CONFIG", filepath.Join(s.home, "unused"))
			command := exec.Command(binary, "start", "work", "--config", s.config)
			command.Dir = filepath.Join(s.home, "project")
			command.Stdin = strings.NewReader("hello\n")
			var stderr bytes.Buffer
			command.Stderr = &stderr
			before := s.snapshot(s.home)
			out, err := command.Output()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 37 {
				t.Fatalf("want exit 37, got %v: %s", err, stderr.String())
			}
			if stderr.String() != fmt.Sprintf("%d hello 0\n", command.Process.Pid) {
				t.Fatalf("unexpected PID, input or argument count: %q", stderr.String())
			}
			assertGolden(t, s.normalize(string(out)))
			if !maps.Equal(before, s.snapshot(s.home)) {
				t.Fatal("start changed the home dir")
			}
		})
	}
}

// TestStartUsesBin runs start outside the test process, for a harness whose
// bin names an executable stub: start runs that exact binary, with an empty
// PATH, and never installs.
func TestStartUsesBin(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "harnessy")
	if out, err := exec.Command("go", "build", "-o", binary, "..").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	s := newSandbox(t, map[string]string{
		"harnesses/work.yaml": "runtime: claude\ndir: ~/work\nbin: ~/my-claude\n",
	})
	s.populate(map[string]string{"work/existing": "untouched", "my-claude": "#!/bin/sh\necho bin-used\nexit 37\n"})
	if err := os.Chmod(filepath.Join(s.home, "my-claude"), 0755); err != nil {
		t.Fatal(err)
	}
	// An empty PATH proves start runs the declared bin, not a runtime from
	// PATH.
	t.Setenv("PATH", t.TempDir())
	command := exec.Command(binary, "start", "work", "--config", s.config)
	command.Dir = s.home
	out, err := command.Output()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 37 {
		t.Fatalf("want exit 37, got %v: %s", err, out)
	}
	if got := string(out); got != "bin-used\n" {
		t.Fatalf("want the declared bin's output, got %q", got)
	}
}

func TestStartErrors(t *testing.T) {
	for _, tt := range []struct {
		name string
		args []string
	}{
		{"missing name", nil},
		{"extra name", []string{"work", "other"}},
		{"unknown name", []string{"unknown"}},
		{"missing dir", []string{"missing"}},
		{"regular file", []string{"file"}},
		{"missing executable", []string{"work"}},
		{"missing declared bin", []string{"bin"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, map[string]string{
				"harnesses/work.yaml":    "runtime: codex\ndir: ~/work\n",
				"harnesses/missing.yaml": "runtime: claude\ndir: ~/missing\n",
				"harnesses/file.yaml":    "runtime: opencode\ndir: ~/file\n",
				"harnesses/bin.yaml":     "runtime: claude\ndir: ~/bin\nbin: ~/nope-claude\n",
			})
			t.Setenv("PATH", t.TempDir())
			s.populate(map[string]string{"work/existing": "", "file": "", "bin/existing": ""})
			before := s.snapshot(s.home)
			assertGolden(t, s.run(append([]string{"start"}, tt.args...)...))
			if !maps.Equal(before, s.snapshot(s.home)) {
				t.Fatal("start changed the home dir")
			}
		})
	}
}
