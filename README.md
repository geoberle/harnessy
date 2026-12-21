<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./assets/logo-dark.svg">
    <img src="./assets/logo.svg" width="520" alt="Harnessy">
  </picture>
</p>

<p align="center">One harness per role: its own Claude Code, Codex or OpenCode, with its own sign-in, skills, agents and MCP servers.</p>

## Why

You use the same coding agent at work and on personal projects. When you
switch accounts, you want your work skills and memories to stay at work
without having to reconfigure your agent.

Harnessy gives each role a **harness** with its own home directory for
Codex, Claude Code or OpenCode. Sign in once per harness, then run
`harnessy start work` or `harnessy start personal`. In Claude Code, for
example, each harness keeps its own [auto memory](https://code.claude.com/docs/en/memory)
even when you open the same repo in both.

Some tools belong in both. Define skills, agents and MCP servers once in
a shared catalog, then pick what each harness gets. Use `tdd` everywhere
and keep your company’s issue tracker in `work`. The same catalog works
with Claude Code, Codex and OpenCode.

## Install

With [Go](https://go.dev/doc/install) installed, run the following in a shell
with Go’s bin directory on your `PATH`.

```sh
go install github.com/geoberle/harnessy@latest
harnessy --help
```

From a checkout, `make install` installs to `~/.local/bin` instead. Override it
with `make install GOBIN=/absolute/path/to/bin`.

## Quickstart

Use Codex, Claude Code or OpenCode for both work and personal projects.
Both harnesses use `tdd` and `grilling`. Each adds one skill from the
[shared catalog](examples/quickstart/catalog) for its own role.

| Harness | Home | Skills |
| --- | --- | --- |
| [`work`](examples/quickstart/harnesses/work.yaml) | `~/.harnessy/work` | `tdd`, `grilling`, `code-review` |
| [`personal`](examples/quickstart/harnesses/personal.yaml) | `~/.harnessy/personal` | `tdd`, `grilling`, `3dprinting` |

### 1. Download the example

Start with a fresh Harnessy config and unused homes for both roles.
The [lockfile](examples/quickstart/harnessy.lock) pins three skills from
[Matt Pocock’s collection](https://github.com/mattpocock/skills). The example
also includes a local [`3dprinting` skill](examples/quickstart/catalog/skills/3dprinting/SKILL.md).

```sh
config="${HARNESSY_CONFIG:-$HOME/.config/harnessy}"
base="https://raw.githubusercontent.com/geoberle/harnessy/main/examples/quickstart"
mkdir -p "$(dirname "$config")" && mkdir "$config" &&
for file in catalog/sources.yaml catalog/skills/3dprinting/SKILL.md \
            harnessy.lock harnesses/work.yaml harnesses/personal.yaml; do
  curl -fsSL --create-dirs "$base/$file" -o "$config/$file" || break
done
```

If you already have a checkout, copy `examples/quickstart` to a new
`~/.config/harnessy` directory instead. If you set `HARNESSY_CONFIG`,
use that path for the config throughout this guide.

### 2. Choose your agent

In the config directory, set `runtime` in both `harnesses/work.yaml` and
`harnesses/personal.yaml` to `codex` (the example default),
`claude` or `opencode`. Keep the two `dir` values distinct.

```sh
harnessy plan
```

Check that the plan lists the homes and skills above. `pending fetch` is
normal on the first run. The next command applies **every harness in the
config** without prompting. It uses Git to fetch the skills and runs the
agent’s installer if the binary is missing from your `PATH`.

```sh
harnessy apply
```

### 3. Switch roles

From a project directory, start `work` and sign in with your work account.

```sh
harnessy start work
```

Look for `tdd`, `grilling` and `code-review` in the agent’s skill list.
Exit the agent, then start `personal` and sign in with your own account.

```sh
harnessy start personal
```

You should still see `tdd` and `grilling`, now alongside `3dprinting`.
Run `harnessy start work` to switch back. Each harness keeps its own sign-in.
You only need to run `plan` and `apply` again when you change the configuration.

## Give the harness instructions (optional)

To give your agent guidance across every project you open with `work`,
create `~/.config/harnessy/instructions.md` next to `harnessy.lock`. For example:

```markdown
When fixing a bug, start with a failing regression test.
Before you finish, tell me which tests you ran and what passed.
```

Add this top-level line to `harnesses/work.yaml` alongside `runtime` and `dir`.

```yaml
instructions: instructions.md
```

Harnessy resolves the path from the config directory. Close the running
harness, then preview and apply the change.

```sh
harnessy plan
harnessy apply
```

Harnessy writes the [instructions file for your agent](docs/settings.md#instructions)
in `~/.harnessy/work`. Edit the source `instructions.md` and reapply
whenever you want to change the guidance.

## Use the harness in T3 Code (optional)

To make `work` available in [T3 Code](https://github.com/pingdotgg/t3code),
add this top-level block to `harnesses/work.yaml`.

```yaml
t3:
  enabled: true
  displayName: Work
```

The provider ID defaults to `work`, the harness filename without `.yaml`.
If you already use this harness in T3 Code, [set `t3.id` to the existing
provider ID](docs/t3.md#claim-an-existing-provider) to keep your sessions attached.

**Quit T3 Code before applying.** Even with `--config`, Harnessy updates your
regular T3 Code settings in `~/.t3/userdata/settings.json`. Check the provider
ID and home directory in the plan before you apply.

```sh
harnessy plan
harnessy apply
```

Reopen T3 Code and select **Work**. It uses the same `~/.harnessy/work` home
as `harnessy start work`. See the [T3 Code guide](docs/t3.md) to add custom
models, mark favorites or hide models.

## Reading a plan

Use `NO_COLOR=1 harnessy plan` for plain output.
Without `--config`, Harnessy uses `$HARNESSY_CONFIG` or defaults to `~/.config/harnessy`.

| Marker | What to check |
| --- | --- |
| `+` create | Is this the right path or provider? |
| `=` claim | The item already matches. Harnessy will manage it from now on. |
| `~` update | Check both values. A manual edit may be overwritten. |
| `-` remove | Confirm you no longer need the item. |
| `!` warning | Check for drift, pending downloads, a missing runtime binary or fields the runtime drops. |

A `forget` entry means Harnessy stops managing the item and leaves it in place.

## Customize your setup

- **Grow the catalog.** See the [config guide](docs/config.md) for local
  skills, agents and reusable bundles.
- **Configure the runtime.** Add [settings and instructions](docs/settings.md)
  or [MCP servers](docs/mcp.md). Keep secrets in private files outside the catalog.
- **Bring in more skills.** [Import a marketplace plugin](docs/import.md) or
  [update pinned sources](docs/sources.md). Review the diff before applying.

If you set `bin`, Harnessy runs that exact binary and skips installation.
OpenCode installs to `~/.opencode/bin`. If the first apply fails because the
binary isn’t on your `PATH`, add that directory and run `apply` again.

## Using an existing runtime home?

Back it up first. If an unmanaged file conflicts, compare it with your
declaration before moving anything aside. Removing a harness YAML file leaves
the harness directory on disk. See [ownership and backups](docs/config.md#ownership-and-safety).

Codex and OpenCode also discover skills in `~/.agents/skills`. Check that
directory if unexpected skills appear. Moving from agent-config or Skillshare?
Follow the [cutover checklist](docs/cutover.md).

## Development

Run `make help` for development targets and `make verify` before submitting changes.
