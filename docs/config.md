# Configuration and ownership

## Config dir

The config dir is `--config`, else `$HARNESSY_CONFIG`, else `~/.config/harnessy`. Whether it is a git repo or shared between machines is up to you. A machine can have several config dirs, such as a personal one and a work one; each is applied on its own run and never merged with another, so a harness can't reference another config dir's catalog ([ADR 0001](adr/0001-config-dirs-are-not-merged.md)).

```
catalog/
  skills/<name>/SKILL.md    own skills, linked into harnesses as they are
  agents/<name>.md          own agents, Claude format
  sources.yaml              upstream skills, pinned (docs/sources.md)
  mcp.yaml                  MCP servers (docs/mcp.md)
  bundles.yaml              named groups of skills, agents and MCP servers
harnesses/<name>.yaml       one harness each, named after the file
harnessy.lock               pins each source, written by import and update
```

Every file is optional, except that a declared source needs its lock entry. Names are unique per kind, and own and source skills share one namespace. A duplicate name, an unknown reference or an unknown field in a YAML file is an error.

**Agents** are YAML frontmatter, then a body. `name` must match the file name, and `description` and the body are required. A Claude harness links the file as it is; Codex gets TOML in `<dir>/agents`, OpenCode markdown in `<dir>/config/opencode/agents`. Every other frontmatter field, `model` and `tools` included, is dropped for those two, and `plan` reports it.

**Bundles** map a name to `skills`, `agents` and `mcp` lists. A bundle can't reference another bundle.

```yaml
review:
  skills: [grill]
  agents: [steve, david]
  mcp: [github]
```

## Harness files

```yaml
runtime: claude                  # claude, codex or opencode; required
dir: ~/.claude-personal          # absolute or ~/; required, no default
bin: ~/.local/bin/claude         # absolute or ~/; the runtime binary to run
instructions: instructions/personal.md
apiKeyFile: ~/.secrets/anthropic-key
settings:
  model: opus
bundles: [review]
skills: [tdd]
agents: []
mcp: [jira]
t3:
  displayName: Claude personal
```

A harness gets the union of its bundles' members and its own `skills`, `agents` and `mcp`.

**`bin`** names the runtime binary, absolute or `~/`. Harnessy runs that exact binary and never installs it; `apply` aborts when it is missing or not executable. Without `bin`, Harnessy finds the runtime on `PATH`, and `apply` installs a missing one the way its upstream docs declare. `plan` and `check` warn about a missing runtime or `bin` and never install.

A harness dir can be under home, but can't be home or contain it. It can't equal, contain or sit inside another harness dir, the config dir, the state dir (`~/.local/state/harnessy`) or the cache dir (`~/.cache/harnessy`). Harnessy checks symlink aliases and respects the filesystem's case sensitivity. If it can't determine case sensitivity without writing, it treats missing names that differ only in case as aliases. Only `apply` creates missing harness dirs. A runtime dir that no harness file names, such as `~/.claude`, is never touched, except by the upstream installer that `apply` runs for a missing runtime: Claude's installer writes `~/.claude/downloads`, Codex's defaults to `~/.codex/packages` and OpenCode's to `~/.opencode`.

- `settings`, `instructions`, `apiKeyFile`: [settings.md](settings.md)
- `mcp`: [mcp.md](mcp.md)
- Optional `t3` registration and migration from harness `env` in [t3.md](t3.md)

Skills land in `<dir>/skills` (claude, codex) or `<dir>/config/opencode/skills` (opencode) as links, except plugin skills that use `${CLAUDE_PLUGIN_ROOT}`, which are copied with the variable rewritten ([sources.md](sources.md#plugin-skills)).

## Ownership and safety

`apply` keeps a **rollout record** per harness in `~/.local/state/harnessy/records/<harness>.json`. It lists every link, file and native entry Harnessy owns, with a content hash, and it is the only basis for removing anything. A record belongs to the config dir that wrote it, or that it was [transferred](#transferring-a-harness) to. `plan` and `apply` refuse a harness dir that equals, contains or sits inside the harness dir of a record another config dir owns, or that config dir itself, with the symlink and case rules above, so a scratch config can't roll out into the real one's harnesses, and a work harness can't land inside a personal config dir pushed to GitHub. They also refuse a config dir that equals, contains or sits inside such a harness dir, so it doesn't matter which config dir rolled out first. A record without an owner predates owners and constrains no other config dir. `check` reads no records.

- An unowned item identical to what Harnessy would write is claimed. One that differs is a conflict and stops the rollout. Unowned items Harnessy doesn't want are left alone.
- If you or the runtime change an owned setting, MCP entry or T3 entry, `apply` restores the declared value. `plan` marks the entry as `! changed since the last rollout` and shows old and new values for recognized safe settings and T3 fields.
- An owned link or generated file changed since the last rollout stops the rollout.
- Harnessy never writes through a symlink in a harness dir, so a symlinked `skills/`, `agents/` or OpenCode `config/`, or a symlinked file it writes, stops the rollout.
- Each existing file in a harness dir is copied byte for byte to `~/.local/state/harnessy/backups/<harness>/<path>.<n>` before it is replaced, and T3's files to `~/.local/state/harnessy/t3/backups/`. Backups can hold secrets, and are never pruned. Unchanged files keep their bytes, mode and mtime.
- A removed harness file stops the rollout of that harness: nothing is removed from it, and its record is kept, so ownership resumes if the file returns. Until then the record is ignored, except that it still keeps other config dirs out of its harness dir, its config dir and its T3 provider, unless the harness is [forgotten](#forgetting-a-harness).
- `apply`, `transfer` and `forget` hold an exclusive lock on the state dir for the whole run, so runs for different config dirs never write the state dir or T3's settings file at the same time. An `apply`, `transfer` or `forget` that finds the lock held fails right away and changes nothing. `plan`, `check`, `import` and `update` take no lock.

Runtimes and T3 rewrite their own files, so roll out while the harness and T3 are not running.

## Transferring a harness

A harness changes owner only through `harnessy transfer <harness>`, run against the config dir that should own it: after moving its harness file to another config dir, or after moving or re-cloning a config dir to another path, even when the old path is gone. Transfer rewrites only the owner of the harness's rollout record and keeps everything the record owns, so the next `apply` removes exactly what the new harness file no longer declares. It prints the previous owner.

Transfer refuses a harness that the config dir has no harness file for, or that has no rollout record. The previous owner may still declare the harness, but its `apply` then fails until that harness file is gone. Deleting the record by hand instead would leave everything it owns behind for good ([ADR 0001](adr/0001-config-dirs-are-not-merged.md)).

## Forgetting a harness

`harnessy forget <harness>` abandons a harness for good, for example because its config dir is gone. It deletes the harness's rollout record, so no config dir owns the harness anymore and any config dir can use its name, harness dir and T3 provider. The record is first copied byte for byte to `~/.local/state/harnessy/backups/records/<harness>.json.<n>`, and forget prints everything it owned. An unreadable record is forgotten too, with the reason printed instead. Nothing is removed from the harness dir or from T3: what the record owned stays where it is, and no rollout will ever remove it.

Forget runs against any config dir, since the owner may be gone, but refuses a harness that config dir has a harness file for, and one without a rollout record.
