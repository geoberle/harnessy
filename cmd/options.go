package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/geoberle/harnessy/internal/apply"
	"github.com/geoberle/harnessy/internal/config"
	"github.com/geoberle/harnessy/internal/plan"
	"github.com/geoberle/harnessy/internal/source"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

// RawOptions are the options as given on the command line.
type RawOptions struct {
	ConfigDir string
	// AllowTeardown lets apply tear down harnesses without asking.
	AllowTeardown bool
	// Repo names the source update pins; empty for every source.
	Repo string
	// LockOnly lets update lock each source's ref instead of moving it.
	LockOnly bool
}

// ValidatedOptions carry the resolved dirs.
type ValidatedOptions struct {
	ConfigDir     string
	StateDir      string
	Home          string
	AllowTeardown bool
	Repo          string
	LockOnly      bool
	// Store is the source cache below the home dir.
	Store source.Store
}

// CompletedOptions carry the planned rollout.
type CompletedOptions struct {
	*ValidatedOptions
	Planned plan.Plan
	// Unfetched are the sources whose skills the cache does not hold yet.
	Unfetched []string
}

func bindOptions(o *RawOptions, cmd *cobra.Command) {
	cmd.Flags().StringVar(&o.ConfigDir, "config", o.ConfigDir, "Config dir (defaults to $HARNESSY_CONFIG, then ~/.config/harnessy)")
}

// Validate resolves the config dir, and the state dir and source cache
// below the home dir.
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
		ConfigDir:     dir,
		StateDir:      filepath.Join(home, ".local", "state", "harnessy"),
		Home:          home,
		AllowTeardown: o.AllowTeardown,
		Repo:          o.Repo,
		LockOnly:      o.LockOnly,
		Store:         source.Store{Dir: filepath.Join(home, ".cache", "harnessy")},
	}, nil
}

// Complete loads the config dir and plans the rollout. With fetch, it
// first makes sure the cache holds every source with the content the lock
// records, so that the plan knows every source skill; without, it never
// fetches sources.
func (o *ValidatedOptions) Complete(ctx context.Context, fetch bool) (*CompletedOptions, error) {
	if fetch {
		sources, err := source.Load(o.ConfigDir)
		if err != nil {
			return nil, err
		}
		if err := o.Store.Sync(ctx, sources); err != nil {
			return nil, err
		}
	}
	cfg, err := config.Load(o.ConfigDir, o.Home, o.Store)
	if err != nil {
		return nil, err
	}
	p, err := plan.Make(cfg, o.StateDir)
	if err != nil {
		return nil, err
	}
	return &CompletedOptions{ValidatedOptions: o, Planned: p, Unfetched: unfetchedSources(cfg.Catalog)}, nil
}

func (o *RawOptions) complete(ctx context.Context, fetch bool) (*CompletedOptions, error) {
	validated, err := o.Validate()
	if err != nil {
		return nil, err
	}
	return validated.Complete(ctx, fetch)
}

// unfetchedSources lists the repos of the sources with a path the cache
// does not hold, in declaration order.
func unfetchedSources(catalog config.Catalog) []string {
	var repos []string
	for _, src := range catalog.Sources {
		for _, p := range src.Paths {
			if !catalog.SourceSkills[p.Name()].Fetched {
				repos = append(repos, src.Repo)
				break
			}
		}
	}
	return repos
}

// printUnfetched notes each source whose skills could not be inspected
// without fetching it.
func printUnfetched(out io.Writer, repos []string) error {
	for _, repo := range repos {
		if _, err := fmt.Fprintf(out, "source %s not fetched: its skills' references are checked by apply\n", repo); err != nil {
			return err
		}
	}
	return nil
}

// Plan shows the planned rollout without writing anything.
func (o *CompletedOptions) Plan(out io.Writer) error {
	if err := printUnfetched(out, o.Unfetched); err != nil {
		return err
	}
	return o.Planned.Print(out)
}

// Apply shows the planned rollout, which Complete made after fetching and
// verifying the sources, and performs it. A planned teardown needs
// --allow-teardown or a "y" or "yes" answer typed on a terminal; when in is
// a file that is not a terminal, or nobody answers, apply fails before
// writing anything.
func (o *CompletedOptions) Apply(ctx context.Context, in io.Reader, out io.Writer) error {
	if err := o.Planned.Print(out); err != nil {
		return err
	}
	if !o.AllowTeardown {
		if err := confirmTeardown(o.Planned, in, out); err != nil {
			return err
		}
	}
	return apply.Run(ctx, o.Planned)
}

func confirmTeardown(p plan.Plan, in io.Reader, out io.Writer) error {
	var names []string
	for _, harness := range p.Harnesses {
		if harness.Teardown {
			names = append(names, harness.Name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	harnesses := strings.Join(names, ", ")
	pending := fmt.Errorf("teardown of harness %s pending: confirm it interactively or pass --allow-teardown", harnesses)
	if file, ok := in.(*os.File); ok && !term.IsTerminal(int(file.Fd())) {
		return pending
	}
	if _, err := fmt.Fprintf(out, "tear down harness %s? [y/N] ", harnesses); err != nil {
		return err
	}
	answer, err := bufio.NewReader(in).ReadString('\n')
	if errors.Is(err, io.EOF) && len(answer) == 0 {
		// Nobody answered, so end the prompt line here.
		if _, err := fmt.Fprintln(out); err != nil {
			return err
		}
		return pending
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if answer := strings.ToLower(strings.TrimSpace(answer)); answer != "y" && answer != "yes" {
		return fmt.Errorf("teardown of harness %s declined", harnesses)
	}
	return nil
}
