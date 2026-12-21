package apply

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/go-logr/logr"

	"github.com/geoberle/harnessy/internal/plan"
)

// Forget deletes the rollout record of the harness name below stateDir,
// after it backed the record up byte for byte to
// backups/records/<name>.json.<n> below stateDir. It returns the deleted
// record, so the caller can show what it owned; nothing it owned is
// touched. name must be a plain file name, which keeps the record path
// inside the records dir.
func Forget(ctx context.Context, stateDir, name string) (*plan.Record, error) {
	logger, err := logr.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	path := plan.RecordPath(stateDir, name)
	record, err := plan.LoadRecord(path)
	if err != nil {
		return nil, fmt.Errorf("rollout record %s: %w", path, err)
	}
	if record == nil {
		return nil, fmt.Errorf("harness %s has no rollout record", name)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	logger = logger.WithValues("harness", name)
	if err := backup(logger, filepath.Join(stateDir, "backups"), filepath.Join("records", name+".json"), data); err != nil {
		return nil, err
	}
	if err := os.Remove(path); err != nil {
		return nil, err
	}
	logger.V(1).Info("deleted rollout record", "path", path)
	return record, nil
}
