package cmd

import (
	"github.com/geoberle/harnessy/internal/config"
	"github.com/geoberle/harnessy/internal/install"
	"github.com/spf13/cobra"
)

func newApplyCommand() *cobra.Command {
	o := &RawOptions{}
	cmd := &cobra.Command{
		Use:   "apply",
		Short: "Roll out every harness",
		Long: `Roll out every harness: bring each one in line with its harness file and
remove what it no longer declares. A harness whose harness file is gone is
no longer rolled out: nothing is removed from it, and its rollout record is
kept for when the file returns.

Apply first puts every runtime the config dir's harnesses use on the
machine the way its upstream docs declare, at most once per runtime, even
when the plan would show no changes. A harness that declares bin runs that
exact binary: apply never installs it, and aborts when it is missing or not
executable.

Apply never writes through a symlink in a harness dir, checks each item
again right before it acts on it, and stops when one changed since the
plan. Every existing file it replaces is copied byte for byte to
~/.local/state/harnessy/backups/<harness>/<path>.<n> first, with the
lowest n that no earlier backup of that file holds.

Apply holds an exclusive lock on ~/.local/state/harnessy for the whole
run, so runs for different config dirs never write the state dir or T3's
settings file at the same time. It fails right away when another apply,
transfer or forget holds the lock.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			validated, err := o.Validate()
			if err != nil {
				return err
			}
			lock, err := validated.LockStateDir()
			if err != nil {
				return err
			}
			defer lock.Close()
			// The install comes first, before the plan is made, printed
			// or anything is written. The load skips what the cache
			// holds of its sources: Sync owns the cache, and a checkout
			// it would refetch and repair must not fail the pre-pass.
			cfg, err := config.LoadForInstall(validated.ConfigDir, validated.Home, validated.Store)
			if err != nil {
				return err
			}
			if err := install.Ensure(cmd.Context(), validated.Home, cfg.Harnesses, cmd.OutOrStdout()); err != nil {
				return err
			}
			completed, err := validated.Complete(cmd.Context(), true)
			if err != nil {
				return err
			}
			return completed.Apply(cmd.Context(), cmd.OutOrStdout())
		},
	}
	bindOptions(o, cmd)
	return cmd
}
