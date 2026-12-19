package cmd_test

import (
	"bytes"
	"context"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geoberle/harnessy/cmd"
)

var update = flag.Bool("update", false, "regenerate golden fixtures")

// sandbox runs the harnessy CLI in-process against throwaway dirs: a temp
// home (harness dirs, state and cache live below it), a temp config dir
// whose files may refer to both as $HOME and $CONFIG, and injected stdin,
// stdout and stderr. HOME and HARNESSY_CONFIG point at them, so nothing
// reaches the real user dirs.
type sandbox struct {
	t      *testing.T
	home   string
	config string
	// stdin is what each command reads; empty stands for a non-interactive
	// run.
	stdin string
	// stdinFile delivers stdin through a regular file, as a redirect from a
	// file or a pipe from automation would, instead of an in-memory reader.
	stdinFile bool
}

func newSandbox(t *testing.T, config map[string]string) *sandbox {
	t.Helper()
	s := &sandbox{t: t, home: t.TempDir(), config: t.TempDir()}
	t.Setenv("HOME", s.home)
	t.Setenv("HARNESSY_CONFIG", s.config)
	expand := strings.NewReplacer("$HOME", s.home, "$CONFIG", s.config)
	for path, content := range config {
		s.write(filepath.Join(s.config, path), expand.Replace(content))
	}
	return s
}

func (s *sandbox) write(path, content string) {
	s.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		s.t.Fatal(err)
	}
}

// populate creates files and links (values starting with "-> ") below the
// home dir, expanding $HOME and $CONFIG.
func (s *sandbox) populate(entries map[string]string) {
	s.t.Helper()
	expand := strings.NewReplacer("$HOME", s.home, "$CONFIG", s.config)
	for path, content := range entries {
		path = filepath.Join(s.home, path)
		content = expand.Replace(content)
		target, ok := strings.CutPrefix(content, "-> ")
		if !ok {
			s.write(path, content)
			continue
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			s.t.Fatal(err)
		}
		if err := os.Symlink(target, path); err != nil {
			s.t.Fatal(err)
		}
	}
}

// run executes one harnessy command and returns its stdout, stderr and
// error, with sandbox paths replaced by $HOME and $CONFIG.
func (s *sandbox) run(args ...string) string {
	s.t.Helper()
	command := cmd.NewCommand()
	var out bytes.Buffer
	command.SetArgs(args)
	command.SetIn(strings.NewReader(s.stdin))
	if s.stdinFile {
		path := filepath.Join(s.t.TempDir(), "stdin")
		if err := os.WriteFile(path, []byte(s.stdin), 0644); err != nil {
			s.t.Fatal(err)
		}
		file, err := os.Open(path)
		if err != nil {
			s.t.Fatal(err)
		}
		defer file.Close()
		command.SetIn(file)
	}
	command.SetOut(&out)
	command.SetErr(&out)
	if err := command.ExecuteContext(context.Background()); err != nil {
		fmt.Fprintf(&out, "error: %v\n", err)
	}
	prompt := "$ harnessy " + strings.Join(args, " ")
	switch {
	case s.stdinFile:
		prompt += fmt.Sprintf(" < file(%q)", s.stdin)
	case len(s.stdin) > 0:
		prompt += fmt.Sprintf(" <<< %q", s.stdin)
	}
	return s.normalize(fmt.Sprintf("%s\n%s", prompt, out.String()))
}

func (s *sandbox) normalize(text string) string {
	return strings.NewReplacer(s.config, "$CONFIG", s.home, "$HOME").Replace(text)
}

// tree lists every entry below the home dir: dirs and files with their
// mode, symlinks with their target, and the content of each file.
func (s *sandbox) tree() string {
	s.t.Helper()
	var out strings.Builder
	err := filepath.WalkDir(s.home, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == s.home {
			return err
		}
		rel, err := filepath.Rel(s.home, path)
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(&out, "%s -> %s\n", rel, target)
		case entry.IsDir():
			fmt.Fprintf(&out, "%s/ %04o\n", rel, info.Mode().Perm())
		default:
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(&out, "%s %04o\n", rel, info.Mode().Perm())
			for _, line := range strings.SplitAfter(strings.TrimSuffix(string(content), "\n"), "\n") {
				fmt.Fprintf(&out, "  | %s", strings.TrimSuffix(line, "\n")+"\n")
			}
		}
		return nil
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return s.normalize(out.String())
}

// snapshot records every entry below root byte for byte, with its mode,
// mtime and symlink target, to prove a command touched nothing.
func (s *sandbox) snapshot(root string) map[string]string {
	s.t.Helper()
	entries := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		state := fmt.Sprintf("%v %d", info.Mode(), info.ModTime().UnixNano())
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			state += " -> " + target
		case !entry.IsDir():
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			state += " " + string(content)
		}
		entries[path] = state
		return nil
	})
	if err != nil {
		s.t.Fatal(err)
	}
	return entries
}

// assertGolden compares got with testdata/<test name>.golden; -update
// rewrites the fixture.
func assertGolden(t *testing.T, got string) {
	t.Helper()
	path := filepath.Join("testdata", t.Name()+".golden")
	if *update {
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if got != string(want) {
		t.Fatalf("output differs from %s (run with -update to accept)\n--- want\n%s\n--- got\n%s", path, want, got)
	}
}
