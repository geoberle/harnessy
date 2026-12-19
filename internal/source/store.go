package source

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-logr/logr"
)

// Store is the cache of fetched sources. Each source commit is one partial,
// shallow git checkout at <Dir>/sources/<key>/<commit>, sparse on the
// declared paths, where key is the first 16 hex digits of the SHA-256 of
// the repo URL. A checkout only takes the place of the cached one after
// its declared paths match the lock.
type Store struct {
	// Dir is the cache root, ~/.cache/harnessy.
	Dir string
}

// checkout is the dir of the source's checkout in the cache.
func (s Store) checkout(source Source) string {
	return filepath.Join(s.repoDir(source), source.Commit)
}

// repoDir holds the checkouts of the source's repo, one per commit.
func (s Store) repoDir(source Source) string {
	sum := sha256.Sum256([]byte(source.Repo))
	return filepath.Join(s.Dir, "sources", hex.EncodeToString(sum[:])[:16])
}

// SkillDir is the dir of one of the source's paths in the cache.
func (s Store) SkillDir(source Source, p Path) string {
	return filepath.Join(s.checkout(source), filepath.FromSlash(p.Path))
}

// Sync makes sure the cache holds every source's paths with the hashes the
// lock records. A checkout that already holds every path is verified
// without using the network; otherwise the source is fetched again.
func (s Store) Sync(ctx context.Context, sources []Source) error {
	logger, err := logr.FromContext(ctx)
	if err != nil {
		return err
	}
	for _, source := range sources {
		if err := s.sync(ctx, logger.WithValues("source", source.Repo), source); err != nil {
			return fmt.Errorf("source %s: %w", source.Repo, err)
		}
	}
	return nil
}

func (s Store) sync(ctx context.Context, logger logr.Logger, source Source) error {
	checkout := s.checkout(source)
	cached, err := holdsPaths(checkout, source)
	if err != nil {
		return err
	}
	if cached {
		if err := verify(checkout, source); err != nil {
			return fmt.Errorf("cached checkout %s: %w; delete it to fetch the source again", checkout, err)
		}
		return nil
	}
	tmp, _, err := s.fetch(ctx, source, refspec(source.Ref))
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	if err := verify(tmp, source); err != nil {
		return err
	}
	if err := replace(checkout, tmp); err != nil {
		return err
	}
	logger.V(1).Info("fetched source", "ref", source.Ref, "commit", source.Commit, "path", checkout)
	return nil
}

// Lock fetches the source's ref into the cache and returns the source
// pinned to the commit the ref resolves to, with the content hash of each
// declared path, ready for WriteLock. When the source carries a commit,
// the ref must still resolve to it, so a moved tag is never locked unseen.
func (s Store) Lock(ctx context.Context, source Source) (Source, error) {
	return s.lock(ctx, source, refspec(source.Ref))
}

// LockHead fetches upstream HEAD, the default branch's current commit, into
// the cache and returns the source with its ref moved to that commit's
// full SHA, pinned like Lock pins it.
func (s Store) LockHead(ctx context.Context, source Source) (Source, error) {
	source.Commit = ""
	locked, err := s.lock(ctx, source, "HEAD")
	if err != nil {
		return Source{}, err
	}
	locked.Ref = locked.Commit
	return locked, nil
}

func (s Store) lock(ctx context.Context, source Source, ref string) (Source, error) {
	tmp, commit, err := s.fetch(ctx, source, ref)
	if err != nil {
		return Source{}, err
	}
	defer os.RemoveAll(tmp)
	source.Commit = commit
	source.Paths = slices.Clone(source.Paths)
	for i, p := range source.Paths {
		hash, err := HashDir(filepath.Join(tmp, filepath.FromSlash(p.Path)))
		if err != nil {
			return Source{}, fmt.Errorf("path %s: %w", p.Path, err)
		}
		source.Paths[i].Hash = hash
	}
	if err := replace(s.checkout(source), tmp); err != nil {
		return Source{}, err
	}
	return source, nil
}

// Diff is the upstream diff of the source's declared paths from the commit
// that from, a full commit SHA or a tag, resolves to, to the source's
// commit. It fetches from into the source's cached checkout, which Lock or
// Sync made. Control characters other than newline and tab, and bytes that are not
// UTF-8, are escaped,
// since upstream content must not drive the terminal of whoever reviews
// it.
func (s Store) Diff(ctx context.Context, source Source, from string) (string, error) {
	checkout := s.checkout(source)
	if _, err := git(ctx, checkout, "fetch", "-q", "--depth", "1", "--filter=blob:none", "--", "origin", refspec(from)); err != nil {
		return "", fmt.Errorf("fetching %s to diff against, which upstream may no longer have: %w", from, err)
	}
	base, err := git(ctx, checkout, "rev-parse", "FETCH_HEAD^{commit}")
	if err != nil {
		return "", err
	}
	args := []string{"--literal-pathspecs", "-c", "core.quotePath=true", "diff", "--no-color", "--no-ext-diff", "--no-textconv", base, source.Commit, "--"}
	for _, p := range source.Paths {
		args = append(args, p.Path)
	}
	diff, err := git(ctx, checkout, args...)
	if err != nil {
		return "", err
	}
	var escaped strings.Builder
	for len(diff) > 0 {
		r, size := utf8.DecodeRuneInString(diff)
		switch {
		case r == utf8.RuneError && size == 1:
			fmt.Fprintf(&escaped, "\\x%02x", diff[0])
		case unicode.IsControl(r) && r != '\n' && r != '\t':
			fmt.Fprintf(&escaped, "\\u%04x", r)
		default:
			escaped.WriteString(diff[:size])
		}
		diff = diff[size:]
	}
	return escaped.String(), nil
}

// refspec is what to fetch for a ref: a commit SHA as is, a tag as
// refs/tags/<ref>, so that branches and revision expressions don't match.
func refspec(ref string) string {
	if commitSHA.MatchString(ref) {
		return ref
	}
	return "refs/tags/" + ref
}

// fetch checks out ref into a new dir next to the source's cached
// checkouts and returns the dir, which the caller removes, and the commit
// ref resolved to. When the source carries a commit, ref must resolve to
// it. The checkout is sparse on the declared paths, each of which must be
// a dir, plus those the cached checkout of the commit holds: another config
// dir may have declared them, and keeping them keeps its harnesses' links
// valid once the new checkout replaces the cached one.
func (s Store) fetch(ctx context.Context, source Source, ref string) (string, string, error) {
	parent := s.repoDir(source)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return "", "", err
	}
	tmp, err := os.MkdirTemp(parent, ".fetch.*")
	if err != nil {
		return "", "", err
	}
	commit, err := s.fetchInto(ctx, tmp, source, ref)
	if err != nil {
		os.RemoveAll(tmp)
		return "", "", err
	}
	return tmp, commit, nil
}

func (s Store) fetchInto(ctx context.Context, dir string, source Source, ref string) (string, error) {
	if err := os.Chmod(dir, 0755); err != nil {
		return "", err
	}
	if _, err := git(ctx, dir, "init", "-q"); err != nil {
		return "", err
	}
	if _, err := git(ctx, dir, "remote", "add", "--", "origin", source.Repo); err != nil {
		return "", err
	}
	if _, err := git(ctx, dir, "fetch", "-q", "--depth", "1", "--filter=blob:none", "--", "origin", ref); err != nil {
		return "", err
	}
	commit, err := git(ctx, dir, "rev-parse", "FETCH_HEAD^{commit}")
	if err != nil {
		return "", err
	}
	if len(source.Commit) > 0 && commit != source.Commit {
		return "", fmt.Errorf("ref %s is at commit %s, but %s pins commit %s; run harnessy update to review the change", source.Ref, commit, lockName, source.Commit)
	}
	source.Commit = commit
	paths, err := sparsePaths(ctx, s.checkout(source))
	if err != nil {
		return "", err
	}
	for _, p := range source.Paths {
		if !slices.Contains(paths, p.Path) {
			paths = append(paths, p.Path)
		}
	}
	patterns := []string{"sparse-checkout", "set", "--no-cone", "--"}
	for _, p := range paths {
		patterns = append(patterns, "/"+p)
	}
	if _, err := git(ctx, dir, patterns...); err != nil {
		return "", err
	}
	if _, err := git(ctx, dir, "-c", "core.autocrlf=false", "checkout", "-q", "--detach", commit); err != nil {
		return "", err
	}
	for _, p := range source.Paths {
		info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(p.Path)))
		if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()) {
			return "", fmt.Errorf("path %s is not a dir at commit %s", p.Path, commit)
		}
		if err != nil {
			return "", err
		}
	}
	return commit, nil
}

func holdsPaths(checkout string, source Source) (bool, error) {
	for _, p := range source.Paths {
		_, err := os.Lstat(filepath.Join(checkout, filepath.FromSlash(p.Path)))
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
	}
	return true, nil
}

// sparsePaths lists the paths an existing checkout holds; none when there
// is no checkout.
func sparsePaths(ctx context.Context, checkout string) ([]string, error) {
	if _, err := os.Lstat(checkout); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	out, err := git(ctx, checkout, "sparse-checkout", "list")
	if err != nil {
		return nil, fmt.Errorf("cached checkout %s: %w", checkout, err)
	}
	var paths []string
	for _, pattern := range strings.Fields(out) {
		paths = append(paths, strings.TrimPrefix(pattern, "/"))
	}
	return paths, nil
}

// replace puts the new checkout in place of the old one with two renames,
// so that links into it dangle only between them.
func replace(checkout, tmp string) error {
	old := tmp + ".old"
	err := os.Rename(checkout, old)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.Rename(tmp, checkout); err != nil {
		return err
	}
	return os.RemoveAll(old)
}

// repoEnv are the git env vars that would point git at another repo than
// the one in its working dir.
var repoEnv = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_COMMON_DIR"}

// git runs the git binary in dir and returns its trimmed stdout. It keeps
// the user's environment, so SSH config and credential helpers apply,
// except for the vars that would redirect it to another repo, and it never
// looks for a repo above dir.
func git(ctx context.Context, dir string, args ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", args...)
	command.Dir = dir
	for _, v := range os.Environ() {
		name, _, _ := strings.Cut(v, "=")
		if !slices.Contains(repoEnv, name) && name != "GIT_CEILING_DIRECTORIES" {
			command.Env = append(command.Env, v)
		}
	}
	command.Env = append(command.Env, "GIT_CEILING_DIRECTORIES="+filepath.Dir(dir))
	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return "", fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(stdout.String()), nil
}

func verify(checkout string, source Source) error {
	for _, p := range source.Paths {
		hash, err := HashDir(filepath.Join(checkout, filepath.FromSlash(p.Path)))
		if err != nil {
			return fmt.Errorf("path %s: %w", p.Path, err)
		}
		if hash != p.Hash {
			return fmt.Errorf("path %s has content hash %s, but %s records %s", p.Path, hash, lockName, p.Hash)
		}
	}
	return nil
}

// HashDir is the content hash of a skill dir: the SHA-256 of one line per
// file, sorted by path,
//
//	<hex SHA-256 of the content> <mode> <slash path relative to dir>
//
// where mode is 100644, 100755 for a file with any execute bit, or 120000
// for a symlink, whose content is its target. Dirs themselves are not
// hashed. The result is written as sha256:<hex>. A path with a control
// character, or a symlink that resolves outside dir, fails: the first could
// forge lines, the second would reach content the hash doesn't cover.
func HashDir(dir string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	type file struct{ path, line string }
	var files []file
	err = filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if strings.ContainsFunc(rel, func(r rune) bool { return r < ' ' || r == 0x7f }) {
			return fmt.Errorf("file %q has a control character in its name", rel)
		}
		var content []byte
		var mode string
		switch {
		case entry.Type()&fs.ModeSymlink != 0:
			target, err := checkSymlink(root, rel)
			if err != nil {
				return err
			}
			content, mode = []byte(target), "120000"
		case entry.Type().IsRegular():
			info, err := entry.Info()
			if err != nil {
				return err
			}
			content, err = os.ReadFile(path)
			if err != nil {
				return err
			}
			mode = "100644"
			if info.Mode().Perm()&0111 != 0 {
				mode = "100755"
			}
		default:
			return fmt.Errorf("%s is not a file, dir or symlink", rel)
		}
		sum := sha256.Sum256(content)
		files = append(files, file{path: rel, line: fmt.Sprintf("%s %s %s\n", hex.EncodeToString(sum[:]), mode, rel)})
		return nil
	})
	if err != nil {
		return "", err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].path < files[j].path })
	h := sha256.New()
	for _, f := range files {
		h.Write([]byte(f.line))
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

// checkSymlink returns the target of the symlink at the slash path rel in
// root's dir, and fails when the target leaves that dir, as text or
// resolved on disk through other links. A target inside the dir that
// doesn't exist passes.
func checkSymlink(root *os.Root, rel string) (string, error) {
	name := filepath.FromSlash(rel)
	target, err := root.Readlink(name)
	if err != nil {
		return "", err
	}
	if filepath.IsAbs(target) || !filepath.IsLocal(filepath.Join(filepath.Dir(name), target)) {
		return "", fmt.Errorf("symlink %s points outside the skill dir, at %s", rel, target)
	}
	if _, err := root.Stat(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		if pathErr := (*fs.PathError)(nil); errors.As(err, &pathErr) {
			err = pathErr.Err
		}
		return "", fmt.Errorf("symlink %s, at %s, doesn't resolve inside the skill dir: %w", rel, target, err)
	}
	return target, nil
}
