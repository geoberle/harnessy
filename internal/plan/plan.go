// Package plan compares each harness's desired state with the filesystem and
// its rollout record, and produces the operations a rollout performs.
package plan

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/geoberle/harnessy/internal/config"
	"github.com/geoberle/harnessy/internal/native"
	"github.com/geoberle/harnessy/internal/runtime"
	"github.com/geoberle/harnessy/internal/source"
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
	// PreviousDir is the dir of the last rollout when the harness dir moved
	// since; remove operations act on it instead of Dir.
	PreviousDir string
	Ops         []Op
	FileOps     []FileOp
	DirOps      []DirOp
	// Rewritten reports the skills copied with ${CLAUDE_PLUGIN_ROOT}
	// rewritten.
	Rewritten []runtime.RewrittenSkill
	// Pending lists the skill dirs of source skills the cache does not
	// hold yet; apply fetches them before it plans.
	Pending []string
	// Dropped reports the agent fields the runtime's conversion leaves out.
	Dropped []runtime.DroppedFields
	// EntryOps are the operations on entries in native files.
	EntryOps []EntryOp
	// BackupDir keeps a copy of every existing file the rollout replaces,
	// at its path relative to the harness dir.
	BackupDir string
	// T3Dir is T3 Code's state dir, which T3EntryOps and T3FileOps act on:
	// the entries in its settings file and its secret slots.
	T3Dir      string
	T3EntryOps []EntryOp
	T3FileOps  []FileOp
	// T3BackupDir keeps a copy of every existing file in T3Dir the
	// rollout replaces, at its path relative to T3Dir.
	T3BackupDir string
	// RecordPath and Record are the rollout record to store once the
	// rollout succeeded.
	RecordPath string
	Record     Record
}

// Kind is what an operation does to its link, file or entry.
type Kind string

const (
	// Create makes a link, file or entry that does not exist yet.
	Create Kind = "create"
	// Update replaces the content of an owned file or the target of an
	// owned link that is unchanged since the last rollout, or the value of
	// an owned entry.
	Update Kind = "update"
	// Adopt takes an identical link, file or entry Harnessy does not own into the
	// record.
	Adopt Kind = "adopt"
	// Remove deletes an owned link, file or entry that is no longer declared.
	Remove Kind = "remove"
	// Forget drops an owned link, file or entry that is already gone from the
	// record.
	Forget Kind = "forget"
)

// Op is one operation on a link in a harness dir.
type Op struct {
	Kind Kind
	Link runtime.Link
	// Owned is the target the rollout record lists, which the link must
	// still have on disk when update replaces it.
	Owned string
	// Hash is set on the adopt of a link whose target differs from the
	// declared one but resolves to identical content: the ResolvedHash the
	// link must still have when adopt acts on it. An update to the declared
	// target follows it.
	Hash string
}

// FileOp is one operation on a file Harnessy generates in a harness dir.
type FileOp struct {
	Kind Kind
	// Path is relative to the harness dir.
	Path string
	// Content and Mode are what create and update write.
	Content []byte
	Mode    fs.FileMode
	// Hash is the content hash the file must still have on disk when
	// update, adopt or remove acts on it.
	Hash string
}

// EntryOp is one operation on an entry in a native file of a harness.
type EntryOp struct {
	Kind Kind
	// Entry is the declared entry for create, update and adopt, and the
	// owned one for remove and forget.
	Entry EntryRecord
	// Value is what create and update write.
	Value any
	// Current is the value in the file when the plan was made, for update,
	// adopt and remove.
	Current any
	// Reset marks the update of an owned entry changed since the last
	// rollout, which plan shows as such.
	Reset bool
	// Secret marks the update of a secret env var, whose current value plan
	// doesn't show.
	Secret bool
	// PlannedHash is the content hash the entry must still have when update
	// acts on it.
	PlannedHash string
	// Null marks the remove or forget of a key declared null, which acts
	// on the harness dir even after a move.
	Null bool
}

// DirOp is one operation on the dir of a rewritten skill's copy that is no
// longer one: remove once its owned files are gone, or forget when it is
// gone already or holds anything else, which stays.
type DirOp struct {
	Kind Kind
	// Path is relative to the harness dir.
	Path string
}

// Make plans the rollout of every harness in cfg, keeping rollout records
// under stateDir and registering harnesses in the T3 Code state dir t3Dir.
// configDir owns the records the plan stores; a rollout record without a
// harness file is ignored, except that no harness may share a dir with one
// another config dir owns.
func Make(cfg config.Config, configDir, stateDir, t3Dir string) (Plan, error) {
	recordPaths, err := filepath.Glob(filepath.Join(stateDir, "records", "*.json"))
	if err != nil {
		return Plan{}, err
	}
	var p Plan
	for _, harness := range cfg.Harnesses {
		if err := checkForeignDir(harness, recordPaths, configDir); err != nil {
			return Plan{}, fmt.Errorf("harness %s: %w", harness.Name, err)
		}
		planned, err := makeHarness(harness, cfg.Catalog, configDir, stateDir, t3Dir)
		if err != nil {
			return Plan{}, fmt.Errorf("harness %s: %w", harness.Name, err)
		}
		p.Harnesses = append(p.Harnesses, planned)
	}
	slices.SortFunc(p.Harnesses, func(a, b Harness) int { return strings.Compare(a.Name, b.Name) })
	return p, nil
}

// checkForeignDir refuses a harness whose dir is the dir of another
// harness's rollout record that another config dir owns, so that a scratch
// config never adopts or removes what the real one rolled out.
func checkForeignDir(harness config.Harness, recordPaths []string, configDir string) error {
	for _, recordPath := range recordPaths {
		name := strings.TrimSuffix(filepath.Base(recordPath), ".json")
		if name == harness.Name {
			continue
		}
		record, err := loadRecord(recordPath)
		if err != nil {
			return fmt.Errorf("rollout record %s: %w", recordPath, err)
		}
		if record == nil || len(record.ConfigDir) == 0 || record.ConfigDir == configDir || sameDir(record.ConfigDir, configDir) {
			continue
		}
		if record.Dir == harness.Dir || sameDir(record.Dir, harness.Dir) {
			return fmt.Errorf("dir %s is the dir of harness %s, owned by config dir %s", harness.Dir, name, record.ConfigDir)
		}
	}
	return nil
}

func makeHarness(harness config.Harness, catalog config.Catalog, configDir, stateDir, t3Dir string) (Harness, error) {
	desired, err := runtime.Desired(harness, catalog)
	if err != nil {
		return Harness{}, err
	}
	recordPath := filepath.Join(stateDir, "records", harness.Name+".json")
	record, err := loadRecord(recordPath)
	if err != nil {
		return Harness{}, fmt.Errorf("rollout record %s: %w", recordPath, err)
	}
	// A record without an owner predates owners and belongs to configDir.
	if record != nil && len(record.ConfigDir) > 0 && record.ConfigDir != configDir && !sameDir(record.ConfigDir, configDir) {
		return Harness{}, fmt.Errorf("rollout record %s is owned by config dir %s, not %s", recordPath, record.ConfigDir, configDir)
	}
	planned := Harness{
		Harness:     harness,
		Rewritten:   desired.Rewritten,
		Pending:     desired.Pending,
		Dropped:     desired.Dropped,
		BackupDir:   filepath.Join(stateDir, "backups", harness.Name),
		T3Dir:       t3Dir,
		T3BackupDir: filepath.Join(stateDir, "t3", "backups"),
		RecordPath:  recordPath,
		Record:      Record{ConfigDir: configDir, Dir: harness.Dir, Links: desired.Links, CopyDirs: desired.CopyDirs},
	}
	if record != nil && record.Dir != harness.Dir && !sameDir(record.Dir, harness.Dir) {
		planned.PreviousDir = record.Dir
	}
	// What the record owns in a pending skill dir is left out of the plan:
	// what the skill becomes is unknown until apply fetched it, and
	// package apply refuses a plan with pending skills.
	if record != nil && len(planned.PreviousDir) == 0 && len(desired.Pending) > 0 {
		pending := func(path string) bool {
			return slices.ContainsFunc(desired.Pending, func(dir string) bool { return under(path, dir) })
		}
		kept := *record
		kept.Links = slices.DeleteFunc(slices.Clone(record.Links), func(link runtime.Link) bool { return pending(link.Path) })
		kept.Files = slices.DeleteFunc(slices.Clone(record.Files), func(file FileRecord) bool { return pending(file.Path) })
		kept.CopyDirs = slices.DeleteFunc(slices.Clone(record.CopyDirs), pending)
		record = &kept
	}
	if _, err := os.Lstat(harness.Dir); errors.Is(err, fs.ErrNotExist) {
		planned.CreateDir = true
	} else if err != nil {
		return Harness{}, err
	}
	for _, link := range desired.Links {
		path := filepath.Join(harness.Dir, link.Path)
		if err := RefuseSymlinkedParent(harness.Dir, link.Path); err != nil {
			return Harness{}, err
		}
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) {
			planned.Ops = append(planned.Ops, Op{Kind: Create, Link: link})
			continue
		}
		if err != nil {
			return Harness{}, err
		}
		if info.IsDir() && record != nil && len(planned.PreviousDir) == 0 && slices.Contains(record.CopyDirs, link.Path) {
			// The copy of a skill that is linked again: it goes first.
			copyOnly, err := holdsOnly(harness.Dir, link.Path, record.Files)
			if err != nil {
				return Harness{}, err
			}
			if !copyOnly {
				return Harness{}, fmt.Errorf("%s holds files Harnessy doesn't own next to the skill's copy, so the link to %s can't replace it", path, link.Target)
			}
			planned.Ops = append(planned.Ops, Op{Kind: Create, Link: link})
			continue
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return Harness{}, fmt.Errorf("%s exists and differs from the link to %s", path, link.Target)
		}
		target, err := os.Readlink(path)
		if err != nil {
			return Harness{}, err
		}
		if target != link.Target {
			// An owned link unchanged since the last rollout, such as one
			// into the checkout of a source's previous commit, is updated.
			if record != nil && len(planned.PreviousDir) == 0 && slices.Contains(record.Links, runtime.Link{Path: link.Path, Target: target}) {
				planned.Ops = append(planned.Ops, Op{Kind: Update, Link: link, Owned: target})
				continue
			}
			// An unowned link to identical content elsewhere, such as one
			// another tool made, is adopted and then pointed at the
			// declared target.
			if hash, ok := identicalContent(path, link.Target); ok {
				planned.Ops = append(planned.Ops,
					Op{Kind: Adopt, Link: runtime.Link{Path: link.Path, Target: target}, Hash: hash},
					Op{Kind: Update, Link: link, Owned: target})
				continue
			}
			return Harness{}, fmt.Errorf("%s exists and differs from the link to %s", path, link.Target)
		}
		if record == nil || len(planned.PreviousDir) > 0 || !slices.Contains(record.Links, link) {
			planned.Ops = append(planned.Ops, Op{Kind: Adopt, Link: link})
		}
	}
	if record != nil {
		var undeclared []runtime.Link
		for _, owned := range record.Links {
			if len(planned.PreviousDir) == 0 && slices.ContainsFunc(desired.Links, func(link runtime.Link) bool { return link.Path == owned.Path }) {
				continue
			}
			// A link already replaced by the dir of its skill's copy, as by
			// an interrupted rollout, is gone.
			if len(planned.PreviousDir) == 0 && slices.Contains(desired.CopyDirs, owned.Path) {
				if info, err := os.Lstat(filepath.Join(harness.Dir, owned.Path)); err == nil && info.IsDir() {
					planned.Ops = append(planned.Ops, Op{Kind: Forget, Link: owned})
					continue
				}
			}
			undeclared = append(undeclared, owned)
		}
		ops, err := removals(record.Dir, undeclared)
		if err != nil {
			return Harness{}, err
		}
		planned.Ops = append(planned.Ops, ops...)
	}
	for _, file := range desired.Files {
		planned.Record.Files = append(planned.Record.Files, FileRecord{Path: file.Path, Hash: Hash(file.Content)})
		var owned *FileRecord
		if record != nil && len(planned.PreviousDir) == 0 {
			if i := slices.IndexFunc(record.Files, func(f FileRecord) bool { return f.Path == file.Path }); i >= 0 {
				owned = &record.Files[i]
			}
		}
		parent, err := SymlinkedParent(harness.Dir, file.Path)
		if err != nil {
			return Harness{}, err
		}
		var op *FileOp
		switch {
		case len(parent) > 0 && record != nil && len(planned.PreviousDir) == 0 && slices.ContainsFunc(record.Links, func(link runtime.Link) bool {
			return link.Path == parent && !slices.Contains(desired.Links, link)
		}):
			// A file of a skill that is copied now, not linked: its owned
			// link goes first.
			op = &FileOp{Kind: Create, Path: file.Path, Content: file.Content, Mode: file.Mode}
		case len(parent) > 0:
			return Harness{}, symlinkedParentError(harness.Dir, parent)
		default:
			if op, err = planFile(harness.Dir, file, owned); err != nil {
				return Harness{}, err
			}
		}
		if op != nil {
			planned.FileOps = append(planned.FileOps, *op)
		}
	}
	if record != nil {
		var undeclared []FileRecord
		for _, owned := range record.Files {
			if len(planned.PreviousDir) > 0 || !slices.ContainsFunc(desired.Files, func(file runtime.File) bool { return file.Path == owned.Path }) {
				undeclared = append(undeclared, owned)
			}
		}
		fileOps, err := fileRemovals(record.Dir, undeclared)
		if err != nil {
			return Harness{}, err
		}
		planned.FileOps = append(planned.FileOps, fileOps...)
		var undeclaredDirs []string
		for _, dir := range record.CopyDirs {
			if len(planned.PreviousDir) > 0 || !slices.Contains(desired.CopyDirs, dir) {
				undeclaredDirs = append(undeclaredDirs, dir)
			}
		}
		dirOps, err := dirRemovals(record.Dir, undeclaredDirs, record.Files)
		if err != nil {
			return Harness{}, err
		}
		planned.DirOps = dirOps
	}
	if record == nil {
		record = &Record{}
	}
	if planned.EntryOps, planned.Record.Entries, err = planEntries(harness.Dir, desired.Entries, record.Entries, len(planned.PreviousDir) > 0, planned.RemoveDir()); err != nil {
		return Harness{}, err
	}
	if err := planT3(&planned, desired, record); err != nil {
		return Harness{}, err
	}
	return planned, nil
}

// planT3 plans the harness's T3 provider instance: its entries in T3's
// settings file and its secret slots, which a moved harness dir leaves
// owned. A harness without a t3 block forgets its instance, which stays in
// T3 as it is, as does the slot of an env var it no longer declares; the
// slot of one that is no longer read from a file is removed.
func planT3(planned *Harness, desired runtime.State, record *Record) error {
	if planned.T3 == nil {
		for _, entry := range record.T3Entries {
			planned.T3EntryOps = append(planned.T3EntryOps, EntryOp{Kind: Forget, Entry: entry})
		}
		for _, file := range record.T3Files {
			planned.T3FileOps = append(planned.T3FileOps, FileOp{Kind: Forget, Path: file.Path, Hash: file.Hash})
		}
		return nil
	}
	var err error
	if planned.T3EntryOps, planned.Record.T3Entries, err = planEntries(planned.T3Dir, desired.T3Entries, record.T3Entries, false, planned.T3Dir); err != nil {
		return err
	}
	for _, file := range desired.T3Files {
		planned.Record.T3Files = append(planned.Record.T3Files, FileRecord{Path: file.Path, Hash: Hash(file.Content)})
		var owned *FileRecord
		if i := slices.IndexFunc(record.T3Files, func(f FileRecord) bool { return f.Path == file.Path }); i >= 0 {
			owned = &record.T3Files[i]
		}
		if err := RefuseSymlinkedParent(planned.T3Dir, file.Path); err != nil {
			return err
		}
		// T3 keeps its secrets dir private; a slot in a dir others can
		// read would not be.
		dir := filepath.Join(planned.T3Dir, filepath.Dir(file.Path))
		if info, err := os.Lstat(dir); err == nil && info.Mode().Perm()&0077 != 0 {
			return fmt.Errorf("%s has mode %04o and is open to group or others, want 0700", dir, info.Mode().Perm())
		} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		op, err := planFile(planned.T3Dir, file, owned)
		if err != nil {
			return err
		}
		if op != nil {
			planned.T3FileOps = append(planned.T3FileOps, *op)
		}
	}
	var nowLiteral []FileRecord
	for _, owned := range record.T3Files {
		if slices.ContainsFunc(desired.T3Files, func(file runtime.File) bool { return file.Path == owned.Path }) {
			continue
		}
		if slices.ContainsFunc(planned.Env, func(env config.EnvVar) bool { return runtime.T3SecretSlot(planned.Name, env.Name) == owned.Path }) {
			nowLiteral = append(nowLiteral, owned)
			continue
		}
		planned.T3FileOps = append(planned.T3FileOps, FileOp{Kind: Forget, Path: owned.Path, Hash: owned.Hash})
	}
	ops, err := fileRemovals(planned.T3Dir, nowLiteral)
	if err != nil {
		return err
	}
	planned.T3FileOps = append(planned.T3FileOps, ops...)
	return nil
}

// dirRemovals plans removing the owned dirs of skill copies from root:
// remove for those holding only owned files, which are removed first, and
// empty dirs; forget for those already gone or holding anything else.
func dirRemovals(root string, owned []string, files []FileRecord) ([]DirOp, error) {
	var ops []DirOp
	for _, dir := range owned {
		copyOnly, err := holdsOnly(root, dir, files)
		if err != nil {
			return nil, err
		}
		kind := Forget
		if copyOnly {
			kind = Remove
		}
		ops = append(ops, DirOp{Kind: kind, Path: dir})
	}
	return ops, nil
}

// errForeign stops the walk of holdsOnly at the first entry it doesn't own.
var errForeign = errors.New("foreign entry")

// holdsOnly reports whether dir, relative to root, is a dir that holds
// nothing but dirs and the given files.
func holdsOnly(root, dir string, files []FileRecord) (bool, error) {
	if _, err := os.Lstat(filepath.Join(root, dir)); errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if parent, err := SymlinkedParent(root, dir); err != nil || len(parent) > 0 {
		return false, err
	}
	err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() || !slices.ContainsFunc(files, func(file FileRecord) bool { return file.Path == rel }) {
			return errForeign
		}
		return nil
	})
	if errors.Is(err, errForeign) {
		return false, nil
	}
	return err == nil, err
}

// SymlinkedParent returns the first dir on the way from root to rel, both
// excluded and rel relative to root, that is a symlink, or "" when there is
// none: a write to rel would go through it, possibly outside root.
func SymlinkedParent(root, rel string) (string, error) {
	var dirs []string
	for dir := filepath.Dir(rel); dir != "."; dir = filepath.Dir(dir) {
		dirs = append(dirs, dir)
	}
	for i := len(dirs) - 1; i >= 0; i-- {
		info, err := os.Lstat(filepath.Join(root, dirs[i]))
		if errors.Is(err, fs.ErrNotExist) {
			return "", nil
		}
		if err != nil {
			return "", err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return dirs[i], nil
		}
	}
	return "", nil
}

// identicalContent reports whether the link at path resolves to content
// identical to target, with the ResolvedHash of both. Content that can't
// be hashed, such as a dangling link, is not identical.
func identicalContent(path, target string) (string, bool) {
	hash, err := ResolvedHash(path)
	if err != nil {
		return "", false
	}
	want, err := ResolvedHash(target)
	if err != nil || hash != want {
		return "", false
	}
	return hash, true
}

// ResolvedHash is the content hash of what path resolves to, following
// symlinks: the tree hash of a dir, as for a source's skill dirs, or for a
// file the hash of its content plus its mode, which generated-file
// adoption compares as well.
func ResolvedHash(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return source.HashDir(resolved)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is not a file or dir", resolved)
	}
	content, err := os.ReadFile(resolved)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s %04o", Hash(content), info.Mode().Perm()), nil
}

// RefuseSymlinkedParent fails when a dir on the way from root to rel is a
// symlink, which would lead a write to rel elsewhere. Package apply checks
// again right before each write; the window between that check and the
// write remains.
func RefuseSymlinkedParent(root, rel string) error {
	parent, err := SymlinkedParent(root, rel)
	if err != nil || len(parent) == 0 {
		return err
	}
	return symlinkedParentError(root, parent)
}

func symlinkedParentError(root, parent string) error {
	return fmt.Errorf("%s is a symlink, and Harnessy doesn't write through it", filepath.Join(root, parent))
}

// under reports whether path is dir or lies below it.
func under(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// planFile returns the operation that brings file in line in dir, or nil
// when it already is. owned is the file's entry in the rollout record, if
// any.
func planFile(dir string, file runtime.File, owned *FileRecord) (*FileOp, error) {
	path := filepath.Join(dir, file.Path)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &FileOp{Kind: Create, Path: file.Path, Content: file.Content, Mode: file.Mode}, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s exists and is not a regular file", path)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	identical := bytes.Equal(content, file.Content) && info.Mode().Perm() == file.Mode
	switch {
	case identical && owned != nil:
		return nil, nil
	case identical:
		return &FileOp{Kind: Adopt, Path: file.Path, Hash: Hash(content)}, nil
	case owned == nil:
		return nil, fmt.Errorf("%s exists and differs from the file Harnessy would write", path)
	case owned.Hash != Hash(content):
		return nil, fmt.Errorf("%s changed since the last rollout", path)
	default:
		return &FileOp{Kind: Update, Path: file.Path, Content: file.Content, Mode: file.Mode, Hash: owned.Hash}, nil
	}
}

// fileRemovals plans removing the owned files from dir: remove for those
// still there, forget for those already gone. An owned file that changed
// since the rollout that recorded it is an error, since it now holds
// someone else's edits.
func fileRemovals(dir string, owned []FileRecord) ([]FileOp, error) {
	var ops []FileOp
	for _, file := range owned {
		path := filepath.Join(dir, file.Path)
		// Behind a symlinked dir, such as the link that replaced a skill's
		// copy, the file is no longer Harnessy's.
		parent, err := SymlinkedParent(dir, file.Path)
		if err != nil {
			return nil, err
		}
		info, err := os.Lstat(path)
		if errors.Is(err, fs.ErrNotExist) || len(parent) > 0 {
			ops = append(ops, FileOp{Kind: Forget, Path: file.Path, Hash: file.Hash})
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is no longer the file in the rollout record", path)
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if Hash(content) != file.Hash {
			return nil, fmt.Errorf("%s changed since the last rollout", path)
		}
		ops = append(ops, FileOp{Kind: Remove, Path: file.Path, Hash: file.Hash})
	}
	return ops, nil
}

// planEntries plans the entries desired in the native files below dir, and
// the removal from removeDir of the owned entries in record that are no
// longer declared, or all of them when moved: the entries then are in the
// harness's previous dir. An owned entry that differs is reset to the
// declaration, even one changed since the last rollout; an unowned one
// that differs is an error, since Harnessy would overwrite a value it
// didn't write. It returns the operations and the entries to record.
func planEntries(dir string, desired []runtime.Entry, record []EntryRecord, moved bool, removeDir string) ([]EntryOp, []EntryRecord, error) {
	docs := nativeDocs{}
	var ops []EntryOp
	var declared []EntryRecord
	var owned []EntryRecord
	if !moved {
		owned = record
	}
	// Keys declared null are removed whoever set them, so they are not
	// owned afterwards.
	var deleted []EntryRecord
	for _, entry := range desired {
		path := filepath.Join(dir, entry.Path)
		value, current, ok, err := docs.at(dir, entry.Path, entry.Key, entry.Match)
		if err != nil {
			return nil, nil, err
		}
		want := EntryRecord{Path: entry.Path, Key: entry.Key, Match: entry.Match, Setting: entry.Setting}
		i := slices.IndexFunc(owned, func(owned EntryRecord) bool { return sameKey(owned, want) })
		if entry.Delete {
			deleted = append(deleted, want)
			switch {
			case ok:
				want.Hash = current
				ops = append(ops, EntryOp{Kind: Remove, Entry: want, Current: value, Null: true})
			case i >= 0:
				ops = append(ops, EntryOp{Kind: Forget, Entry: owned[i], Null: true})
			}
			continue
		}
		if want.Hash, err = native.Hash(entry.Value); err != nil {
			return nil, nil, err
		}
		declared = append(declared, want)
		name := native.MatchPath(entry.Key, entry.Match)
		switch {
		case !ok:
			ops = append(ops, EntryOp{Kind: Create, Entry: want, Value: entry.Value})
		case current == want.Hash:
			if i < 0 || owned[i].Hash != want.Hash {
				ops = append(ops, EntryOp{Kind: Adopt, Entry: want, Current: value})
			}
		case i >= 0:
			ops = append(ops, EntryOp{Kind: Update, Entry: want, Value: entry.Value, Current: value, Reset: current != owned[i].Hash, Secret: entry.Secret, PlannedHash: current})
		default:
			return nil, nil, fmt.Errorf("%s: %s %s exists and differs from the declared one", path, entryNoun(want), name)
		}
	}
	var undeclared []EntryRecord
	for _, entry := range record {
		if moved || !slices.ContainsFunc(append(deleted, declared...), func(declared EntryRecord) bool { return sameKey(declared, entry) }) {
			undeclared = append(undeclared, entry)
		}
	}
	removals, err := entryRemovals(docs, removeDir, undeclared)
	if err != nil {
		return nil, nil, err
	}
	return append(ops, removals...), declared, nil
}

// entryRemovals plans removing the owned entries from the native files in
// dir: remove for those still there, forget for those already gone and for
// settings, which stay in place. An owned entry that changed since the
// rollout that recorded it is an error.
func entryRemovals(docs nativeDocs, dir string, owned []EntryRecord) ([]EntryOp, error) {
	var ops []EntryOp
	for _, entry := range owned {
		if entry.Setting {
			ops = append(ops, EntryOp{Kind: Forget, Entry: entry})
			continue
		}
		path := filepath.Join(dir, entry.Path)
		_, current, ok, err := docs.at(dir, entry.Path, entry.Key, entry.Match)
		if err != nil {
			return nil, err
		}
		switch {
		case !ok:
			ops = append(ops, EntryOp{Kind: Forget, Entry: entry})
		case current == entry.Hash:
			ops = append(ops, EntryOp{Kind: Remove, Entry: entry})
		default:
			return nil, fmt.Errorf("%s: entry %s changed since the last rollout", path, native.MatchPath(entry.Key, entry.Match))
		}
	}
	return ops, nil
}

// Hash is the content hash the rollout record keeps for a file.
func Hash(content []byte) string {
	sum := sha256.Sum256(content)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// nativeDocs holds each native file a plan reads, by absolute path, so that
// it is read once.
type nativeDocs map[string]map[string]any

// at returns the value of the entry at key and match in the native file at
// rel below dir, its content hash, and whether it is there. A native file
// that is not a regular file, or lies behind a symlinked dir, is an error,
// as for a generated file.
func (d nativeDocs) at(dir, rel string, key []string, match map[string]string) (any, string, bool, error) {
	path := filepath.Join(dir, rel)
	doc, ok := d[path]
	if !ok {
		if err := RefuseSymlinkedParent(dir, rel); err != nil {
			return nil, "", false, err
		}
		info, err := os.Lstat(path)
		if err == nil && !info.Mode().IsRegular() {
			return nil, "", false, fmt.Errorf("%s exists and is not a regular file", path)
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, "", false, err
		}
		if doc, err = native.Read(path); err != nil {
			return nil, "", false, err
		}
		d[path] = doc
	}
	value, ok, err := native.Get(doc, key, match)
	if err != nil {
		return nil, "", false, fmt.Errorf("%s: %w", path, err)
	}
	if !ok {
		return nil, "", false, nil
	}
	hash, err := native.Hash(value)
	if err != nil {
		return nil, "", false, err
	}
	return value, hash, true, nil
}

// sameKey reports whether a and b address the same entry.
func sameKey(a, b EntryRecord) bool {
	return a.Path == b.Path && slices.Equal(a.Key, b.Key) && maps.Equal(a.Match, b.Match)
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
		if err := RefuseSymlinkedParent(dir, link.Path); err != nil {
			return nil, err
		}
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

// EntryDir is the dir an entry operation acts on: remove and forget act on
// RemoveDir, except for a key declared null.
func (h Harness) EntryDir(op EntryOp) string {
	if (op.Kind == Remove || op.Kind == Forget) && !op.Null {
		return h.RemoveDir()
	}
	return h.Dir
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
		if _, err := fmt.Fprintf(out, "harness %s: runtime %s, dir %s\n", harness.Name, harness.Runtime, harness.Dir); err != nil {
			return err
		}
		if !harness.CreateDir && len(harness.Ops) == 0 && len(harness.FileOps) == 0 && len(harness.EntryOps) == 0 && len(harness.DirOps) == 0 && len(harness.Pending) == 0 && len(harness.T3EntryOps) == 0 && len(harness.T3FileOps) == 0 {
			if _, err := fmt.Fprintln(out, "  no changes"); err != nil {
				return err
			}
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
		for _, op := range harness.FileOps {
			path := op.Path
			if (op.Kind == Remove || op.Kind == Forget) && len(harness.PreviousDir) > 0 {
				path = filepath.Join(harness.PreviousDir, path)
			}
			if _, err := fmt.Fprintf(out, "  %s file %s\n", op.Kind, path); err != nil {
				return err
			}
		}
		for _, op := range harness.EntryOps {
			path := op.Entry.Path
			if harness.EntryDir(op) != harness.Dir {
				path = filepath.Join(harness.EntryDir(op), path)
			}
			change, err := settingChange(op)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(out, "  %s %s %s in %s%s%s\n", op.Kind, entryNoun(op.Entry), native.MatchPath(op.Entry.Key, op.Entry.Match), path, change, resetNote(op)); err != nil {
				return err
			}
		}
		// A secret slot shows no content, and an env var read from a file
		// shows only the redacted entry T3's settings file holds.
		for _, op := range harness.T3FileOps {
			if _, err := fmt.Fprintf(out, "  %s t3 secret slot %s\n", op.Kind, filepath.Join(harness.T3Dir, op.Path)); err != nil {
				return err
			}
		}
		for _, op := range harness.T3EntryOps {
			change, err := settingChange(op)
			if err != nil {
				return err
			}
			if _, err := fmt.Fprintf(out, "  %s t3 %s %s in %s%s%s\n", op.Kind, entryNoun(op.Entry), native.MatchPath(op.Entry.Key, op.Entry.Match), filepath.Join(harness.T3Dir, op.Entry.Path), change, resetNote(op)); err != nil {
				return err
			}
		}
		for _, op := range harness.DirOps {
			path := op.Path
			if len(harness.PreviousDir) > 0 {
				path = filepath.Join(harness.PreviousDir, path)
			}
			if _, err := fmt.Fprintf(out, "  %s dir %s\n", op.Kind, path); err != nil {
				return err
			}
		}
		for _, path := range harness.Pending {
			if _, err := fmt.Fprintf(out, "  pending fetch %s\n", path); err != nil {
				return err
			}
		}
		// Rewritten skills and dropped fields show on every run, not only
		// when a file changes, so what a runtime gets differently stays
		// visible.
		for _, rewritten := range harness.Rewritten {
			if _, err := fmt.Fprintf(out, "  skill %s is a copy with ${CLAUDE_PLUGIN_ROOT} rewritten to %s\n", rewritten.Skill, rewritten.PluginRoot); err != nil {
				return err
			}
		}
		for _, dropped := range harness.Dropped {
			if _, err := fmt.Fprintf(out, "  agent %s drops %s\n", dropped.Agent, strings.Join(dropped.Fields, ", ")); err != nil {
				return err
			}
		}
	}
	return nil
}

// entryNoun names what an entry is in messages: a setting, or an entry such
// as an MCP server.
func entryNoun(entry EntryRecord) string {
	if entry.Setting {
		return "setting"
	}
	return "entry"
}

// resetNote marks the update of an owned entry changed since the last
// rollout, which overwrites someone else's edit.
func resetNote(op EntryOp) string {
	if !op.Reset {
		return ""
	}
	return " (changed since the last rollout)"
}

// settingChange shows the values an operation on a setting acts on, as
// compact JSON with sorted keys: the new one for create, the old and new
// one for update, and the one in the file for adopt and remove. A change
// then reads as a change of value, never of formatting. The value a secret
// env var's update replaces shows as (redacted), and other entries show no
// values.
func settingChange(op EntryOp) (string, error) {
	if !op.Entry.Setting {
		return "", nil
	}
	var values []any
	switch op.Kind {
	case Create:
		values = []any{op.Value}
	case Update:
		values = []any{op.Current, op.Value}
	case Adopt, Remove:
		values = []any{op.Current}
	default:
		return "", nil
	}
	var rendered []string
	for _, value := range values {
		var out bytes.Buffer
		encoder := json.NewEncoder(&out)
		encoder.SetEscapeHTML(false)
		if err := encoder.Encode(value); err != nil {
			return "", err
		}
		rendered = append(rendered, strings.TrimSuffix(out.String(), "\n"))
	}
	if op.Secret {
		rendered[0] = "(redacted)"
	}
	return ": " + strings.Join(rendered, " → "), nil
}
