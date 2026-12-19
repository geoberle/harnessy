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

	"github.com/geoberle/harnessy/internal/native"
	"github.com/geoberle/harnessy/internal/plan"
	"github.com/geoberle/harnessy/internal/runtime"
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
	// A plan with pending skills leaves out what the record owns in their
	// dirs, so storing its record would lose them.
	if len(harness.Pending) > 0 {
		return fmt.Errorf("skill dir %s is pending a fetch of its source", harness.Pending[0])
	}
	if harness.CreateDir {
		if err := os.MkdirAll(harness.Dir, 0755); err != nil {
			return err
		}
		logger.V(1).Info("created dir", "path", harness.Dir)
	}
	// Removals go first, so that a skill switching between link and copy
	// finds its path free.
	for _, op := range harness.Ops {
		if op.Kind == plan.Remove || op.Kind == plan.Forget {
			if err := runLink(logger, harness, op); err != nil {
				return err
			}
		}
	}
	for _, op := range harness.FileOps {
		if op.Kind == plan.Remove || op.Kind == plan.Forget {
			if err := runFile(logger, harness.Dir, harness.RemoveDir(), harness.BackupDir, op); err != nil {
				return err
			}
		}
	}
	for _, op := range harness.DirOps {
		if err := runDir(logger, harness, op); err != nil {
			return err
		}
	}
	for _, op := range harness.Ops {
		if op.Kind != plan.Remove && op.Kind != plan.Forget {
			if err := runLink(logger, harness, op); err != nil {
				return err
			}
		}
	}
	for _, op := range harness.FileOps {
		if op.Kind != plan.Remove && op.Kind != plan.Forget {
			if err := runFile(logger, harness.Dir, harness.RemoveDir(), harness.BackupDir, op); err != nil {
				return err
			}
		}
	}
	if err := runEntries(logger, harness); err != nil {
		return err
	}
	if err := runT3(logger, harness); err != nil {
		return err
	}
	return writeRecord(logger, harness.RecordPath, harness.Record)
}

// runT3 performs the operations on the harness's T3 provider instance:
// the creates and updates of its secret slots first, so that T3 finds the
// slot of each redacted env var its settings file names, then the entries
// in its settings file, and the removals of slots last, once no entry
// names them. Every replaced file is backed up to T3BackupDir. T3 keeps
// its state dir private, so the dirs Harnessy creates there are too.
func runT3(logger logr.Logger, harness plan.Harness) error {
	for _, op := range harness.T3FileOps {
		if op.Kind == plan.Remove || op.Kind == plan.Forget {
			continue
		}
		if op.Kind == plan.Create {
			if err := os.MkdirAll(filepath.Join(harness.T3Dir, filepath.Dir(op.Path)), 0700); err != nil {
				return err
			}
		}
		if err := runFile(logger, harness.T3Dir, harness.T3Dir, harness.T3BackupDir, op); err != nil {
			return err
		}
	}
	if len(harness.T3EntryOps) > 0 {
		if err := os.MkdirAll(filepath.Join(harness.T3Dir, filepath.Dir(runtime.T3SettingsFile)), 0700); err != nil {
			return err
		}
		if err := runFileEntries(logger, harness.T3Dir, runtime.T3SettingsFile, harness.T3BackupDir, harness.T3EntryOps); err != nil {
			return err
		}
	}
	for _, op := range harness.T3FileOps {
		if op.Kind == plan.Remove || op.Kind == plan.Forget {
			if err := runFile(logger, harness.T3Dir, harness.T3Dir, harness.T3BackupDir, op); err != nil {
				return err
			}
		}
	}
	return nil
}

// runEntries performs the entry operations, one native file at a time: it
// reads the file, sets or removes the owned entries, and writes the file
// back with everything else in it kept. A file with nothing to set or
// remove is not written.
func runEntries(logger logr.Logger, harness plan.Harness) error {
	var paths []string
	byPath := map[string][]plan.EntryOp{}
	for _, op := range harness.EntryOps {
		path := filepath.Join(harness.EntryDir(op), op.Entry.Path)
		if _, ok := byPath[path]; !ok {
			paths = append(paths, path)
		}
		byPath[path] = append(byPath[path], op)
	}
	for _, path := range paths {
		ops := byPath[path]
		if err := runFileEntries(logger, harness.EntryDir(ops[0]), ops[0].Entry.Path, harness.BackupDir, ops); err != nil {
			return err
		}
	}
	return nil
}

func runLink(logger logr.Logger, harness plan.Harness, op plan.Op) error {
	path := filepath.Join(harness.Dir, op.Link.Path)
	switch op.Kind {
	case plan.Create:
		if err := plan.RefuseSymlinkedParent(harness.Dir, op.Link.Path); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		if err := os.Symlink(op.Link.Target, path); err != nil {
			return err
		}
		logger.V(1).Info("created link", "path", path, "target", op.Link.Target)
	case plan.Update:
		if err := plan.RefuseSymlinkedParent(harness.Dir, op.Link.Path); err != nil {
			return err
		}
		if err := replaceLink(path, op.Link.Target, op.Owned); err != nil {
			return err
		}
		logger.V(1).Info("updated link", "path", path, "target", op.Link.Target)
	case plan.Adopt:
		if err := plan.RefuseSymlinkedParent(harness.Dir, op.Link.Path); err != nil {
			return err
		}
		target, err := os.Readlink(path)
		if err != nil {
			return err
		}
		if target != op.Link.Target {
			return fmt.Errorf("%s changed since the plan", path)
		}
		if len(op.Hash) > 0 {
			if hash, err := plan.ResolvedHash(path); err != nil || hash != op.Hash {
				return fmt.Errorf("the content %s links to changed since the plan", path)
			}
		}
		logger.V(1).Info("adopted link", "path", path, "target", op.Link.Target)
	case plan.Remove:
		if err := plan.RefuseSymlinkedParent(harness.RemoveDir(), op.Link.Path); err != nil {
			return err
		}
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
	return nil
}

// runFileEntries performs the entry operations on the native file at rel
// below dir, and backs it up to backupDir before it rewrites it.
func runFileEntries(logger logr.Logger, dir, rel, backupDir string, ops []plan.EntryOp) error {
	path := filepath.Join(dir, rel)
	if err := plan.RefuseSymlinkedParent(dir, rel); err != nil {
		return err
	}
	info, err := os.Lstat(path)
	if err == nil && !info.Mode().IsRegular() {
		return fmt.Errorf("%s exists and is not a regular file", path)
	}
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	exists := err == nil
	doc, err := native.Decode(path, existing)
	if err != nil {
		return err
	}
	changed := false
	for _, op := range ops {
		key := native.MatchPath(op.Entry.Key, op.Entry.Match)
		// Check again that each entry is as planned, so nothing written
		// since the plan is overwritten, removed or adopted.
		current, ok, err := native.HashAt(doc, op.Entry.Key, op.Entry.Match)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		changedSincePlan := fmt.Errorf("%s: entry %s changed since the plan", path, key)
		switch op.Kind {
		case plan.Create:
			if ok {
				return changedSincePlan
			}
			if err := native.Set(doc, op.Entry.Key, op.Entry.Match, op.Value); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			changed = true
			logger.V(1).Info("created entry", "path", path, "key", key)
		case plan.Update:
			if !ok || current != op.PlannedHash {
				return changedSincePlan
			}
			if err := native.Set(doc, op.Entry.Key, op.Entry.Match, op.Value); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			changed = true
			logger.V(1).Info("updated entry", "path", path, "key", key)
		case plan.Adopt:
			if !ok || current != op.Entry.Hash {
				return changedSincePlan
			}
			logger.V(1).Info("adopted entry", "path", path, "key", key)
		case plan.Remove:
			if !ok {
				// Already gone since the plan: nothing left to remove.
				logger.V(1).Info("forgot entry", "path", path, "key", key)
				continue
			}
			if current != op.Entry.Hash {
				return changedSincePlan
			}
			native.Delete(doc, op.Entry.Key, op.Entry.Match)
			changed = true
			logger.V(1).Info("removed entry", "path", path, "key", key)
		case plan.Forget:
			logger.V(1).Info("forgot entry", "path", path, "key", key)
		default:
			return fmt.Errorf("unknown operation %q", op.Kind)
		}
	}
	if !changed {
		return nil
	}
	data, err := native.Encode(path, doc)
	if err != nil {
		return err
	}
	// A native file may hold the runtime's credentials, so a new one is
	// private; an existing one keeps its mode.
	perm := fs.FileMode(0600)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if exists {
		if err := backup(logger, backupDir, rel, existing); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	return writeTemp(path, data, perm, func(tmp string) error { return os.Rename(tmp, path) })
}

// runDir removes the dir of a skill copy, whose owned files are gone by
// now, and the empty dirs below it. A file that appeared in it since the
// plan makes the removal fail, so the file stays.
func runDir(logger logr.Logger, harness plan.Harness, op plan.DirOp) error {
	path := filepath.Join(harness.RemoveDir(), op.Path)
	switch op.Kind {
	case plan.Remove:
		if err := plan.RefuseSymlinkedParent(harness.RemoveDir(), op.Path); err != nil {
			return err
		}
		var dirs []string
		err := filepath.WalkDir(path, func(dir string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !entry.IsDir() {
				return fmt.Errorf("%s appeared since the plan", dir)
			}
			dirs = append(dirs, dir)
			return nil
		})
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		// Children come after their parents in walk order.
		for i := len(dirs) - 1; i >= 0; i-- {
			if err := os.Remove(dirs[i]); err != nil {
				return err
			}
		}
		logger.V(1).Info("removed dir", "path", path)
	case plan.Forget:
		logger.V(1).Info("forgot dir", "path", path)
	default:
		return fmt.Errorf("unknown operation %q on dir %s", op.Kind, path)
	}
	return nil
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

// replaceLink points an owned link at target after checking again that it
// still points at the target the rollout record lists. A new link next to
// it is renamed over it, so the path never goes missing; its name starts
// with a dot, so a runtime scanning the dir skips one left by a crash. A
// change between the check and the rename is not caught, as in checkFile.
func replaceLink(path, target, owned string) error {
	current, err := os.Readlink(path)
	if err != nil {
		return err
	}
	if current != owned {
		return fmt.Errorf("%s differs from the link to %s in the rollout record", path, owned)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Remove(tmp.Name()); err != nil {
		return err
	}
	if err := os.Symlink(target, tmp.Name()); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// runFile performs a file operation in dir, or for remove and forget in
// removeDir, backing up a file it replaces to backupDir.
func runFile(logger logr.Logger, dir, removeDir, backupDir string, op plan.FileOp) error {
	path := filepath.Join(dir, op.Path)
	switch op.Kind {
	case plan.Create:
		if err := plan.RefuseSymlinkedParent(dir, op.Path); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			return err
		}
		// Linking the temp file in place fails if anything appeared at
		// path since the plan, so nothing is overwritten.
		err := writeTemp(path, op.Content, op.Mode, func(tmp string) error {
			err := os.Link(tmp, path)
			if errors.Is(err, fs.ErrExist) {
				return fmt.Errorf("%s appeared since the plan", path)
			}
			if err != nil {
				return fmt.Errorf("create %s (the filesystem must support hard links): %w", path, err)
			}
			return nil
		})
		if err != nil {
			return err
		}
		logger.V(1).Info("created file", "path", path)
	case plan.Update:
		if err := plan.RefuseSymlinkedParent(dir, op.Path); err != nil {
			return err
		}
		content, err := checkFile(path, op.Hash)
		if err != nil {
			return err
		}
		if err := backup(logger, backupDir, op.Path, content); err != nil {
			return err
		}
		if err := writeTemp(path, op.Content, op.Mode, func(tmp string) error { return os.Rename(tmp, path) }); err != nil {
			return err
		}
		logger.V(1).Info("updated file", "path", path)
	case plan.Adopt:
		if err := plan.RefuseSymlinkedParent(dir, op.Path); err != nil {
			return err
		}
		if _, err := checkFile(path, op.Hash); err != nil {
			return err
		}
		logger.V(1).Info("adopted file", "path", path)
	case plan.Remove:
		if err := plan.RefuseSymlinkedParent(removeDir, op.Path); err != nil {
			return err
		}
		path = filepath.Join(removeDir, op.Path)
		_, err := checkFile(path, op.Hash)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		logger.V(1).Info("removed file", "path", path)
	case plan.Forget:
		logger.V(1).Info("forgot file", "path", filepath.Join(removeDir, op.Path))
	default:
		return fmt.Errorf("unknown operation %q on file %s", op.Kind, path)
	}
	return nil
}

// checkFile checks again, right before a file is replaced, adopted or
// deleted, that it is still a regular file with the planned content hash,
// so nobody's later edit is lost, and returns its content. The window
// between this check and the write remains.
func checkFile(path, hash string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s changed since the plan", path)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if plan.Hash(content) != hash {
		return nil, fmt.Errorf("%s changed since the plan", path)
	}
	return content, nil
}

// backup keeps content, the bytes of the file at rel below a harness dir
// that is about to be replaced, at rel.<n> below dir, with n the lowest
// number not taken yet, so no earlier backup is overwritten. A backup is
// private, since a native file may hold the runtime's credentials.
func backup(logger logr.Logger, dir, rel string, content []byte) error {
	base := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(base), 0755); err != nil {
		return err
	}
	for n := 1; ; n++ {
		path := fmt.Sprintf("%s.%d", base, n)
		file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		if _, err := file.Write(content); err != nil {
			file.Close()
			return err
		}
		if err := file.Sync(); err != nil {
			file.Close()
			return err
		}
		if err := file.Close(); err != nil {
			return err
		}
		logger.V(1).Info("backed up file", "path", path)
		return nil
	}
}

// writeTemp writes data to a synced temp file next to path, with mode, and
// hands it to place, which moves it to path. The temp file is removed
// afterwards if it is still there; one left by a crash keeps a random
// suffix after the extension, so no runtime loads it.
func writeTemp(path string, data []byte, mode os.FileMode, place func(tmp string) error) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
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
	return place(tmp.Name())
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
	if err := writeTemp(path, data, 0600, func(tmp string) error { return os.Rename(tmp, path) }); err != nil {
		return err
	}
	logger.V(1).Info("wrote rollout record", "path", path)
	return nil
}
