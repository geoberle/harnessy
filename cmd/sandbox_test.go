package cmd_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/geoberle/harnessy/cmd"
)

var update = flag.Bool("update", false, "regenerate golden fixtures")

// sandbox runs the harnessy CLI in-process against throwaway dirs: a temp
// home (harness dirs, state and cache live below it), a temp config dir
// whose files may refer to both as $HOME and $CONFIG, and injected stdout
// and stderr. HOME and HARNESSY_CONFIG point at them, so nothing
// reaches the real user dirs. PATH points at a dir that holds executable
// stubs named after every runtime, so runtime detection finds them. Git
// reads no global or system config. An optional upstream repo serves as a
// source over file://.
type sandbox struct {
	t      *testing.T
	home   string
	config string
	// bin is the dir on PATH: it holds the runtime stubs, symlinks to the
	// tools the tests and the stub installers run, and whatever else a test
	// puts there.
	bin string
	// changedAfterPlan holds files and links (values starting with "-> ")
	// that replace what is at their paths below the home dir the first time
	// a command writes to stdout. apply first prints the plan it made, so
	// they stand for someone else's change between planning and the writes.
	changedAfterPlan map[string]string
	// repo is the upstream repo dir, and commits its commit SHAs in order.
	repo    string
	commits []string
}

func newSandbox(t *testing.T, config map[string]string) *sandbox {
	t.Helper()
	s := &sandbox{t: t, home: t.TempDir(), config: t.TempDir(), bin: filepath.Join(t.TempDir(), "bin")}
	t.Setenv("HOME", s.home)
	t.Setenv("HARNESSY_CONFIG", s.config)
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	s.setupPATH()
	s.configure(config)
	return s
}

// setupPATH puts a dir on PATH that holds executable stubs named after
// every runtime, so runtime detection finds them, symlinks to the tools the
// tests run (git for the source commands, cat, chmod and mkdir for the stub
// installers), and wrappers named bash and sh that log which of them a
// command ran by name, so the install tests prove each runtime's installer
// ran with the shell its docs declare. The real curl is deliberately not on
// it, so a test that does not stub curl cannot reach the network.
func (s *sandbox) setupPATH() {
	s.t.Helper()
	if err := os.MkdirAll(s.bin, 0755); err != nil {
		s.t.Fatal(err)
	}
	for _, runtime := range []string{"claude", "codex", "opencode"} {
		if err := os.WriteFile(filepath.Join(s.bin, runtime), nil, 0755); err != nil {
			s.t.Fatal(err)
		}
	}
	for _, tool := range []string{"git", "cat", "chmod", "mkdir"} {
		real, err := exec.LookPath(tool)
		if err != nil {
			continue
		}
		if err := os.Symlink(real, filepath.Join(s.bin, tool)); err != nil {
			s.t.Fatal(err)
		}
	}
	for _, shell := range []string{"bash", "sh"} {
		real, err := exec.LookPath(shell)
		if err != nil {
			continue
		}
		wrapper := "#!/bin/sh\necho \"shell: ${0##*/}\" >> \"${STUB_LOG:-/dev/null}\"\nexec " + real + " \"$@\"\n"
		if err := os.WriteFile(filepath.Join(s.bin, shell), []byte(wrapper), 0755); err != nil {
			s.t.Fatal(err)
		}
	}
	s.t.Setenv("PATH", s.bin)
}

// unstub removes the named runtimes' stubs from PATH, so detection treats
// them as missing.
func (s *sandbox) unstub(runtimes ...string) {
	s.t.Helper()
	for _, runtime := range runtimes {
		if err := os.Remove(filepath.Join(s.bin, runtime)); err != nil {
			s.t.Fatal(err)
		}
	}
}

// configure writes files below the config dir, expanding $HOME, $CONFIG,
// $REPO, $KEY and $COMMIT<n>.
func (s *sandbox) configure(config map[string]string) {
	s.t.Helper()
	for path, content := range config {
		s.write(filepath.Join(s.config, path), s.expand(content))
	}
}

// upstream creates a git repo with one commit per entry, each holding
// exactly the given files and links (values starting with "-> "), with a
// fixed author, committer and date so that commit SHAs are stable. tags
// maps an annotated tag's name to a commit index. The files listed in
// executables are executable in every commit that holds them.
func (s *sandbox) upstream(commits []map[string]string, tags map[string]int, executables []string) {
	s.t.Helper()
	s.repo = s.t.TempDir()
	s.git("init", "-q", "-b", "main")
	s.git("config", "uploadpack.allowFilter", "true")
	for i, files := range commits {
		entries, err := os.ReadDir(s.repo)
		if err != nil {
			s.t.Fatal(err)
		}
		for _, entry := range entries {
			if entry.Name() != ".git" {
				if err := os.RemoveAll(filepath.Join(s.repo, entry.Name())); err != nil {
					s.t.Fatal(err)
				}
			}
		}
		for path, content := range files {
			path = filepath.Join(s.repo, path)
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
		for _, path := range executables {
			if _, ok := files[path]; !ok {
				continue
			}
			if err := os.Chmod(filepath.Join(s.repo, path), 0755); err != nil {
				s.t.Fatal(err)
			}
		}
		s.git("add", "-A")
		s.git("commit", "-q", "--allow-empty", "-m", fmt.Sprintf("commit %d", i))
		s.commits = append(s.commits, strings.TrimSpace(s.git("rev-parse", "HEAD")))
	}
	for tag, i := range tags {
		s.git("tag", "-a", "-m", tag, tag, s.commits[i])
	}
}

func (s *sandbox) git(args ...string) string {
	s.t.Helper()
	command := exec.Command("git", args...)
	command.Dir = s.repo
	command.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_AUTHOR_DATE=2026-01-01T00:00:00Z",
		"GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com", "GIT_COMMITTER_DATE=2026-01-01T00:00:00Z",
	)
	out, err := command.CombinedOutput()
	if err != nil {
		s.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// key is the cache key of the upstream repo: the first 16 hex digits of
// the SHA-256 of its URL.
func (s *sandbox) key() string {
	sum := sha256.Sum256([]byte("file://" + s.repo))
	return hex.EncodeToString(sum[:])[:16]
}

// variables pairs each sandbox value with its placeholder.
func (s *sandbox) variables() []string {
	pairs := []string{s.config, "$CONFIG", s.home, "$HOME"}
	if len(s.repo) > 0 {
		pairs = append(pairs, s.repo, "$REPO", s.key(), "$KEY")
	}
	for i, commit := range s.commits {
		pairs = append(pairs, commit, fmt.Sprintf("$COMMIT%d", i))
	}
	return pairs
}

func (s *sandbox) expand(text string) string {
	pairs := s.variables()
	for i := 0; i < len(pairs); i += 2 {
		pairs[i], pairs[i+1] = pairs[i+1], pairs[i]
	}
	return strings.NewReplacer(pairs...).Replace(text)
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
// home dir, expanding $HOME, $CONFIG, $REPO, $KEY and $COMMIT<n> in paths
// and content.
func (s *sandbox) populate(entries map[string]string) {
	s.t.Helper()
	for path, content := range entries {
		path = filepath.Join(s.home, s.expand(path))
		content = s.expand(content)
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

// tamper stands in for a cache someone edited by hand between two
// commands: it removes the paths whose value is "- ", then writes the
// rest the way populate does.
func (s *sandbox) tamper(entries map[string]string) {
	s.t.Helper()
	var write map[string]string
	for path, content := range entries {
		if content != "- " {
			if write == nil {
				write = map[string]string{}
			}
			write[path] = content
			continue
		}
		if err := os.RemoveAll(filepath.Join(s.home, s.expand(path))); err != nil {
			s.t.Fatal(err)
		}
	}
	s.populate(write)
}

// run executes one harnessy command and returns its stdout, stderr and
// error, with sandbox values replaced by their placeholders.
func (s *sandbox) run(args ...string) string {
	s.t.Helper()
	command := cmd.NewCommand()
	var out bytes.Buffer
	command.SetArgs(args)
	var stdout io.Writer = &out
	if len(s.changedAfterPlan) > 0 {
		stdout = &onFirstWrite{Writer: &out, hook: func() {
			for path := range s.changedAfterPlan {
				if err := os.RemoveAll(filepath.Join(s.home, s.expand(path))); err != nil {
					s.t.Fatal(err)
				}
			}
			s.populate(s.changedAfterPlan)
			s.changedAfterPlan = nil
		}}
	}
	command.SetOut(stdout)
	command.SetErr(&out)
	if err := command.ExecuteContext(context.Background()); err != nil {
		fmt.Fprintf(&out, "error: %v\n", err)
	}
	return s.normalize(fmt.Sprintf("$ harnessy %s\n%s", strings.Join(args, " "), out.String()))
}

// onFirstWrite calls hook before the first write to Writer.
type onFirstWrite struct {
	io.Writer
	hook func()
}

func (w *onFirstWrite) Write(p []byte) (int, error) {
	if w.hook != nil {
		w.hook()
		w.hook = nil
	}
	return w.Writer.Write(p)
}

func (s *sandbox) normalize(text string) string {
	return strings.NewReplacer(s.variables()...).Replace(text)
}

// tree lists every entry below the home dir: dirs and files with their
// mode, symlinks with their target, and the content of each file. A .git
// dir is listed without its content. The content hash of a file that holds
// sandbox values is replaced by the hash of its content with placeholders,
// so a rollout record listing it stays stable.
func (s *sandbox) tree() string {
	s.t.Helper()
	return s.treeOf(s.home)
}

// treeOf lists every entry below root the way tree lists the home dir.
func (s *sandbox) treeOf(root string) string {
	s.t.Helper()
	var out strings.Builder
	var hashes []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}
		rel, err := filepath.Rel(root, path)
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
		case entry.IsDir() && entry.Name() == ".git":
			fmt.Fprintf(&out, "%s/\n", rel)
			return filepath.SkipDir
		case entry.IsDir():
			fmt.Fprintf(&out, "%s/ %04o\n", rel, info.Mode().Perm())
		default:
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if normalized := s.normalize(string(content)); normalized != string(content) {
				raw, placeheld := sha256.Sum256(content), sha256.Sum256([]byte(normalized))
				hashes = append(hashes, "sha256:"+hex.EncodeToString(raw[:]), "sha256:"+hex.EncodeToString(placeheld[:]))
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
	return s.normalize(strings.NewReplacer(hashes...).Replace(out.String()))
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
