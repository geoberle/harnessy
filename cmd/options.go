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
	"github.com/geoberle/harnessy/internal/source"
	"github.com/spf13/cobra"
)

// RawOptions are the options as given on the command line.
type RawOptions struct {
	ConfigDir string
	// Repo names the source update pins, empty for every source, or the
	// marketplace repo import reads.
	Repo string
	// LockOnly lets update lock each source's ref instead of moving it.
	LockOnly bool
	// Plugin names the plugin import reads.
	Plugin string
	// Ref pins the repo import reads.
	Ref string
	// As are import's renames, each kind:name=new.
	As []string
}

// ValidatedOptions carry the resolved dirs.
type ValidatedOptions struct {
	ConfigDir string
	StateDir  string
	// T3Dir is T3 Code's state dir, which holds its settings file and
	// secret slots.
	T3Dir    string
	Home     string
	Repo     string
	LockOnly bool
	Plugin   string
	Ref      string
	// SkillAs, AgentAs and MCPAs map a name import reads to its catalog
	// name.
	SkillAs map[string]string
	AgentAs map[string]string
	MCPAs   map[string]string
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

// Validate resolves the config dir, and the state dir, T3's state dir and
// source cache below the home dir.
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
	skillAs, agentAs, mcpAs, err := parseRenames(o.As)
	if err != nil {
		return nil, err
	}
	return &ValidatedOptions{
		ConfigDir: dir,
		StateDir:  filepath.Join(home, ".local", "state", "harnessy"),
		T3Dir:     filepath.Join(home, ".t3", "userdata"),
		Home:      home,
		Repo:      o.Repo,
		LockOnly:  o.LockOnly,
		Plugin:    o.Plugin,
		Ref:       o.Ref,
		SkillAs:   skillAs,
		AgentAs:   agentAs,
		MCPAs:     mcpAs,
		Store:     source.Store{Dir: filepath.Join(home, ".cache", "harnessy")},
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
	p, err := plan.Make(cfg, o.ConfigDir, o.StateDir, o.T3Dir)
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
// verifying the sources, and performs it.
func (o *CompletedOptions) Apply(ctx context.Context, out io.Writer) error {
	if err := o.Planned.Print(out); err != nil {
		return err
	}
	return apply.Run(ctx, o.Planned)
}
