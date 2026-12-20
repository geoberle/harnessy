<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./assets/logo-dark.svg">
    <img src="./assets/logo.svg" width="520" alt="Harnessy">
  </picture>
</p>

<p align="center">Give Claude Code, Codex or OpenCode a separate profile for each project or role.</p>

Describe a profile in YAML, preview the changes, then start it in any project.
Harnessy manages each runtime’s own config files. You can keep your profiles
in Git and share skills across them without copying skill files into your repo.
You can also [register a profile in T3 Code](#use-the-profile-in-t3-code-optional)
to use the same skills and instructions from the CLI and T3 Code.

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

Start in a project you already work on. You’ll create a Claude Code profile
called `work` with two of [Matt Pocock’s skills](https://github.com/mattpocock/skills).
Use `grill-me` to sharpen a feature idea and `tdd` to build it test-first.

You’ll need Git to fetch the skills. If Claude Code is missing from your
`PATH`, `apply` uses its upstream installer, which needs `curl` and `bash`.

### 1. Explore the two files

The [quickstart example](examples/quickstart) contains just two YAML files.
[`catalog/sources.yaml`](examples/quickstart/catalog/sources.yaml) pins both
skills to the same Git commit.

```yaml
sources:
  - repo: https://github.com/mattpocock/skills.git
    ref: d65391149dbb5fe76478e76fa8d5122b2aa5a70e
    paths:
      - path: skills/productivity/grill-me
      - path: skills/engineering/tdd
```

[`harnesses/work.yaml`](examples/quickstart/harnesses/work.yaml) gives the
`work` profile its own Claude Code home. Each skill name matches the last
part of a path above.

```yaml
runtime: claude
dir: ~/.claude-work
skills:
  - grill-me
  - tdd
```

### 2. Download the example

Run these commands from your project directory. Choose a fresh location for
`config` and make sure `~/.claude-work` is available for the new profile.

```sh
config="$HOME/harnessy-demo"
base="https://raw.githubusercontent.com/geoberle/harnessy/main/examples/quickstart"
curl -fsSL --create-dirs "$base/catalog/sources.yaml" -o "$config/catalog/sources.yaml"
curl -fsSL --create-dirs "$base/harnesses/work.yaml" -o "$config/harnesses/work.yaml"
```

If you already have a Harnessy checkout, you can copy the example instead.

```sh
config="$HOME/harnessy-demo"
cp -R examples/quickstart "$config"
```

### 3. Fetch and preview

```sh
harnessy update --config "$config" --lock-only
harnessy check --config "$config"
harnessy plan --config "$config"
```

`update --lock-only` fetches the skills into the cache and writes
`harnessy.lock` without changing the pinned commit. Keep that file alongside
the two YAML files in Git. Anyone with a copy can skip the update step.

`check` and `plan` are read-only. Look for both skills under
`~/.claude-work/skills/` in the plan. **Review every harness in the config
directory.** The next step applies them all without prompting.

### 4. Apply and start

Close any affected runtimes first. Quit T3 Code too if its settings will change.

```sh
harnessy apply --config "$config"
harnessy plan --config "$config"
```

The second plan should say `no changes`. From your project directory, start
the profile. Claude Code may ask you to sign in on first use.

```sh
harnessy start work --config "$HOME/harnessy-demo"
```

Try this in Claude Code, then switch to `/tdd` once you’ve settled on a design.

```text
/grill-me I want to add CSV export to this project. Help me decide what the first version should include.
```

`start` uses the last applied profile. After editing the YAML, run `plan` and
`apply` again. If you change the source paths or pin, run `update --lock-only`
first. A plain `update` moves the pin to the latest upstream commit.

## Give the profile instructions (optional)

To give Claude Code guidance across every project you open with `work`,
create `~/harnessy-demo/instructions.md` next to `harnessy.lock`. For example:

```markdown
When fixing a bug, start with a failing regression test.
Before you finish, tell me which tests you ran and what passed.
```

Add this top-level line to `harnesses/work.yaml` alongside `runtime` and `dir`.

```yaml
instructions: instructions.md
```

Harnessy resolves the path from the config directory. Close the running
profile, then preview and apply the change.

```sh
harnessy plan --config "$HOME/harnessy-demo"
harnessy apply --config "$HOME/harnessy-demo"
```

Harnessy writes the contents to `~/.claude-work/CLAUDE.md`. Edit the source
`instructions.md` and reapply whenever you want to change the guidance.
See [instructions for Codex and OpenCode](docs/settings.md#instructions)
for their file locations.

## Use the profile in T3 Code (optional)

To make the same Claude Code profile available in [T3 Code](https://github.com/pingdotgg/t3code),
add this top-level block to `harnesses/work.yaml`.

```yaml
t3:
  enabled: true
  displayName: Work
```

The provider ID defaults to `work`, the harness filename without `.yaml`.
If you already use this profile in T3 Code, [set `t3.id` to the existing
provider ID](docs/t3.md#claim-an-existing-provider) to keep your sessions attached.

**Quit T3 Code before applying.** Even with `--config`, Harnessy updates your
regular T3 Code settings in `~/.t3/userdata/settings.json`. Check the provider
ID and home directory in the plan before you apply.

```sh
harnessy plan --config "$HOME/harnessy-demo"
harnessy apply --config "$HOME/harnessy-demo"
```

Reopen T3 Code and select **Work**. It uses the same `~/.claude-work` home
as `harnessy start work`. See the [T3 Code guide](docs/t3.md) to add custom
models, mark favorites or hide models.

## Reading a plan

Use `NO_COLOR=1 harnessy plan --config "$HOME/harnessy-demo"` for plain output.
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

- **Add another profile.** Create a second file in `harnesses/` with its own
  `dir` and choose `claude`, `codex` or `opencode` as the runtime. See the
  [config guide](docs/config.md) for local skills, agents and reusable bundles.
- **Configure the runtime.** Add [settings and instructions](docs/settings.md)
  or [MCP servers](docs/mcp.md). Keep secrets in private files outside the catalog.
- **Bring in more skills.** [Import a marketplace plugin](docs/import.md) or
  [update pinned sources](docs/sources.md). Review the diff before applying.

If you set `bin`, Harnessy runs that exact binary and skips installation.
OpenCode installs to `~/.opencode/bin`. If the first apply fails because the
binary isn’t on your `PATH`, add that directory and run `apply` again.

## Using an existing profile?

Back it up first. If an unmanaged file conflicts, compare it with your
declaration before moving anything aside. Removing a harness YAML file leaves
the profile on disk. See [ownership and backups](docs/config.md#ownership-and-safety).

Codex and OpenCode also discover skills in `~/.agents/skills`. Check that
directory if unexpected skills appear. Moving from agent-config or Skillshare?
Follow the [cutover checklist](docs/cutover.md).

## Development

Run `make help` for development targets and `make verify` before submitting changes.
