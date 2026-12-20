// Package install resolves a harness's runtime binary and puts a missing
// runtime on the machine the way its upstream docs declare.
//
// A harness declares its runtime binary with bin, or Harnessy finds it on
// PATH with exec.LookPath. A declared bin is never installed: its existence
// and the executable bit are the only checks, and apply aborts when the bin
// is missing or not executable.
//
// Ensure installs, at most once per runtime, for the union of the runtimes
// the harnesses use: curl -fsSL downloads the installer its runtime's docs
// declare to a temp file, and a shell runs it, each with a checked exit
// code, because piped into one shell a failed download would leave the
// shell exiting 0 on empty input. The codex installer runs with
// CODEX_NON_INTERACTIVE=1, which upstream documents for scripted use; the
// installers keep their own shell PATH edits and get no other flags. An
// installer's environment drops the vars that point into a harness dir, so
// the machine-wide runtime binary cannot land inside one, and a cancel
// terminates it with SIGTERM instead of killing it. A binary that lands in
// a dir the process's PATH does not hold yet fails Ensure with the dir
// named. resolve and Warning only examine the machine; only Ensure uses
// the network.
package install

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/geoberle/harnessy/internal/config"
)

// status is how a harness's runtime binary resolves on this machine.
type status int

const (
	// found is a declared bin that exists and is executable, or a runtime
	// on PATH.
	found status = iota
	// missingRuntime is a runtime not on PATH: apply installs it.
	missingRuntime
	// missingBin is a declared bin that is missing or not executable:
	// apply aborts.
	missingBin
)

// resolve reports how harness's runtime binary resolves: the declared bin
// when there is one, else the runtime on PATH. LookPath rejects a dir and
// honors the executable bit's real semantics for both.
func resolve(harness config.Harness) status {
	if len(harness.Bin) > 0 {
		if _, err := exec.LookPath(harness.Bin); err != nil {
			return missingBin
		}
		return found
	}
	if _, err := exec.LookPath(string(harness.Runtime)); err != nil {
		return missingRuntime
	}
	return found
}

// Warning is what plan and check report for a harness whose runtime binary
// is missing, or "" when resolve is found.
func Warning(harness config.Harness, home string) string {
	switch resolve(harness) {
	case missingRuntime:
		return fmt.Sprintf("runtime %s is not installed; apply installs it", harness.Runtime)
	case missingBin:
		return fmt.Sprintf("bin %s is missing or not executable; apply aborts", shortHome(harness.Bin, home))
	default:
		return ""
	}
}

// Ensure puts every runtime the harnesses use, but not on PATH, on the
// machine the way its upstream docs declare, at most once per runtime. It
// fails on a harness whose declared bin is missing or not executable,
// because Harnessy never installs a declared bin, and on a runtime that is
// still not on PATH after its installer ran. out receives the installers'
// streamed output.
func Ensure(ctx context.Context, home string, harnesses []config.Harness, out io.Writer) error {
	var dirs []string
	var missing []config.Runtime
	for _, harness := range harnesses {
		dirs = append(dirs, harness.Dir)
		switch resolve(harness) {
		case missingBin:
			return fmt.Errorf("harness %s: %s", harness.Name, Warning(harness, home))
		case missingRuntime:
			if !slices.Contains(missing, harness.Runtime) {
				missing = append(missing, harness.Runtime)
			}
		}
	}
	for _, runtime := range missing {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := run(ctx, runtime, out, dirs); err != nil {
			return fmt.Errorf("install runtime %s: %w", runtime, err)
		}
		if _, err := exec.LookPath(string(runtime)); err != nil {
			return landedError(runtime, home)
		}
	}
	return nil
}

// landedError fails apply after an install left the runtime off PATH,
// naming the dir the installer puts the binary in — CODEX_INSTALL_DIR for
// codex when it is set — when the binary is there.
func landedError(runtime config.Runtime, home string) error {
	dir := installers[runtime].dir
	if runtime == config.Codex && len(os.Getenv("CODEX_INSTALL_DIR")) > 0 {
		dir = os.Getenv("CODEX_INSTALL_DIR")
	}
	path := dir
	if !filepath.IsAbs(path) {
		path = filepath.Join(home, path)
	}
	if _, err := os.Stat(filepath.Join(path, string(runtime))); err == nil {
		return fmt.Errorf("runtime %s installed to %s, which is not on PATH", runtime, shortHome(path, home))
	}
	return fmt.Errorf("runtime %s is still not on PATH after its installer ran", runtime)
}

// installer is how a runtime's upstream docs declare its install.
type installer struct {
	// url is the installer script's URL.
	url string
	// shell runs the downloaded script.
	shell string
	// env adds to the installer's environment.
	env []string
	// dir is the dir below home the installer puts the binary in by
	// default, which names the error when the binary lands outside the
	// process's PATH.
	dir string
}

// installers maps each runtime to its upstream install: the script its docs
// declare, the shell they run it with, and the extra environment. codex
// documents CODEX_NON_INTERACTIVE for scripted use, which keeps its
// installer from prompting.
var installers = map[config.Runtime]installer{
	config.Claude:   {url: "https://claude.ai/install.sh", shell: "bash", dir: ".local/bin"},
	config.Codex:    {url: "https://chatgpt.com/codex/install.sh", shell: "sh", env: []string{"CODEX_NON_INTERACTIVE=1"}, dir: ".local/bin"},
	config.OpenCode: {url: "https://opencode.ai/v2/install", shell: "bash", dir: ".opencode/bin"},
}

// harnessEnv are the vars start points a runtime at its harness dir, so an
// installer that inherits one pointing into a harness dir can put the
// machine-wide runtime binary inside that harness dir.
var harnessEnv = []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME"}

// installerEnv keeps the user's environment, so the installer's own PATH
// edits and credentials apply, except for the vars that point into a
// harness dir; the user's own settings, which point elsewhere, survive.
// extra is appended last, the way start appends a runtime's own vars.
func installerEnv(dirs []string, extra []string) []string {
	var env []string
	for _, v := range os.Environ() {
		name, value, _ := strings.Cut(v, "=")
		if slices.Contains(harnessEnv, name) && inside(value, dirs) {
			continue
		}
		env = append(env, v)
	}
	return append(env, extra...)
}

// inside reports whether value is one of dirs or sits below one.
func inside(value string, dirs []string) bool {
	return slices.ContainsFunc(dirs, func(dir string) bool {
		return value == dir || strings.HasPrefix(value, dir+string(filepath.Separator))
	})
}

// run downloads a runtime's installer to a temp file and runs it, with the
// exit code of each command checked: piped into one shell, a failed download
// would leave the shell exiting 0 on empty input. The installer's output is
// streamed to out.
func run(ctx context.Context, runtime config.Runtime, out io.Writer, dirs []string) error {
	spec := installers[runtime]
	tmp, err := os.CreateTemp("", "harnessy-install-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Close(); err != nil {
		return err
	}
	var stderr bytes.Buffer
	curl := exec.CommandContext(ctx, "curl", "-fsSL", spec.url, "-o", tmp.Name())
	curl.Stderr = &stderr
	if err := curl.Run(); err != nil {
		if detail := strings.TrimSpace(stderr.String()); len(detail) > 0 {
			return fmt.Errorf("curl: %w: %s", err, detail)
		}
		return fmt.Errorf("curl: %w", err)
	}
	shell := exec.CommandContext(ctx, spec.shell, tmp.Name())
	// A cancel asks the installer to terminate rather than killing it, and
	// WaitDelay bounds the wait for a graceful exit before the kill.
	shell.Cancel = func() error { return shell.Process.Signal(syscall.SIGTERM) }
	shell.WaitDelay = 10 * time.Second
	shell.Env = installerEnv(dirs, spec.env)
	shell.Stdout = out
	shell.Stderr = out
	if err := shell.Run(); err != nil {
		return fmt.Errorf("%s: %w", spec.shell, err)
	}
	return nil
}

// shortHome is path in the ~/ spelling below home.
func shortHome(path, home string) string {
	if rel, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~/" + rel
	}
	return path
}
