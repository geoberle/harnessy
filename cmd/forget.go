package cmd

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/geoberle/harnessy/internal/apply"
	"github.com/geoberle/harnessy/internal/plan"
	"github.com/spf13/cobra"
)

func newForgetCommand() *cobra.Command {
	o := &RawOptions{}
	cmd := &cobra.Command{
		Use:   "forget <harness>",
		Short: "Abandon a harness for good by deleting its rollout record",
		Long: `Abandon a harness for good, such as one whose config dir is gone, by
deleting its rollout record, so that no config dir owns the harness
anymore and any config dir can use its name and harness dir. Forget first
copies the record to
~/.local/state/harnessy/backups/records/<harness>.json.<n>, with the lowest
n that no earlier backup holds. It prints what the record owned, or why
the record is unreadable, and removes nothing from the harness dir or
from T3.

Forget refuses a harness that this config dir has a harness file for, or
that has no rollout record. It works from any config dir, since the owner
may be gone.

Forget holds the same exclusive lock on ~/.local/state/harnessy as apply,
and fails right away when another run holds it.`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if name == "." || name != filepath.Base(name) || !filepath.IsLocal(name) {
				return fmt.Errorf("%q is no harness name", name)
			}
			validated, err := o.Validate()
			if err != nil {
				return err
			}
			lock, err := validated.LockStateDir()
			if err != nil {
				return err
			}
			defer lock.Close()
			file := filepath.Join(validated.ConfigDir, "harnesses", name+".yaml")
			// Lstat, like the glob that loads harness files, counts a dangling link.
			_, err = os.Lstat(file)
			if err == nil {
				return fmt.Errorf("config dir %s declares harness %s in %s", validated.ConfigDir, name, file)
			}
			if !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			data, err := apply.Forget(cmd.Context(), validated.StateDir, name)
			if err != nil {
				return err
			}
			record, err := plan.ParseRecord(data)
			if err != nil {
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "forgot harness %s: record unreadable: %s\n", printable(name), printable(err.Error()))
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), forgotten(name, *record, validated.T3Dir))
			return err
		},
	}
	bindOptions(o, cmd)
	return cmd
}

// forgotten describes the deleted rollout record of the harness name: its
// owner and everything it owned, which stays in place.
func forgotten(name string, record plan.Record, t3Dir string) string {
	var b strings.Builder
	owner := "named no owner"
	if len(record.ConfigDir) > 0 {
		owner = "was owned by config dir " + printable(record.ConfigDir)
	}
	fmt.Fprintf(&b, "forgot harness %s: its rollout record %s\n", printable(name), owner)
	var items []string
	for _, link := range record.Links {
		items = append(items, fmt.Sprintf("link %s → %s", printable(filepath.Join(record.Dir, link.Path)), printable(link.Target)))
	}
	for _, f := range record.Files {
		items = append(items, "file "+printable(filepath.Join(record.Dir, f.Path)))
	}
	for _, dir := range record.CopyDirs {
		items = append(items, "dir "+printable(filepath.Join(record.Dir, dir)))
	}
	for _, entry := range record.Entries {
		items = append(items, fmt.Sprintf("entry %s in %s", printable(entryField(entry)), printable(filepath.Join(record.Dir, entry.Path))))
	}
	for _, entry := range record.T3Entries {
		items = append(items, fmt.Sprintf("T3 entry %s in %s", printable(entryField(entry)), printable(filepath.Join(t3Dir, entry.Path))))
	}
	if len(items) == 0 {
		b.WriteString("it owned nothing\n")
		return b.String()
	}
	b.WriteString("left in place:\n")
	for _, item := range items {
		fmt.Fprintf(&b, "  %s\n", item)
	}
	return b.String()
}
