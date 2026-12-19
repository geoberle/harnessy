package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/geoberle/harnessy/internal/apply"
	"github.com/geoberle/harnessy/internal/config"
	"github.com/geoberle/harnessy/internal/plan"
	"github.com/spf13/cobra"
)

// RawOptions are the options as given on the command line.
type RawOptions struct {
	ConfigDir string
}

// ValidatedOptions carry the resolved dirs.
type ValidatedOptions struct {
	ConfigDir string
	StateDir  string
	Home      string
}

// CompletedOptions carry the planned rollout.
type CompletedOptions struct {
	*ValidatedOptions
	Planned plan.Plan
}

func bindOptions(o *RawOptions, cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.ConfigDir, "config", o.ConfigDir, "Config dir (defaults to $HARNESSY_CONFIG, then ~/.config/harnessy)")
}

// Validate resolves the config dir and the state dir below the home dir.
func (o *RawOptions) Validate() (*ValidatedOptions, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	// $HOME may carry a trailing slash; harness dirs are compared cleaned.
	home = filepath.Clean(home)
	dir, err := filepath.Abs(config.ResolveDir(o.ConfigDir, os.Getenv("HARNESSY_CONFIG"), home))
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("config dir: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("config dir %s is not a dir", dir)
	}
	return &ValidatedOptions{
		ConfigDir: dir,
		StateDir:  filepath.Join(home, ".local", "state", "harnessy"),
		Home:      home,
	}, nil
}

// Complete loads the config dir and plans the rollout.
func (o *ValidatedOptions) Complete() (*CompletedOptions, error) {
	cfg, err := config.Load(o.ConfigDir, o.Home)
	if err != nil {
		return nil, err
	}
	p, err := plan.Make(cfg, o.StateDir)
	if err != nil {
		return nil, err
	}
	return &CompletedOptions{ValidatedOptions: o, Planned: p}, nil
}

func (o *RawOptions) complete() (*CompletedOptions, error) {
	validated, err := o.Validate()
	if err != nil {
		return nil, err
	}
	return validated.Complete()
}

// Plan shows the planned rollout without writing anything.
func (o *CompletedOptions) Plan(out io.Writer) error {
	return o.Planned.Print(out)
}

// Apply shows the planned rollout and performs it.
func (o *CompletedOptions) Apply(ctx context.Context, out io.Writer) error {
	if err := o.Planned.Print(out); err != nil {
		return err
	}
	return apply.Run(ctx, o.Planned)
}
