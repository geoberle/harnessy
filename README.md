# Harnessy

Harnessy turns harness files into isolated runtime instances of Claude Code, Codex and OpenCode. Each **harness** is declared by one file in a **config dir**, gets only the skills, agents and MCP servers it names from the **catalog**, and can be registered in [T3 Code](https://github.com/pingdotgg/t3code) to be launched. Terms are defined in [GLOSSARY.md](GLOSSARY.md).

```
go install github.com/geoberle/harnessy@latest
```

Sources and import need the `git` binary.

## Config dir

The config dir is `--config`, else `$HARNESSY_CONFIG`, else `~/.config/harnessy`. Whether it is a git repo or shared between machines is up to you.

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

A harness dir can be under home, but can't be home or contain it. It can't equal, contain or sit inside another harness dir, the config dir, the state dir (`~/.local/state/harnessy`) or the cache dir (`~/.cache/harnessy`). Harnessy checks symlink aliases and respects the filesystem's case sensitivity. If it can't determine case sensitivity without writing, it treats missing names that differ only in case as aliases. Only `apply` creates missing harness dirs. A runtime dir that no harness file names, such as `~/.claude`, is never touched.

- `settings`, `instructions`, `apiKeyFile`: [docs/settings.md](docs/settings.md)
- `mcp`: [docs/mcp.md](docs/mcp.md)
- Optional `t3` registration and migration from harness `env` in [docs/t3.md](docs/t3.md)

Skills land in `<dir>/skills` (claude, codex) or `<dir>/config/opencode/skills` (opencode) as links, except plugin skills that use `${CLAUDE_PLUGIN_ROOT}`, which are copied with the variable rewritten ([docs/sources.md](docs/sources.md#plugin-skills)).

## Workflow

| Command | Does |
| ------- | ---- |
| `harnessy check` | Validates the config dir and secret files. Writes nothing, never uses the network. |
| `harnessy plan` | Shows per harness what a rollout would create, update, claim or remove, which agent fields it drops and which skills it copies. Writes nothing, never fetches. |
| `harnessy apply` | Fetches missing sources, then plans, prints the plan and rolls it out. There is no prompt: review with `plan` first. |
| `harnessy start <name>` | Starts the named harness in the current directory using its existing rollout. |
| `harnessy import <repo> <plugin>` | Turns a marketplace plugin into catalog entries ([docs/import.md](docs/import.md)). |
| `harnessy update [repo]` | Moves sources to upstream HEAD, or with `--lock-only` locks their refs, and refreshes the lock ([docs/sources.md](docs/sources.md#updating)). |

`import` and `update` change only the config dir: run `plan`, then `apply`, to roll their result out.

From your project directory, run `harnessy start enmaas` for `harnesses/enmaas.yaml`. The declared runtime (`claude`, `codex` or `opencode`) must be on `PATH`. Harnessy sets the [same isolation variables as T3](docs/t3.md#the-provider-instance) and hands the terminal to the runtime. No T3 registration is needed. Run `harnessy apply` first to create the harness dir or roll out changes.

## Reading a plan

Both `plan` and `apply` group changes by harness and destination.

```text
+ create   - remove   ~ update   = claim (already matches)   ! warning

codex · ~/.codex
  T3 · ~/.t3/userdata/settings.json
  + homePath  ~/.codex
  = driver  codex
  = hiddenModels  gpt-6-astra
  = favorites  gpt-6.1-sol, gpt-6.3-astra
  ! tools omitted for david, steve
```

A claim adds a matching item to the rollout record without rewriting it or copying values into YAML. A link to identical content elsewhere gets a separate `~` for the new target. `forget` drops ownership without deleting content.

Markers are colored in a terminal. Pipe the output or set `NO_COLOR=1` for plain text.

## Ownership and safety

`apply` keeps a **rollout record** per harness in `~/.local/state/harnessy/records/<harness>.json`. It lists every link, file and native entry Harnessy owns, with a content hash, and it is the only basis for removing anything. A record belongs to the config dir that wrote it; a scratch config dir can't roll out to a harness dir the real one owns.

- An unowned item identical to what Harnessy would write is claimed. One that differs is a conflict and stops the rollout. Unowned items Harnessy doesn't want are left alone.
- If you or the runtime change an owned setting, MCP entry or T3 entry, `apply` restores the declared value. `plan` marks the entry as `! changed since the last rollout` and shows old and new values for recognized safe settings and T3 fields.
- An owned link or generated file changed since the last rollout stops the rollout.
- Harnessy never writes through a symlink in a harness dir, so a symlinked `skills/`, `agents/` or OpenCode `config/`, or a symlinked file it writes, stops the rollout.
- Each existing file in a harness dir is copied byte for byte to `~/.local/state/harnessy/backups/<harness>/<path>.<n>` before it is replaced, and T3's files to `~/.local/state/harnessy/t3/backups/`. Backups can hold secrets, and are never pruned. Unchanged files keep their bytes, mode and mtime.
- A removed harness file means the harness is forgotten: nothing is removed from it, and its record is kept and ignored.

Runtimes and T3 rewrite their own files, so roll out while the harness and T3 are not running.

## Cutover from agent-config

A manual checklist, once per machine. Keep agent-config and Skillshare from running again afterwards.

1. Remove the `~/.config/skillshare` link and the `~/.agents/skills` link.
2. Uninstall the Codex plugins Skillshare installed: jira, ci, code-review, aro-jira, caveman, atlassian, gopls-lsp.
3. In each existing harness dir, replace a symlinked `skills/`, `agents/` or OpenCode `config/` with a real dir, removing the link and not its target, and replace symlinked files Harnessy writes, such as `CLAUDE.md` or `settings.json`. Single links inside `skills/` and `agents/` may stay: one to content identical to what the harness declares is claimed and repointed. Delete dangling links, which are conflicts, and links to skills no harness declares, which would stay.
4. Write the config dir:
   - own skills into `catalog/skills/`, and personal custom agents into `catalog/agents/` in Claude format;
   - vendored upstream skills as sources in `catalog/sources.yaml`, then `harnessy update --lock-only`;
   - plugins with `harnessy import <repo> <plugin>`;
   - MCP servers, bundles, and one harness file per existing harness dir, with a `t3` block for each instance you want to register. Use `apiKeyFile` for Claude credentials. In `catalog/mcp.yaml`, use `bearerTokenFile` for HTTP tokens and `env` entries with `fromFile` for stdio secrets.
5. Run `harnessy check`, then `harnessy plan` against the live dirs. `plan` stops at the first conflict: change the declaration or remove the unowned item, and repeat until it passes.
6. Quit T3 and the harnesses, then run `harnessy apply`.
7. T3 starts a new OpenCode instance disabled: enable it once in T3's UI.

Unowned hand-made items, such as the agents in `~/.codex/agents`, stay as they are.

**Known leak:** Codex and OpenCode always read `~/.agents/skills` as well, and it can't be turned off. Anything written there reaches every Codex and OpenCode harness, so keep it empty. Use `harnessy start <name>` or the registered T3 instance to launch OpenCode with the harness’s isolation variables.
