// Package apply performs a planned rollout and writes each harness's
// rollout record last.
package apply

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/go-logr/logr"

	"github.com/geoberle/harnessy/internal/plan"
)

// Run performs the rollout of every harness in p.
func Run(ctx context.Context, p plan.Plan) error {
	logger, err := logr.FromContext(ctx)
	if err != nil {
		return err
	}
	for _, harness := range p.Harnesses {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := runHarness(logger.WithValues("harness", harness.Name), harness); err != nil {
			return fmt.Errorf("harness %s: %w", harness.Name, err)
		}
	}
	return nil
}

func runHarness(logger logr.Logger, harness plan.Harness) error {
	if harness.CreateDir {
		if err := os.MkdirAll(harness.Dir, 0755); err != nil {
			return err
		}
		logger.V(1).Info("created dir", "path", harness.Dir)
	}
	for _, op := range harness.Ops {
		path := filepath.Join(harness.Dir, op.Link.Path)
		switch op.Kind {
		case plan.Create:
			if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
				return err
			}
			if err := os.Symlink(op.Link.Target, path); err != nil {
				return err
			}
			logger.V(1).Info("created link", "path", path, "target", op.Link.Target)
		case plan.Adopt:
			logger.V(1).Info("adopted link", "path", path, "target", op.Link.Target)
		case plan.Remove:
			path = filepath.Join(harness.RemoveDir(), op.Link.Path)
			if err := removeLink(path, op.Link.Target); err != nil {
				return err
			}
			logger.V(1).Info("removed link", "path", path, "target", op.Link.Target)
		case plan.Forget:
			logger.V(1).Info("forgot link", "path", filepath.Join(harness.RemoveDir(), op.Link.Path), "target", op.Link.Target)
		default:
			return fmt.Errorf("unknown operation %q", op.Kind)
		}
	}
	if harness.Teardown {
		if err := os.Remove(harness.RecordPath); err != nil {
			return err
		}
		logger.V(1).Info("deleted rollout record", "path", harness.RecordPath)
		return nil
	}
	return writeRecord(logger, harness.RecordPath, harness.Record)
}

// removeLink deletes an owned link after checking again that it still
// points at the target the rollout record lists, so nothing else is deleted
// in its place. A link already gone needs no removal.
func removeLink(path, owned string) error {
	target, err := os.Readlink(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if target != owned {
		return fmt.Errorf("%s differs from the link to %s in the rollout record", path, owned)
	}
	return os.Remove(path)
}

// writeRecord replaces the stored record atomically, and leaves it
// untouched when nothing changed.
func writeRecord(logger logr.Logger, path string, record plan.Record) error {
	data, err := record.Marshal()
	if err != nil {
		return err
	}
	stored, err := os.ReadFile(path)
	if err == nil && bytes.Equal(stored, data) {
		return nil
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	logger.V(1).Info("wrote rollout record", "path", path)
	return nil
}
