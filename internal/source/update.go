package source

import (
	"context"
	"fmt"
	"path/filepath"

	"go.yaml.in/yaml/v3"
)

// Updated is a source that Update pinned anew.
type Updated struct {
	// Source carries the new ref, commit and hashes.
	Source Source
	// OldRef is the ref sources.yaml declared before.
	OldRef string
	// Diff is the upstream diff of the declared paths from the commit the
	// lock pinned, or from OldRef without a lock entry, to the new commit.
	// It is empty when the commit did not change, and with lockOnly.
	Diff string
}

// Update pins the source declared for repo, or every source when repo is
// empty, and records it in harnessy.lock. It moves each ref to upstream
// HEAD and rewrites it in sources.yaml; with lockOnly it keeps the ref and
// only locks the commit it resolves to, which must be the one the lock
// already pins for that ref, if any. It writes nothing to the config dir
// unless every source fetches and hashes and sources.yaml can be edited.
// Nothing is rolled out.
func Update(ctx context.Context, configDir string, store Store, repo string, lockOnly bool) ([]Updated, error) {
	declared, err := Declared(configDir)
	if err != nil {
		return nil, err
	}
	if len(repo) > 0 {
		var named []Source
		for _, source := range declared {
			if source.Repo == repo {
				named = append(named, source)
			}
		}
		if len(named) == 0 {
			return nil, fmt.Errorf("unknown source %s: %s declares no such repo", repo, filepath.Join(configDir, sourcesName))
		}
		declared = named
	}
	lock, err := readLock(configDir)
	if err != nil {
		return nil, err
	}
	var updated []Updated
	var locked []Source
	refs := map[string]string{}
	for _, source := range declared {
		u, err := update(ctx, store, source, lock, lockOnly)
		if err != nil {
			return nil, fmt.Errorf("source %s: %w", source.Repo, err)
		}
		updated = append(updated, u)
		locked = append(locked, u.Source)
		if u.Source.Ref != source.Ref {
			refs[source.Repo] = u.Source.Ref
		}
	}
	if len(locked) == 0 {
		return nil, nil
	}
	var sources *yaml.Node
	if len(refs) > 0 {
		if sources, err = setRefs(configDir, refs); err != nil {
			return nil, err
		}
	}
	if err := WriteLock(configDir, locked); err != nil {
		return nil, err
	}
	if sources != nil {
		if err := WriteYAML(filepath.Join(configDir, sourcesName), sources); err != nil {
			return nil, err
		}
	}
	return updated, nil
}

func update(ctx context.Context, store Store, source Source, lock lockFile, lockOnly bool) (Updated, error) {
	if lockOnly {
		for _, entry := range lock.Sources {
			if entry.Repo == source.Repo && entry.Ref == source.Ref && commitSHA.MatchString(entry.Commit) {
				source.Commit = entry.Commit
				break
			}
		}
		locked, err := store.Lock(ctx, source)
		return Updated{Source: locked, OldRef: source.Ref}, err
	}
	locked, err := store.LockHead(ctx, source)
	if err != nil {
		return Updated{}, err
	}
	from := source.Ref
	for _, entry := range lock.Sources {
		if entry.Repo == source.Repo && commitSHA.MatchString(entry.Commit) {
			from = entry.Commit
			break
		}
	}
	u := Updated{Source: locked, OldRef: source.Ref}
	if from != locked.Commit {
		if u.Diff, err = store.Diff(ctx, locked, from); err != nil {
			return Updated{}, err
		}
	}
	return u, nil
}
