// Package plan compares each harness's desired state with the filesystem and
// its rollout record, and produces the operations a rollout performs.
package plan

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/geoberle/harnessy/internal/config"
	"github.com/geoberle/harnessy/internal/runtime"
)

// Plan holds the planned rollout of every harness, sorted by name.
type Plan struct {
	Harnesses []Harness
}

// Harness is the planned rollout of one harness.
type Harness struct {
	config.Harness
	// Teardown is set when the harness has a rollout record but no harness
	// file: its operations remove what the record lists, and the record is
	// deleted instead of stored.
	Teardown bool
	// CreateDir is set when the harness dir does not exist yet.
	CreateDir bool
	// PreviousDir is the dir of the last rollout when the harness dir moved
	// since; remove operations act on it instead of Dir.
	PreviousDir string
	Ops         []Op
	// RecordPath and Record are the rollout record to store once the
	// rollout succeeded.
	RecordPath string
	Record     Record
}

// Kind is what an operation does to its link.
type Kind string

const (
	// Create makes a link that does not exist yet.
	Create Kind = "create"
	// Adopt takes an identical link Harnessy does not own into the record.
	Adopt Kind = "adopt"
	// Remove deletes an owned link that is no longer declared.
	Remove Kind = "remove"
	// Forget drops an owned link that is already gone from the record.
	Forget Kind = "forget"
)

// Op is one operation on a link in a harness dir.
type Op struct {
	Kind Kind
	Link runtime.Link
}

// Make plans the rollout of every harness in cfg, keeping rollout records
// under stateDir.
func Make(cfg config.Config, stateDir string) (Plan, error) {
	var p Plan
	for _, harness := range cfg.Harnesses {
		planned, err := makeHarness(harness, cfg.Catalog, stateDir)
		if err != nil {
			return Plan{}, fmt.Errorf("harness %s: %w", harness.Name, err)
		}
		p.Harnesses = append(p.Harnesses, planned)
	}
	records, err := filepath.Glob(filepath.Join(stateDir, "records", "*.json"))
	if err != nil {
		return Plan{}, err
	}
	for _, recordPath := range records {
		name := strings.TrimSuffix(filepath.Base(recordPath), ".json")
		if slices.ContainsFunc(cfg.Harnesses, func(harness config.Harness) bool { return harness.Name == name }) {
			continue
		}
		planned, err := makeTeardown(name, recordPath)
		if err != nil {
			return Plan{}, fmt.Errorf("harness %s: %w", name, err)
		}
		p.Harnesses = append(p.Harnesses, planned)
	}
	slices.SortFunc(p.Harnesses, func(a, b Harness) int { return strings.Compare(a.Name, b.Name) })
	// A link another harness now declares in the same dir, as after a
	// harness file was renamed, is handed over: that harness adopts or
	// keeps it, so it is neither removed nor forgotten here.
	for i := range p.Harnesses {
		removing := &p.Harnesses[i]
		for _, other := range p.Harnesses {
			if other.Name == removing.Name || other.Teardown || other.Dir != removing.RemoveDir() {
				continue
			}
			removing.Ops = slices.DeleteFunc(removing.Ops, func(op Op) bool {
				return (op.Kind == Remove || op.Kind == Forget) && slices.Contains(other.Record.Links, op.Link)
			})
		}
	}
	return p, nil
}

// makeTeardown plans removing everything the rollout record of a harness
// without harness file lists, and then the record itself. The harness dir
// and anything Harnessy does not own stay.
func makeTeardown(name, recordPath string) (Harness, error) {
	record, err := loadRecord(recordPath)
	if err != nil {
		return Harness{}, fmt.Errorf("rollout record %s: %w", recordPath, err)
	}
	if record == nil {
		return Harness{}, fmt.Errorf("rollout record %s disappeared while planning", recordPath)
	}
	ops, err := removals(record.Dir, record.Links)
	if err != nil {
		return Harness{}, err
	}
	return Harness{
		Harness:    config.Harness{Name: name, Dir: record.Dir},
		Teardown:   true,
		Ops:        ops,
		RecordPath: recordPath,
	}, nil
}

func makeHarness(harness config.Harness, catalog config.Catalog, stateDir string) (Harness, error) {
	desired, err := runtime.Desired(harness, catalog)
	if err != nil {
		return Harness{}, err
	}
	recordPath := filepath.Join(stateDir, "records", harness.Name+".json")
	record, err := loadRecord(recordPath)
	if err != nil {
		return Harness{}, fmt.Errorf("rollout record %s: %w", recordPath, err)
	}
	planned := Harness{
		Harness:    harness,
		RecordPath: recordPath,
		Record:     Record{Dir: harness.Dir, Links: desired.Links},
	}
	if record != nil && record.Dir != harness.Dir && !sameDir(record.Dir, harness.Dir) {
		planned.PreviousDir = record.Dir
	}
	if _, err := os.Lstat(harness.Dir); errors.Is(err, fs.ErrNotExist) {
		planned.CreateDir = true
	} else if err != nil {
		return Harness{}, err
	}
	for _, link := range desired.Links {
		path := filepath.Join(harness.Dir, link.Path)
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			planned.Ops = append(planned.Ops, Op{Kind: Create, Link: link})
			continue
		}
		if err != nil {
			return Harness{}, err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return Harness{}, fmt.Errorf("%s exists and differs from the link to %s", path, link.Target)
		}
		target, err := os.Readlink(path)
		if err != nil {
			return Harness{}, err
		}
		if target != link.Target {
			return Harness{}, fmt.Errorf("%s exists and differs from the link to %s", path, link.Target)
		}
		if record == nil || len(planned.PreviousDir) > 0 || !slices.Contains(record.Links, link) {
			planned.Ops = append(planned.Ops, Op{Kind: Adopt, Link: link})
		}
	}
	if record != nil {
		var undeclared []runtime.Link
		for _, owned := range record.Links {
			if len(planned.PreviousDir) > 0 || !slices.ContainsFunc(desired.Links, func(link runtime.Link) bool { return link.Path == owned.Path }) {
				undeclared = append(undeclared, owned)
			}
		}
		ops, err := removals(record.Dir, undeclared)
		if err != nil {
			return Harness{}, err
		}
		planned.Ops = append(planned.Ops, ops...)
	}
	return planned, nil
}

// sameDir reports whether a and b both exist and are the same dir, reached
// through different paths.
func sameDir(a, b string) bool {
	aInfo, err := os.Stat(a)
	if err != nil {
		return false
	}
	bInfo, err := os.Stat(b)
	if err != nil {
		return false
	}
	return os.SameFile(aInfo, bInfo)
}

// removals plans removing the owned links from dir: remove for those still
// there, forget for those already gone. An owned link that changed since
// the rollout that recorded it is an error, since Harnessy no longer knows
// whose it is.
func removals(dir string, owned []runtime.Link) ([]Op, error) {
	var ops []Op
	for _, link := range owned {
		path := filepath.Join(dir, link.Path)
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			ops = append(ops, Op{Kind: Forget, Link: link})
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return nil, fmt.Errorf("%s differs from the link to %s in the rollout record", path, link.Target)
		}
		target, err := os.Readlink(path)
		if err != nil {
			return nil, err
		}
		if target != link.Target {
			return nil, fmt.Errorf("%s differs from the link to %s in the rollout record", path, link.Target)
		}
		ops = append(ops, Op{Kind: Remove, Link: link})
	}
	return ops, nil
}

// RemoveDir is the dir remove operations act on.
func (h Harness) RemoveDir() string {
	if len(h.PreviousDir) > 0 {
		return h.PreviousDir
	}
	return h.Dir
}

// Print writes the plan in the form plan and apply show it.
func (p Plan) Print(out io.Writer) error {
	if len(p.Harnesses) == 0 {
		_, err := fmt.Fprintln(out, "no harnesses")
		return err
	}
	for _, harness := range p.Harnesses {
		if harness.Teardown {
			if _, err := fmt.Fprintf(out, "harness %s: tear down, dir %s\n", harness.Name, harness.Dir); err != nil {
				return err
			}
		} else if _, err := fmt.Fprintf(out, "harness %s: runtime %s, dir %s\n", harness.Name, harness.Runtime, harness.Dir); err != nil {
			return err
		}
		if !harness.Teardown && !harness.CreateDir && len(harness.Ops) == 0 {
			if _, err := fmt.Fprintln(out, "  no changes"); err != nil {
				return err
			}
			continue
		}
		if harness.CreateDir {
			if _, err := fmt.Fprintln(out, "  create dir"); err != nil {
				return err
			}
		}
		for _, op := range harness.Ops {
			path := op.Link.Path
			if (op.Kind == Remove || op.Kind == Forget) && len(harness.PreviousDir) > 0 {
				path = filepath.Join(harness.PreviousDir, path)
			}
			if _, err := fmt.Fprintf(out, "  %s link %s -> %s\n", op.Kind, path, op.Link.Target); err != nil {
				return err
			}
		}
		if harness.Teardown {
			if _, err := fmt.Fprintln(out, "  delete rollout record"); err != nil {
				return err
			}
		}
	}
	return nil
}
