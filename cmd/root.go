// Package cmd holds the harnessy CLI commands.
package cmd

import (
	"fmt"

	"github.com/go-logr/logr"
	"github.com/go-logr/logr/funcr"
	"github.com/spf13/cobra"
)

// NewCommand returns the harnessy root command. It puts a logr logger,
// writing to the command's stderr, into the context of every subcommand.
func NewCommand() *cobra.Command {
	var verbosity int
	cmd := &cobra.Command{
		Use:           "harnessy",
		Short:         "Roll out declared harnesses to their runtimes",
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			stderr := cmd.ErrOrStderr()
			logger := funcr.New(func(prefix, args string) {
				if len(prefix) > 0 {
					args = prefix + " " + args
				}
				fmt.Fprintln(stderr, args)
			}, funcr.Options{Verbosity: verbosity})
			cmd.SetContext(logr.NewContext(cmd.Context(), logger))
		},
	}
	cmd.PersistentFlags().IntVarP(&verbosity, "verbosity", "v", 0, "Log verbosity")
	cmd.AddCommand(
		newCheckCommand(),
		newPlanCommand(),
		newApplyCommand(),
		newTransferCommand(),
		newForgetCommand(),
		newStartCommand(),
		newUpdateCommand(),
		newImportCommand(),
	)
	cmd.CompletionOptions.HiddenDefaultCmd = true
	return cmd
}
