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
	// CreateDir is set when the harness dir does not exist yet.
	CreateDir bool
	Ops       []Op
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
	return p, nil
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
	if record != nil {
		if record.Dir != harness.Dir {
			return Harness{}, fmt.Errorf("dir changed from %s since the last rollout, and removal is not supported yet", record.Dir)
		}
		for _, owned := range record.Links {
			if !slices.ContainsFunc(desired.Links, func(link runtime.Link) bool { return link.Path == owned.Path }) {
				return Harness{}, fmt.Errorf("%s is in the rollout record but no longer declared, and removal is not supported yet", owned.Path)
			}
		}
	}
	planned := Harness{
		Harness:    harness,
		RecordPath: recordPath,
		Record:     Record{Dir: harness.Dir, Links: desired.Links},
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
		if record == nil || !slices.Contains(record.Links, link) {
			planned.Ops = append(planned.Ops, Op{Kind: Adopt, Link: link})
		}
	}
	return planned, nil
}

// Print writes the plan in the form plan and apply show it.
func (p Plan) Print(out io.Writer) error {
	if len(p.Harnesses) == 0 {
		_, err := fmt.Fprintln(out, "no harnesses")
		return err
	}
	for _, harness := range p.Harnesses {
		if _, err := fmt.Fprintf(out, "harness %s: runtime %s, dir %s\n", harness.Name, harness.Runtime, harness.Dir); err != nil {
			return err
		}
		if !harness.CreateDir && len(harness.Ops) == 0 {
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
			if _, err := fmt.Fprintf(out, "  %s link %s -> %s\n", op.Kind, op.Link.Path, op.Link.Target); err != nil {
				return err
			}
		}
	}
	return nil
}
