# Harnessy

Give Claude Code, Codex or OpenCode a separate profile for each project or role.
A YAML file names the runtime, its home directory and the skills, agents and MCP
servers it should use. Harnessy previews the changes, writes the runtime’s own
config files and starts the profile in your current project.

## Install

Install [Go](https://go.dev/doc/install), `curl` and `bash`. From this
checkout, install Harnessy into `~/.local/bin`. Make sure your shell searches
that directory.

```sh
make install
harnessy --help
```

`apply` installs a runtime a harness uses when it is not on your `PATH`, the
way its upstream docs declare. opencode installs to `~/.opencode/bin`, which
may not be on your `PATH` yet, so the first apply may fail and a second run
after a new shell succeeds. A harness that declares `bin` runs that exact
binary, and `apply` never installs it.

To choose another directory, run `make install GOBIN=/absolute/path/to/bin`.
Without Make, use `go install github.com/geoberle/harnessy@latest`.
Run `make help` for development targets and `make verify` before submitting changes.

## Try one profile

Use a fresh directory for your first profile. Create the directory
`~/.config/harnessy/harnesses/` and save this as `work.yaml` inside it.

```yaml
runtime: codex
dir: ~/.codex-work
```

The filename gives you the name `work`. For Claude Code or OpenCode, use
`claude` or `opencode` and choose a different directory for each profile.

```sh
harnessy check
harnessy plan
```

Both commands are read-only. For this example, expect a new directory at
`~/.codex-work`. **Review every harness in the plan.** A rollout covers the
whole config directory and proceeds without prompting.

| Marker | What to check |
| --- | --- |
| `+` create | Is this the right path or provider? |
| `=` claim | The item already matches. Harnessy will manage it from now on. |
| `~` update | Check both values. A manual edit may be overwritten. |
| `-` remove | Confirm you no longer need the item. |
| `!` warning | Check for drift, pending downloads, a missing runtime binary or fields the runtime drops. |

Use `NO_COLOR=1 harnessy plan` for plain output. A `forget` entry means
Harnessy stops managing the item and leaves it in place.

If anything looks unexpected, stop and edit the YAML. Once the plan looks
right, close affected runtimes. Quit T3 too if its settings will change.

```sh
harnessy apply
harnessy plan
```

The second plan should show `no changes`. From your project directory, run
`harnessy start work`. The runtime may ask you to sign in on first use.
`start` uses the existing profile and never applies pending changes.

## Add your tools

- Put a skill in `catalog/skills/review/SKILL.md` under the config directory.
  Add `skills: [review]` to the harness file. See [catalog layout and bundles](docs/config.md)
  for agents and reusable groups.
- Configure [settings and instructions](docs/settings.md) or [MCP servers](docs/mcp.md).
  Keep secrets in private files outside the catalog.
- Use [import](docs/import.md) for a marketplace plugin or [update](docs/sources.md)
  to refresh pinned skills. Both need Git. Review the changes before rolling them out.
- [T3 registration](docs/t3.md) is optional. For an existing provider, match
  `t3.id` to its current ID or you may create a duplicate.

## Using an existing profile?

Back it up first. If an unmanaged file conflicts, compare it with your
declaration before moving anything aside. Removing a harness YAML file leaves
the profile on disk. See [ownership and backups](docs/config.md#ownership-and-safety).

Codex and OpenCode also discover skills in `~/.agents/skills`. Check that
directory if unexpected skills appear. Moving from agent-config or Skillshare?
Follow the [cutover checklist](docs/cutover.md).
