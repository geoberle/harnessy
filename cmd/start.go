package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/geoberle/harnessy/internal/config"
	"github.com/geoberle/harnessy/internal/runtime"
	"github.com/spf13/cobra"
)

func newStartCommand() *cobra.Command {
	o := &RawOptions{}
	cmd := &cobra.Command{
		Use:   "start <name>",
		Short: "Start a harness in the current directory without running apply",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) != 1 || len(args[0]) == 0 {
				return fmt.Errorf("start requires exactly one harness name")
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			validated, err := o.Validate()
			if err != nil {
				return err
			}
			return validated.Start(args[0])
		},
	}
	bindOptions(o, cmd)
	return cmd
}

// Start replaces Harnessy with the named harness's runtime.
func (o *ValidatedOptions) Start(name string) error {
	cfg, err := config.Load(o.ConfigDir, o.Home, o.Store)
	if err != nil {
		return err
	}
	for _, harness := range cfg.Harnesses {
		if harness.Name == name {
			return launch(harness)
		}
	}
	return fmt.Errorf("unknown harness %q", name)
}

func launch(harness config.Harness) error {
	info, err := os.Stat(harness.Dir)
	if os.IsNotExist(err) {
		return fmt.Errorf("harness dir %s does not exist, run harnessy apply first", harness.Dir)
	}
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("harness dir %s is not a dir", harness.Dir)
	}

	// A harness that declares a bin runs that exact binary; Harnessy never
	// installs it.
	name := string(harness.Runtime)
	if len(harness.Bin) > 0 {
		name = harness.Bin
	}
	cmd := exec.Command(name)
	if cmd.Err != nil {
		return cmd.Err
	}
	cmd.Env = os.Environ()
	switch harness.Runtime {
	case config.Claude:
		cmd.Env = append(cmd.Env, "CLAUDE_CONFIG_DIR="+harness.Dir)
	case config.Codex:
		cmd.Env = append(cmd.Env, "CODEX_HOME="+harness.Dir)
	case config.OpenCode:
		for key, dir := range runtime.OpenCodeXDGDirs() {
			cmd.Env = append(cmd.Env, key+"="+filepath.Join(harness.Dir, dir))
		}
		cmd.Env = append(cmd.Env, "OPENCODE_DISABLE_CLAUDE_CODE=1")
	}
	// Environ keeps the last value for each key. Exec keeps the caller's
	// terminal and PID, so signals and exit status go directly to the runtime.
	if err := syscall.Exec(cmd.Path, cmd.Args, cmd.Environ()); err != nil {
		return fmt.Errorf("start %s: %w", cmd.Path, err)
	}
	return nil
}
