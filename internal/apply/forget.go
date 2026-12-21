package apply

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/go-logr/logr"

	"github.com/geoberle/harnessy/internal/plan"
)

// Forget deletes the rollout record of the harness name below stateDir,
// after it backed the record up byte for byte to
// backups/records/<name>.json.<n> below stateDir. It returns the bytes of
// the deleted record, which need not parse: forget is how an unreadable
// record goes away. Nothing the record owned is touched. name must be a
// plain file name, which keeps the record path inside the records dir.
func Forget(ctx context.Context, stateDir, name string) ([]byte, error) {
	logger, err := logr.FromContext(ctx)
	if err != nil {
		return nil, err
	}
	path := plan.RecordPath(stateDir, name)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("harness %s has no rollout record", name)
	}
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
	return data, nil
}
