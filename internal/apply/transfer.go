package apply

import (
	"context"
	"fmt"

	"github.com/go-logr/logr"

	"github.com/geoberle/harnessy/internal/plan"
)

// Transfer makes configDir the owner of the rollout record of the harness
// name below stateDir, keeping everything the record owns. It returns the
// previous owner, empty when the record named none, and whether the owner
// changed: a record configDir owns already, through any path, is left
// untouched. name must be a harness configDir declares, which keeps the
// record path inside the records dir.
func Transfer(ctx context.Context, stateDir, name, configDir string) (string, bool, error) {
	logger, err := logr.FromContext(ctx)
	if err != nil {
		return "", false, err
	}
	path := plan.RecordPath(stateDir, name)
	record, err := plan.LoadRecord(path)
	if err != nil {
		return "", false, fmt.Errorf("rollout record %s: %w", path, err)
	}
	if record == nil {
		return "", false, fmt.Errorf("harness %s has no rollout record", name)
	}
	previous := record.ConfigDir
	if len(previous) > 0 && record.OwnedBy(configDir) {
		return previous, false, nil
	}
	record.ConfigDir = configDir
	if err := writeRecord(logger.WithValues("harness", name), path, *record); err != nil {
		return "", false, err
	}
	return previous, true, nil
}
