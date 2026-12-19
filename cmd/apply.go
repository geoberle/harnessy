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
forgotten: nothing is removed, and its rollout record is kept and ignored.`,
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
