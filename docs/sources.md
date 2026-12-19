# Sources

A source is an upstream git repo, pinned to a ref, that provides skills to the catalog. Its skills join the catalog's skill set: a harness lists them in `skills:` by name, and they are symlinked from the cache like own skills.

## catalog/sources.yaml

```yaml
sources:
- repo: git@github.com:example/skills.git
  ref: v1.2.0            # a full commit SHA or a tag
  paths:
  - path: skills/grill   # a dir, relative to the repo root
  - path: skills/tdd
    as: upstream-tdd     # optional rename
```

A skill is named by its `as`, or else by the last element of its path. Source skills can be bundle members, like own skills. A name used twice, whether by an own skill in `catalog/skills/` or by another source path, is an error. Each repo appears at most once.

A ref is either a full commit SHA or a tag name. Tags are fetched as `refs/tags/<ref>`, so branches and revision expressions don't work. Paths must stay inside the repo and outside `.git`, and they can't contain glob or control characters, so that the sparse checkout matches them literally.

## harnessy.lock

The lock file at the config dir root pins every source: the ref, the commit it resolved to, and a content hash for each path.

```yaml
sources:
- repo: git@github.com:example/skills.git
  ref: v1.2.0
  commit: 0123456789abcdef0123456789abcdef01234567
  paths:
    skills/grill: sha256:…
    skills/tdd: sha256:…
```

Only `harnessy import` and `harnessy update` write the lock. `check`, `plan` and `apply` fail when a source has no lock entry, more than one, or one whose ref or paths differ from `sources.yaml`. The commit must be a full commit SHA.

A path's hash is the SHA-256 of one line per file below it, sorted by path:

```
<hex SHA-256 of the content> <mode> <slash path relative to the skill dir>
```

The mode is `100644`, `100755` for a file with any execute bit, or `120000` for a symlink, whose content is its target. The hash is written as `sha256:<hex>`. Hashing fails on a file name with a control character, and on a symlink that points outside the skill dir, since its target's content wouldn't be covered.

## Cache

Sources are fetched into `~/.cache/harnessy/sources/<key>/<commit>/`. The key is the first 16 hex digits of the SHA-256 of the repo URL. Each dir is a git checkout made with the `git` binary, so SSH keys, `~/.ssh/config` aliases and credential helpers work. Only the env vars that would point git at another repo (such as `GIT_DIR`) are dropped. It is a shallow, blobless fetch of the ref, with a sparse checkout of only the declared paths.

`check` and `plan` never fetch. `apply` makes sure the cache holds every source before it shows the plan or changes any harness:

- If the checkout holds every declared path, `apply` hashes them without using the network, so a warm cache allows offline rollouts. A hash that differs from the lock fails `apply`; delete the checkout to fetch it again.
- Otherwise it fetches the ref into a new checkout. It fails if the ref no longer points at the locked commit (a moved or force-pushed tag), if a declared path isn't a dir at that commit, or if a path's hash differs from the lock.
- The new checkout also holds the paths of the one it replaces, which another config dir may have declared for the same commit. It replaces the cached one only after its declared paths pass, with two renames, so links into it dangle only for a moment.
