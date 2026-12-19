package cmd

import (
	"github.com/spf13/cobra"
)

func newApplyCommand() *cobra.Command {
	o := &RawOptions{}
	cmd := &cobra.Command{
		Use:   "apply",
		Short: "Roll out every harness",
		Long: `Roll out every harness: bring each one in line with its harness file and
remove what it no longer declares. A harness whose harness file is gone is
forgotten: nothing is removed, and its rollout record is kept and ignored.

Apply never writes through a symlink in a harness dir, checks each item
again right before it acts on it, and stops when one changed since the
plan. Every existing file it replaces is copied byte for byte to
~/.local/state/harnessy/backups/<harness>/<path>.<n> first, with the
lowest n that no earlier backup of that file holds.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			completed, err := o.complete(cmd.Context(), true)
			if err != nil {
				return err
			}
			return completed.Apply(cmd.Context(), cmd.OutOrStdout())
		},
	}
	bindOptions(o, cmd)
	return cmd
}
