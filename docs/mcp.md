# MCP servers

MCP servers are declared once in the catalog and referenced by name from harness files and bundles. Each harness gets them as entries in its runtime's native MCP config.

## catalog/mcp.yaml

```yaml
github:
  type: http
  url: https://api.githubcopilot.com/mcp/
  bearerTokenEnv: GITHUB_TOKEN   # optional: env var holding the bearer token
local:
  type: stdio
  command: local-mcp
  args: [--verbose]              # optional
  env:                           # optional
    LOG_LEVEL: debug             # a literal
    GITHUB_TOKEN: {fromEnv: GITHUB_TOKEN}   # passed on from the launch env
```

An `http` server needs `url` and takes no `command`, `args` or `env`; a `stdio` server needs `command` and takes no `url` or `bearerTokenEnv`. `bearerTokenEnv` must be an env var name. There is no target list: a harness gets the servers it names in `mcp:`, plus the `mcp` members of its bundles.

An `env` value is a string or `fromEnv`; quote numbers and bools to make them strings. A `fromEnv` value must name its own key, since Codex passes a variable on only under its own name: to hand a server `GH_TOKEN`, set `GH_TOKEN` in the harness [env](t3.md#env), for instance `GH_TOKEN: {fromFile: ~/.secrets/github}`.

The bearer token and `fromEnv` values are never read or written. Each runtime gets a reference to the env var in its own syntax, and reads the value from its launch env:

| Runtime  | Native file                             | Entry                       | Bearer token                                   | `VAR: {fromEnv: VAR}`            |
| -------- | --------------------------------------- | --------------------------- | ---------------------------------------------- | -------------------------------- |
| claude   | `<dir>/.claude.json`                    | `mcpServers.<name>`         | header `Authorization: Bearer ${VAR}`          | `env` `VAR: "${VAR}"`            |
| codex    | `<dir>/config.toml`                     | `[mcp_servers.<name>]`      | `bearer_token_env_var = "VAR"`                 | `env_vars = ["VAR"]`             |
| opencode | `<dir>/config/opencode/opencode.json`   | `mcp.servers.<name>`        | header `Authorization: Bearer {env:VAR}`       | `environment` `VAR: "{env:VAR}"` |

Literal `env` values are written as they are, so keep secrets in `fromEnv`.

## Ownership

These files belong to the runtime too, and Codex and OpenCode keep the harness's [settings](settings.md) in them as well, so Harnessy owns only its entries. The rollout record lists each owned entry by file and key, with the content hash of the value Harnessy wrote. A rollout:

- creates a declared entry that is missing, and adopts one that is already identical;
- resets an owned entry that differs to the declaration, whether its server changed in the catalog or the entry was edited since the last rollout, which `plan` marks `(changed since the last rollout)` without showing values;
- removes an owned entry the harness no longer references, and leaves the maps around it, even empty ones;
- stops, before writing anything, when an owned entry it would remove differs from what it wrote last, or when an entry it doesn't own has a declared name but a different value.

Everything else in the file is kept. A file with nothing to set or remove keeps its bytes. A rewritten file keeps its values but not its formatting: JSON comes out with sorted keys and two-space indents, and TOML with sorted keys and without comments. A native file that doesn't parse stops the rollout, which includes an `opencode.json` with comments, and so does one that is a symlink or lies behind a symlinked dir. A new native file is created with mode 0600, since the runtime keeps its own state in it; an existing one keeps its mode, and is copied byte for byte to `~/.local/state/harnessy/backups/<harness>/<path>.<n>` before it is rewritten.

The runtime rewrites these files itself, Claude while it runs, so roll out while the harness is not running. Otherwise one of the two writes can be lost.

A harness whose harness file is gone keeps its entries: Harnessy forgets the harness and removes nothing.
