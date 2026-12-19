package cmd

import (
	"github.com/spf13/cobra"
)

func newPlanCommand() *cobra.Command {
	o := &RawOptions{}
	cmd := &cobra.Command{
		Use:   "plan",
		Short: "Show what a rollout would change, without writing anything",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			completed, err := o.complete(cmd.Context(), false)
			if err != nil {
				return err
			}
			return completed.Plan(cmd.OutOrStdout())
		},
	}
	bindOptions(o, cmd)
	return cmd
}
