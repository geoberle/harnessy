package cmd

import (
	"fmt"
	"io"

	"github.com/geoberle/harnessy/internal/config"
	"github.com/geoberle/harnessy/internal/install"
	"github.com/spf13/cobra"
)

func newCheckCommand() *cobra.Command {
	o := &RawOptions{}
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Validate the config dir, without writing anything or using the network",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			validated, err := o.Validate()
			if err != nil {
				return err
			}
			return validated.Check(cmd.OutOrStdout())
		},
	}
	bindOptions(o, cmd)
	return cmd
}

// Check loads the config dir, which validates its catalog, lock and harness
// files without fetching sources, and lists each valid harness, reporting a
// runtime or bin that is missing without installing it. The skills of a
// source the cache does not hold yet are checked by apply.
func (o *ValidatedOptions) Check(out io.Writer) error {
	cfg, err := config.Load(o.ConfigDir, o.Home, o.Store)
	if err != nil {
		return err
	}
	if err := printUnfetched(out, unfetchedSources(cfg.Catalog)); err != nil {
		return err
	}
	for _, harness := range cfg.Harnesses {
		status := "ok"
		if warn := install.Warning(harness, o.Home); len(warn) > 0 {
			status = warn
		}
		if _, err := fmt.Fprintf(out, "harness %s: %s\n", harness.Name, status); err != nil {
			return err
		}
	}
	return nil
}
