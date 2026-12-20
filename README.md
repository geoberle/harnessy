# Harnessy

Give Claude Code, Codex or OpenCode a separate profile for each project or role.
A YAML file names the runtime, its home directory and the skills, agents and MCP
servers it should use. Harnessy previews every change, writes the runtime's own
config files and starts the profile.

## Why

An agent runtime keeps one config per app. A single `~/.claude` serves work and
personal at once, and hand-copied skills drift between them. Harnessy turns each
profile into a declaration instead: a YAML file in a config directory. Its
presence creates the harness, `plan` shows exactly what would change, and
`apply` makes it so.

## How it works

Everything Harnessy knows lives in one **config dir**, `~/.config/harnessy` by
default:

```
catalog/                     skills, agents and MCP servers harnesses reference
harnesses/<name>.yaml        one harness per file, named after the file
```

A harness names its runtime, a dedicated home directory like `~/.codex-work`,
and the catalog resources to link into it. Each profile keeps its own settings,
MCP config and sign-in. Delete the YAML and Harnessy forgets the harness but
removes nothing from disk.

## Install

Install [Go](https://go.dev/doc/install), put the runtime you want to use on
your `PATH`, then install into `~/.local/bin` (make sure your shell searches
it):

```sh
make install
harnessy --help
```

To choose another directory, run `make install GOBIN=/absolute/path/to/bin`.
Without Make, use `go install github.com/geoberle/harnessy@latest`.

## Quickstart

Save this as `~/.config/harnessy/harnesses/work.yaml`:

```yaml
runtime: codex
dir: ~/.codex-work
```

The filename gives you the harness name `work`. For Claude Code or OpenCode,
use `claude` or `opencode` and choose a different directory per profile.

`harnessy check` validates the config dir and `harnessy plan` previews the
rollout. Both are read-only:

```console
$ harnessy plan
+ create   - remove   ~ update   = claim (already matches)   ! warning

work · ~/.codex-work
  + dir
```

Review every harness in the plan. A rollout covers the whole config directory
and proceeds without prompting. If anything looks unexpected, edit the YAML and
plan again. When the plan is right, close affected runtimes — and T3 if its
settings will change — then apply:

```sh
harnessy apply
harnessy plan    # should show no changes
```

From any project directory, start the profile:

```sh
harnessy start work
```

`start` uses the existing profile and never applies pending changes. The
runtime may ask you to sign in on first use.

## Reading the plan

| Marker | What to check |
| --- | --- |
| `+` create | Is this the right path or provider? |
| `=` claim | The item already matches. Harnessy will manage it from now on. |
| `~` update | Check both values. A manual edit may be overwritten. |
| `-` remove | Confirm you no longer need the item. |
| `!` warning | Drift, pending downloads or fields the runtime drops. |

A `forget` entry means Harnessy stops managing the item and leaves it in place.

## Commands

| Command | What it does |
| --- | --- |
| `check` | Validate the config dir. No writes, no network. |
| `plan` | Preview the rollout as a diff. No writes. |
| `apply` | Roll out every harness. |
| `start <name>` | Start a harness in the current directory. |
| `import <repo> <plugin>` | Turn a marketplace plugin into catalog entries. |
| `update` | Move sources to upstream HEAD or lock their refs. |

## Add your tools

- Drop a skill into `catalog/skills/<name>/SKILL.md` or an agent into
  `catalog/agents/<name>.md`, then reference them by name.
  [Bundles](docs/config.md) group them.
- Declare [MCP servers](docs/mcp.md) in the catalog and [settings,
  instructions and API keys](docs/settings.md) per harness. Keep secrets in
  private files outside the catalog.
- Take upstream skills from pinned git repos with [sources](docs/sources.md)
  or convert a marketplace plugin with [import](docs/import.md). Review
  changes before rolling them out.
- [T3 registration](docs/t3.md) is optional. For an existing provider, match
  `t3.id` to its current ID or you may create a duplicate.
- Codex and OpenCode also discover skills in `~/.agents/skills`. Check that
  directory if unexpected skills appear.

## Ownership and safety

Harnessy owns only what it wrote. Each rollout records every link, file and
native entry it created, with a content hash. An item that already matches is
claimed; an unmanaged item that differs stops the rollout. An owned entry
changed since the last rollout is restored to the declaration. Every replaced
file is backed up first, and Harnessy never writes through a symlink. Details
in [ownership and safety](docs/config.md#ownership-and-safety).

Migrating an existing profile? Back it up first and follow the
[cutover checklist](docs/cutover.md).

## Docs

| Doc | Covers |
| --- | --- |
| [config](docs/config.md) | Config dir, harness files, bundles, ownership |
| [settings](docs/settings.md) | Native settings, instructions, API keys |
| [mcp](docs/mcp.md) | MCP servers and secret files |
| [sources](docs/sources.md) | Pinned upstream skills |
| [import](docs/import.md) | Marketplace plugins as catalog entries |
| [t3](docs/t3.md) | T3 Code provider registration |
| [cutover](docs/cutover.md) | Moving from agent-config or Skillshare |