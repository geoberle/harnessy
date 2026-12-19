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
  env:                           # optional, written as literal values
    LOG_LEVEL: debug
```

An `http` server needs `url` and takes no `command`, `args` or `env`; a `stdio` server needs `command` and takes no `url` or `bearerTokenEnv`. `bearerTokenEnv` must be an env var name. There is no target list: a harness gets the servers it names in `mcp:`, plus the `mcp` members of its bundles.

The bearer token is never written. Each runtime gets a reference to the env var in its own syntax, and reads the token from its launch env:

| Runtime  | Native file                             | Entry                       | Bearer token                                   |
| -------- | --------------------------------------- | --------------------------- | ---------------------------------------------- |
| claude   | `<dir>/.claude.json`                    | `mcpServers.<name>`         | header `Authorization: Bearer ${VAR}`          |
| codex    | `<dir>/config.toml`                     | `[mcp_servers.<name>]`      | `bearer_token_env_var = "VAR"`                 |
| opencode | `<dir>/config/opencode/opencode.json`   | `mcp.servers.<name>`        | header `Authorization: Bearer {env:VAR}`       |

Values in `env` are written as they are, so keep secrets out of them.

## Ownership

These files belong to the runtime too, and Codex and OpenCode keep the harness's [settings](settings.md) in them as well, so Harnessy owns only its entries. The rollout record lists each owned entry by file and key, with the content hash of the value Harnessy wrote. A rollout:

- creates a declared entry that is missing, and adopts one that is already identical;
- updates an owned entry whose server changed in the catalog;
- removes an owned entry the harness no longer references, and leaves the maps around it, even empty ones;
- stops, before writing anything, when an entry it would write or remove differs from what it wrote last, or when an entry it doesn't own has a declared name but a different value.

Everything else in the file is kept. A file with nothing to set or remove keeps its bytes. A rewritten file keeps its values but not its formatting: JSON comes out with sorted keys and two-space indents, and TOML with sorted keys and without comments. A native file that doesn't parse stops the rollout, which includes an `opencode.json` with comments, and so does one that is a symlink or lies behind a symlinked dir. A new native file is created with mode 0600, since the runtime keeps its own state in it; an existing one keeps its mode, and is copied byte for byte to `~/.local/state/harnessy/backups/<harness>/<path>.<n>` before it is rewritten.

The runtime rewrites these files itself, Claude while it runs, so roll out while the harness is not running. Otherwise one of the two writes can be lost.

A harness whose harness file is gone keeps its entries: Harnessy forgets the harness and removes nothing.
