package cmd

import (
	"fmt"
	"slices"

	"github.com/geoberle/harnessy/internal/apply"
	"github.com/geoberle/harnessy/internal/config"
	"github.com/spf13/cobra"
)

func newTransferCommand() *cobra.Command {
	o := &RawOptions{}
	cmd := &cobra.Command{
		Use:   "transfer <harness>",
		Short: "Make the config dir the owner of a harness",
		Long: `Make the config dir the owner of a harness another config dir rolled out,
such as after moving its harness file to this config dir, or after moving
or re-cloning the config dir to another path. Transfer rewrites only the
owner of the harness's rollout record and keeps everything it owns, so the
next apply removes exactly what this config dir's harness file no longer
declares. It prints the previous owner.

Transfer refuses a harness that this config dir has no harness file for,
or that has no rollout record. The previous owner may still declare the
harness: its apply then refuses it.

Transfer holds the same exclusive lock on ~/.local/state/harnessy as
apply, and fails right away when another run holds it.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			validated, err := o.Validate()
			if err != nil {
				return err
			}
			lock, err := validated.LockStateDir()
			if err != nil {
				return err
			}
			defer lock.Close()
			// The whole config dir must load, so ownership never goes to
			// a config dir that can't apply. The load leaves the cache
			// alone, the way apply's pre-pass does: transfer needs the
			// harness files, not the sources.
			cfg, err := config.LoadForInstall(validated.ConfigDir, validated.Home, validated.Store)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(cfg.Harnesses, func(h config.Harness) bool { return h.Name == name }) {
				return fmt.Errorf("config dir %s has no harness file for harness %s", validated.ConfigDir, name)
			}
			previous, changed, err := apply.Transfer(cmd.Context(), validated.StateDir, name, validated.ConfigDir)
			if err != nil {
				return err
			}
			switch {
			case !changed:
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "harness %s is already owned by config dir %s\n", name, validated.ConfigDir)
			case len(previous) == 0:
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "harness %s transferred to config dir %s from a rollout record that named no owner\n", name, validated.ConfigDir)
			default:
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "harness %s transferred from config dir %s to config dir %s\n", name, previous, validated.ConfigDir)
			}
			return err
		},
	}
	bindOptions(o, cmd)
	return cmd
}
