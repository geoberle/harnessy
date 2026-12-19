package cmd

import (
	"github.com/spf13/cobra"
)

func newApplyCommand() *cobra.Command {
	o := &RawOptions{}
	cmd := &cobra.Command{
		Use:   "apply",
		Short: "Roll out every harness",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			completed, err := o.complete()
			if err != nil {
				return err
			}
			return completed.Apply(cmd.Context(), cmd.OutOrStdout())
		},
	}
	bindOptions(o, cmd)
	return cmd
}
