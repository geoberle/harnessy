package cmd_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stubCurl is the curl the install tests put on the sandbox PATH: it logs
// the call with the downloaded file as <tmp>, writing that file with a fake
// installer of the runtime its URL names, and exits with $STUB_CURL_EXIT
// when it is set. The fake installer logs what it ran with, including the
// env vars start points a runtime at a harness dir, and does what
// $STUB_INSTALL_MODE says: "path" puts the binary in $STUB_BIN, on PATH;
// "landed" puts it in the dir the runtime's installer declares by default,
// which for codex is $CODEX_INSTALL_DIR when it is set; "nothing" installs
// nothing; "fail" fails. The real curl is never on the sandbox PATH, so no
// test can reach the network.
const stubCurl = `#!/bin/bash
url=
dest=
prev=
for arg in "$@"; do
  if [ "$prev" = "-o" ]; then dest=$arg; fi
  prev=$arg
done
for arg in "$@"; do
  case $arg in
    -*) ;;
    *) if [ "$arg" != "$dest" ]; then url=$arg; break; fi ;;
  esac
done
line="curl $*"
if [ -n "$dest" ]; then line="${line//$dest/<tmp>}"; fi
echo "$line" >> "$STUB_LOG"
case $url in
  https://claude.ai/install.sh) runtime=claude ;;
  https://chatgpt.com/codex/install.sh) runtime=codex ;;
  https://opencode.ai/v2/install) runtime=opencode ;;
  *) echo "unexpected url: $url" >> "$STUB_LOG"; exit 1 ;;
esac
if [ -n "${STUB_CURL_EXIT:-}" ]; then
  exit "$STUB_CURL_EXIT"
fi
cat > "$dest" <<INSTALLER
#!/bin/sh
echo "installing $runtime"
echo "installer: $runtime CODEX_NON_INTERACTIVE=\${CODEX_NON_INTERACTIVE:-unset}" >> "$STUB_LOG"
echo "installer env: CLAUDE_CONFIG_DIR=\${CLAUDE_CONFIG_DIR:-unset} CODEX_HOME=\${CODEX_HOME:-unset} XDG_CONFIG_HOME=\${XDG_CONFIG_HOME:-unset} XDG_DATA_HOME=\${XDG_DATA_HOME:-unset} XDG_STATE_HOME=\${XDG_STATE_HOME:-unset} XDG_CACHE_HOME=\${XDG_CACHE_HOME:-unset}" >> "$STUB_LOG"
case "\${STUB_INSTALL_MODE:-path}" in
  path) dir="$STUB_BIN" ;;
  landed)
    case $runtime in
      codex) dir="\${CODEX_INSTALL_DIR:-\$HOME/.local/bin}" ;;
      opencode) dir="\$HOME/.opencode/bin" ;;
      *) dir="\$HOME/.local/bin" ;;
    esac ;;
  nothing) exit 0 ;;
  fail) echo "installer failed" >&2; exit 1 ;;
esac
mkdir -p "\$dir"
printf '#!/bin/sh\n' > "\$dir/$runtime"
chmod +x "\$dir/$runtime"
INSTALLER
`

// stubInstaller puts the stub curl on the sandbox PATH and returns the path
// of its log. stubMode is the fake installer's $STUB_INSTALL_MODE and
// curlExit its $STUB_CURL_EXIT, both empty for the defaults.
func stubInstaller(t *testing.T, s *sandbox, stubMode, curlExit string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(s.bin, "curl"), []byte(stubCurl), 0755); err != nil {
		t.Fatal(err)
	}
	log := filepath.Join(t.TempDir(), "curl.log")
	t.Setenv("STUB_LOG", log)
	t.Setenv("STUB_BIN", s.bin)
	if len(stubMode) > 0 {
		t.Setenv("STUB_INSTALL_MODE", stubMode)
	}
	if len(curlExit) > 0 {
		t.Setenv("STUB_CURL_EXIT", curlExit)
	}
	return log
}

// stubLog is the stub curl's log, or "" when it never ran.
func stubLog(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// TestApplyInstallsMissingRuntimes runs apply in a sandbox whose PATH holds
// the stub curl, for the runtimes named in missing whose stub is off PATH.
// The pseudo-command "tamper" edits the home dir between commands. The
// golden shows the command output, the stub log and the home tree: a failed
// install leaves the home tree without the harness's rollout.
func TestApplyInstallsMissingRuntimes(t *testing.T) {
	for _, tt := range []struct {
		name   string
		config map[string]string
		// upstream holds the files of each commit; the sandbox creates the
		// repo the source fixtures pin before the config is expanded.
		upstream []map[string]string
		// home holds files and links below the home dir first.
		home map[string]string
		// modes sets the permission bits of home entries after they are
		// created.
		modes map[string]os.FileMode
		// tamper holds the entries the "tamper" pseudo-command edits below
		// the home dir between commands.
		tamper map[string]string
		// missing names the runtimes whose stub is off PATH.
		missing []string
		// env overrides environment variables; placeholders are expanded.
		env map[string]string
		// stubMode is the fake installer's $STUB_INSTALL_MODE.
		stubMode string
		// curlExit is the stub curl's exit code, empty for success.
		curlExit string
		commands [][]string
	}{
		{
			name: "apply installs a missing runtime and rolls out",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			missing:  []string{"claude"},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply installs each missing runtime once for the union of harnesses",
			config: map[string]string{
				"harnesses/claude-a.yaml":   "runtime: claude\ndir: ~/.claude-a\n",
				"harnesses/claude-b.yaml":   "runtime: claude\ndir: ~/.claude-b\n",
				"harnesses/codex-c.yaml":    "runtime: codex\ndir: ~/.codex-c\n",
				"harnesses/opencode-d.yaml": "runtime: opencode\ndir: ~/.opencode-d\n",
			},
			missing:  []string{"claude", "codex", "opencode"},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply installs a missing runtime even when the plan is no changes",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-test/kept": "kept\n",
				".local/state/harnessy/records/claude-test.json": "{\n  \"configDir\": \"$CONFIG\",\n  \"dir\": \"$HOME/.claude-test\"\n}\n",
			},
			missing:  []string{"claude"},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply fails when the download fails",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			missing:  []string{"claude"},
			curlExit: "22",
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply fails when the installer fails",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			missing:  []string{"claude"},
			stubMode: "fail",
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply fails when the binary lands outside PATH",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			missing:  []string{"claude"},
			stubMode: "landed",
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply fails when the installer installed nothing",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			missing:  []string{"claude"},
			stubMode: "nothing",
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply never installs a declared bin",
			config: map[string]string{
				"harnesses/claude-test.yaml":  "runtime: claude\ndir: ~/.claude-test\nbin: ~/my-claude\nskills: [foo]\n",
				"catalog/skills/foo/SKILL.md": "foo\n",
			},
			home:     map[string]string{"my-claude": "#!/bin/sh\n"},
			modes:    map[string]os.FileMode{"my-claude": 0755},
			missing:  []string{"claude"},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply aborts when the declared bin is missing",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nbin: ~/nope-claude\n",
			},
			missing:  []string{"claude"},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply aborts when the declared bin is not executable",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nbin: ~/my-claude\n",
			},
			home:     map[string]string{"my-claude": "#!/bin/sh\n"},
			missing:  []string{"claude"},
			commands: [][]string{{"apply"}},
		},
		{
			// apply can run from inside a harness, whose start points the
			// runtime at the harness dir: the installer's environment drops
			// the vars that point into a harness dir and keeps the user's
			// own, which point elsewhere.
			name: "apply installs without env that points into a harness dir",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			env: map[string]string{
				"CLAUDE_CONFIG_DIR": "$HOME/.claude-test",
				"CODEX_HOME":        "$HOME/.claude-test/state",
				"XDG_CONFIG_HOME":   "$HOME/.claude-test/xdg",
				"XDG_STATE_HOME":    "$HOME/.claude-test/state",
				"XDG_CACHE_HOME":    "$HOME/.cache",
				"XDG_DATA_HOME":     "$HOME/.local/share",
			},
			missing:  []string{"claude"},
			commands: [][]string{{"apply"}},
		},
		{
			// Every declared bin is resolved before any install runs, so
			// a missing bin aborts apply even when another harness's
			// runtime is missing too, and the stub log stays empty.
			name: "apply checks every declared bin before it installs any runtime",
			config: map[string]string{
				"harnesses/a-runtime.yaml": "runtime: claude\ndir: ~/.a\n",
				"harnesses/b-bin.yaml":     "runtime: codex\ndir: ~/.b\nbin: ~/nope-codex\n",
			},
			missing:  []string{"claude"},
			commands: [][]string{{"apply"}},
		},
		{
			name: "apply fails when the opencode binary lands outside PATH",
			config: map[string]string{
				"harnesses/opencode-test.yaml": "runtime: opencode\ndir: ~/.opencode-test\n",
			},
			missing:  []string{"opencode"},
			stubMode: "landed",
			commands: [][]string{{"apply"}},
		},
		{
			// codex's installer puts the binary where CODEX_INSTALL_DIR
			// points, and the error names that dir.
			name: "apply names CODEX_INSTALL_DIR when the codex binary lands there outside PATH",
			config: map[string]string{
				"harnesses/codex-test.yaml": "runtime: codex\ndir: ~/.codex-test\n",
			},
			env: map[string]string{
				"CODEX_INSTALL_DIR": "$HOME/custom-codex-bin",
			},
			missing:  []string{"codex"},
			stubMode: "landed",
			commands: [][]string{{"apply"}},
		},
		{
			// The pre-install load must not inspect what the cache
			// holds: tamper deletes one declared path dir from the cache
			// and leaks a symlink into the other, a cache Sync refetches
			// and repairs, and the second apply must roll out through
			// that refetch instead of aborting before Sync ran.
			name: "apply installs a missing runtime, then rolls out via a refetch that repairs a tampered cache",
			upstream: []map[string]string{{
				"skills/foo/SKILL.md": "foo\n",
				"skills/bar/SKILL.md": "bar\n",
			}},
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo, bar]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  paths:\n  - path: skills/foo\n  - path: skills/bar\n",
				"harnessy.lock":              "sources:\n- repo: file://$REPO\n  ref: $COMMIT0\n  commit: $COMMIT0\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n    skills/bar: sha256:fb8d0dc93147af691b798f66392f03f4632f9221e53711949fad85d8426673aa\n",
			},
			tamper: map[string]string{
				".cache/harnessy/sources/$KEY/$COMMIT0/skills/foo":         "- ",
				".cache/harnessy/sources/$KEY/$COMMIT0/skills/bar/leak.md": "-> ../../secret.md",
				".cache/harnessy/sources/$KEY/$COMMIT0/secret.md":          "secret\n",
			},
			missing:  []string{"claude"},
			commands: [][]string{{"apply"}, {"tamper"}, {"apply"}},
		},
		{
			// Install runs before the plan and any cache write: with the
			// source repo unavailable and the installer failing, apply
			// must fail with the installer's error, the stub log proving
			// the installer ran, and the cache untouched.
			name: "apply installs a missing runtime before it fetches an unreachable source",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nskills: [foo]\n",
				"catalog/sources.yaml":       "sources:\n- repo: file://$HOME/nope-repo\n  ref: deadbeef\n  paths:\n  - path: skills/foo\n",
				"harnessy.lock":              "sources:\n- repo: file://$HOME/nope-repo\n  ref: deadbeef\n  commit: 0000000000000000000000000000000000000000\n  paths:\n    skills/foo: sha256:56e01dff5a10bcbb82b5792c6a707e9410b40f6a5953e476681b3693ec0553c7\n",
			},
			missing:  []string{"claude"},
			curlExit: "22",
			commands: [][]string{{"apply"}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, nil)
			if len(tt.upstream) > 0 {
				s.upstream(tt.upstream, nil, nil)
			}
			s.configure(tt.config)
			s.populate(tt.home)
			for path, mode := range tt.modes {
				if err := os.Chmod(filepath.Join(s.home, path), mode); err != nil {
					t.Fatal(err)
				}
			}
			// Pin the env vars the installer's log reports, so a variable
			// the machine happens to set cannot leak into the golden; a
			// case's env overrides them.
			for _, key := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "CODEX_INSTALL_DIR"} {
				t.Setenv(key, "")
			}
			for key, value := range tt.env {
				t.Setenv(key, s.expand(value))
			}
			s.unstub(tt.missing...)
			log := stubInstaller(t, s, tt.stubMode, tt.curlExit)
			// The installer's temp file lands in TMPDIR and must be
			// removed after the install, wherever the test's home ends.
			tmp := filepath.Join(t.TempDir(), "tmp")
			if err := os.MkdirAll(tmp, 0755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("TMPDIR", tmp)
			var out strings.Builder
			for _, args := range tt.commands {
				if len(args) == 1 && args[0] == "tamper" {
					s.tamper(tt.tamper)
					out.WriteString("$ tamper\n")
					continue
				}
				out.WriteString(s.run(args...))
			}
			leftovers, err := filepath.Glob(filepath.Join(tmp, "harnessy-install-*"))
			if err != nil {
				t.Fatal(err)
			}
			if len(leftovers) > 0 {
				t.Fatalf("installer temp files left behind: %v", leftovers)
			}
			out.WriteString("--- stub log\n")
			out.WriteString(s.normalize(stubLog(t, log)))
			out.WriteString("--- home\n")
			out.WriteString(s.tree())
			assertGolden(t, out.String())
		})
	}
}

// TestPlanRuntimeWarnings runs plan in a sandbox whose PATH lacks the
// runtimes and bins the harnesses use, with the stub curl on PATH: plan
// warns per harness and never installs, so the stub log stays empty.
func TestPlanRuntimeWarnings(t *testing.T) {
	for _, tt := range []struct {
		name   string
		config map[string]string
		home   map[string]string
		modes  map[string]os.FileMode
		// missing names the runtimes whose stub is off PATH.
		missing  []string
		commands [][]string
	}{
		{
			name: "plan warns for a missing runtime under a harness with no changes",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\n",
			},
			home: map[string]string{
				".claude-test/kept": "kept\n",
				".local/state/harnessy/records/claude-test.json": "{\n  \"configDir\": \"$CONFIG\",\n  \"dir\": \"$HOME/.claude-test\"\n}\n",
			},
			missing:  []string{"claude"},
			commands: [][]string{{"plan"}},
		},
		{
			name: "plan warns for a missing bin",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nbin: ~/nope-claude\n",
			},
			missing:  []string{"claude"},
			commands: [][]string{{"plan"}},
		},
		{
			name: "plan is silent for a declared binary that exists",
			config: map[string]string{
				"harnesses/claude-test.yaml": "runtime: claude\ndir: ~/.claude-test\nbin: ~/my-claude\n",
			},
			home:     map[string]string{"my-claude": "#!/bin/sh\n"},
			modes:    map[string]os.FileMode{"my-claude": 0755},
			missing:  []string{"claude"},
			commands: [][]string{{"plan"}},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := newSandbox(t, tt.config)
			s.populate(tt.home)
			for path, mode := range tt.modes {
				if err := os.Chmod(filepath.Join(s.home, path), mode); err != nil {
					t.Fatal(err)
				}
			}
			s.unstub(tt.missing...)
			log := stubInstaller(t, s, "", "")
			var out strings.Builder
			for _, args := range tt.commands {
				out.WriteString(s.run(args...))
			}
			out.WriteString("--- stub log\n")
			out.WriteString(stubLog(t, log))
			out.WriteString("--- home\n")
			out.WriteString(s.tree())
			assertGolden(t, out.String())
		})
	}
}
