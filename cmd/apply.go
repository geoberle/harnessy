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
remove what it no longer declares. A harness with a rollout record but no
harness file is torn down: everything its record lists is removed, then the
record itself, while the harness dir and anything Harnessy does not own stay.
A teardown needs a "y" or "yes" answer typed on a terminal, or
--allow-teardown; when stdin is not a terminal or nobody answers, apply
fails before writing anything.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			completed, err := o.complete(cmd.Context(), true)
			if err != nil {
				return err
			}
			return completed.Apply(cmd.Context(), cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
	bindOptions(o, cmd)
	cmd.Flags().BoolVar(&o.AllowTeardown, "allow-teardown", o.AllowTeardown, "Tear down harnesses without a harness file without asking")
	return cmd
}
