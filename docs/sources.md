# Sources

A source is an upstream git repo, pinned to a ref, that provides skills to the catalog. Its skills join the catalog's skill set: a harness lists them in `skills:` by name, and they are symlinked from the cache like own skills, unless they use `${CLAUDE_PLUGIN_ROOT}` (see [Plugin skills](#plugin-skills)).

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

Only `harnessy import` and `harnessy update` write the lock. `check`, `plan` and `apply` fail when a source has no lock entry, more than one, or one whose ref or paths differ from `sources.yaml`, and name `harnessy update --lock-only <repo>` as the fix. The commit must be a full commit SHA.

A path's hash is the SHA-256 of one line per file below it, sorted by path:

```
<hex SHA-256 of the content> <mode> <slash path relative to the skill dir>
```

The mode is `100644`, `100755` for a file with any execute bit, or `120000` for a symlink, whose content is its target. The hash is written as `sha256:<hex>`. Hashing fails on a file name with a control character, and on a symlink whose target leaves the skill dir, as written or resolved on disk through other symlinks, since its target's content wouldn't be covered. A symlink loop fails the same way, and `check` and `plan` apply the same rule to the skills the cache holds.

## Cache

Sources are fetched into `~/.cache/harnessy/sources/<key>/<commit>/`. The key is the first 16 hex digits of the SHA-256 of the repo URL. Each dir is a git checkout made with the `git` binary, so SSH keys, `~/.ssh/config` aliases and credential helpers work. Only the env vars that would point git at another repo (such as `GIT_DIR`) are dropped. It is a shallow, blobless fetch of the ref, with a sparse checkout of only the declared paths.

`check` and `plan` never fetch. A source with a declared path the cache doesn't hold yet gets the note `source <repo> not fetched: its skills' references are checked by apply`, and `plan` lists its skills as `pending fetch`. `apply` makes sure the cache holds every source before it plans the rollout, shows the plan or changes any harness:

- If the checkout holds every declared path, `apply` hashes them without using the network, so a warm cache allows offline rollouts. A hash that differs from the lock fails `apply`; delete the checkout to fetch it again.
- Otherwise it fetches the ref into a new checkout. It fails if the ref no longer points at the locked commit (a moved or force-pushed tag), if a declared path isn't a dir at that commit, or if a path's hash differs from the lock.
- The new checkout also holds the paths of the one it replaces, which another config dir may have declared for the same commit. It replaces the cached one only after its declared paths pass, with two renames, so links into it dangle only for a moment.

## Updating

`harnessy update [repo]` fetches and pins the source declared for `repo`, exactly as `sources.yaml` writes it, or every source without an argument. A repo that `sources.yaml` doesn't declare fails as an unknown source.

- Plain `update` moves each ref to upstream HEAD, the default branch's current commit, written as a full commit SHA. It rewrites the ref in `sources.yaml` and the source's lock entry, and prints the upstream diff of the declared paths, from the commit the lock pinned (or from the old ref without a lock entry) to the new commit.
- `update --lock-only` keeps each ref, locks the commit it resolves to and prints no diff. This creates the lock for a hand-written `sources.yaml`, and refreshes an entry gone stale after editing a source's ref or paths. A tag that moved away from the commit the lock pins for it fails, so it is never locked without review; plain `update` shows what changed.

`update` fetches into the cache like `apply` does. It writes nothing to the config dir unless every source fetches and each declared path is a dir at its new commit; a path that upstream removed fails the update. Rewriting `sources.yaml` keeps its comments, but lays the file out anew; a ref to be rewritten must be a plain value, not a YAML alias or anchor. The diff escapes control characters and bytes that aren't UTF-8, so upstream content can't drive the terminal it is reviewed in. `update` rolls out nothing: review with `harnessy plan`, then run `harnessy apply`, which points each harness's links at the new commit's checkout and refreshes the copies of plugin skills. It only repoints a link that still has the target its rollout record lists, and only replaces a copied file that still has the hash its rollout record lists; one changed since stops the rollout.

## Plugin skills

Skills from Claude plugins refer to files of their plugin as `${CLAUDE_PLUGIN_ROOT}/...`, a variable only Claude sets, and only for an installed plugin. A source skill whose text files (UTF-8 without NUL bytes) use the variable is copied into the harness's skills dir instead of linked, with every occurrence rewritten to the plugin root's absolute path in the cached checkout of the source's commit. The path is written as it is, without quotes, so a shell line that leaves the variable unquoted breaks for a home dir with spaces. Binary files are copied unchanged, and files with an execute bit stay executable. `plan` marks each such skill on every run: `skill <name> is a copy with ${CLAUDE_PLUGIN_ROOT} rewritten to <dir>`. Own skills in `catalog/skills/` are always linked as they are.

A plugin keeps its skills at `<plugin root>/skills/<name>`, and its root may be a subdir of the repo, like `plugins/ci` in a marketplace. So the plugin root of a skill at `plugins/ci/skills/analyze` is `plugins/ci`, and that of one at `skills/analyze` is the repo root. A skill at any other path that uses the variable fails.

The cache only holds declared paths, so a rewritten reference must point into a declared skill of the same source and plugin root: `${CLAUDE_PLUGIN_ROOT}/skills/<other>/...` needs `<plugin root>/skills/<other>` in the source's `paths`, and a reference anywhere else, such as `${CLAUDE_PLUGIN_ROOT}/scripts/` or one that climbs out of a skill dir with `..`, fails. A reference runs up to whitespace, a quote or a bracket, without the punctuation that ends a sentence. A copied skill can't hold symlinks. `check` and `plan` find these failures once the cache holds the source; `apply` fetches it first, so it never rolls them out.

The rollout record lists each copied file with its content hash, plus the skill's dir in `copyDirs`. Like other generated files, a copied file changed since the last rollout stops `apply`, and none is written through a symlinked dir. A new commit rewrites the variable to the new checkout, so `apply` updates the copied files; a subdir that upstream emptied stays until the copy goes. When a skill stops being a copy, or a harness drops it, its files go, and its dir too unless it holds files Harnessy doesn't own. A skill that starts or stops using the variable switches between link and copy in one rollout, which removes before it creates; a rollout interrupted halfway through completes on the next `apply`. A copy dir holding files Harnessy doesn't own stops the switch back to a link.
