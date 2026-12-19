package cmd

import (
	"context"
	"fmt"
	"io"

	"github.com/geoberle/harnessy/internal/source"
	"github.com/spf13/cobra"
)

func newUpdateCommand() *cobra.Command {
	o := &RawOptions{}
	cmd := &cobra.Command{
		Use:   "update [repo]",
		Short: "Move sources to upstream HEAD, or lock their refs, and refresh the lock",
		Long: `Move the source declared for repo, exactly as catalog/sources.yaml writes
it, or every source, to upstream HEAD: the default branch's current commit,
written as a full commit SHA. update rewrites the ref in sources.yaml and
the source's entry in harnessy.lock, and prints the upstream diff of the
declared paths since the commit the lock pinned.

With --lock-only, update keeps each ref, locks the commit it resolves to and
prints no diff. That creates the lock for a hand-written sources.yaml, and
refreshes an entry gone stale after editing a source's ref or paths. A tag
that moved away from the commit the lock pins for it fails.

update fetches into the source cache, and writes nothing to the config dir
unless every source fetches and each declared path is a dir at its new
commit. It rolls out nothing: review with harnessy plan, then run harnessy
apply.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 1 {
				o.Repo = args[0]
			}
			validated, err := o.Validate()
			if err != nil {
				return err
			}
			return validated.Update(cmd.Context(), cmd.OutOrStdout())
		},
	}
	bindOptions(o, cmd)
	cmd.Flags().BoolVar(&o.LockOnly, "lock-only", o.LockOnly, "Lock the commit each ref resolves to instead of moving the ref")
	return cmd
}

// Update pins the sources anew and reports each one, with the upstream diff
// when its commit moved.
func (o *ValidatedOptions) Update(ctx context.Context, out io.Writer) error {
	updated, err := source.Update(ctx, o.ConfigDir, o.Store, o.Repo, o.LockOnly)
	if err != nil {
		return err
	}
	if len(updated) == 0 {
		_, err := fmt.Fprintln(out, "no sources")
		return err
	}
	for _, u := range updated {
		var line string
		switch {
		case o.LockOnly:
			line = fmt.Sprintf("source %s: locked ref %s at commit %s\n", u.Source.Repo, u.Source.Ref, u.Source.Commit)
		case u.Source.Ref == u.OldRef:
			line = fmt.Sprintf("source %s: ref %s is upstream HEAD\n", u.Source.Repo, u.Source.Ref)
		default:
			line = fmt.Sprintf("source %s: ref %s -> %s\n", u.Source.Repo, u.OldRef, u.Source.Ref)
		}
		if len(u.Diff) > 0 {
			line += u.Diff + "\n"
		}
		if _, err := io.WriteString(out, line); err != nil {
			return err
		}
	}
	return nil
}
