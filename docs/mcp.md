# MCP servers

MCP servers are declared once in the catalog and referenced by name from harness files and bundles. Each harness gets them as entries in its runtime's native MCP config.

## catalog/mcp.yaml

```yaml
github:
  type: http
  url: https://api.githubcopilot.com/mcp/
  bearerTokenFile: ~/.secrets/github  # optional
  headers:                            # optional
    X-Tenant: hearth
    X-Api-Key: {fromFile: ~/.secrets/api-key}
  startupTimeout: 30s                 # optional
  toolTimeout: 5m                     # optional
local:
  type: stdio
  command: local-mcp
  args: [--verbose]                   # optional
  cwd: ~/src/local-mcp                # optional
  env:                                # optional
    LOG_LEVEL: debug
    API_KEY: {fromFile: ~/.secrets/local}
```

An `http` server needs `url` and can take `bearerTokenFile` and `headers`. `bearerTokenFile` is shorthand for an `Authorization: Bearer` header, so a server can't also declare an `Authorization` header, and header names that differ only in case are rejected too. A `stdio` server needs `command` and can take `args`, `cwd` and `env`; `cwd` is absolute or starts with `~/`. A harness gets the servers it names in `mcp:` plus the `mcp` members of its bundles.

An `env` or `headers` value is a literal string or a `fromFile` reference. Quote numbers and bools to make them strings. Harnessy rejects literals containing `${...}`, `{env:...}` or `{file:...}` anywhere in the string because runtimes expand them differently, and header literals with control characters. Literals go straight into the native file, so use `fromFile` for secrets. An env key with `fromFile` must be a shell variable name, and a header name must be a valid HTTP field name.

`startupTimeout` and `toolTimeout` are durations such as `30s` or `5m`, written with a unit. `startupTimeout` must be positive and `toolTimeout` at least `1s`: Claude's per-server timeout has a 1000 ms minimum, and a shorter tool timeout is almost certainly a mistake. Harnessy writes a timeout only when it is declared, so an undeclared one keeps the runtime's default.

## Secret files

Use an absolute path or one starting with `~/`. Harnessy checks that each file is regular, non-empty and inaccessible to group and others (for example, mode 0600). It must hold one non-empty UTF-8 line, optionally ending in a single LF. Control characters, double quotes and backslashes would make the header helper's JSON unsafe and are rejected for every secret file.

Harnessy reads the file to validate it. Only the absolute path goes into the native config. Secret values stay out of command output and rollout records.

| Runtime  | Native file and entry | HTTP secret header | Stdio secret |
| -------- | --------------------- | ------------------ | ------------ |
| claude   | `<dir>/.claude.json` → `mcpServers.<name>` | `headersHelper` | `/bin/sh` wrapper |
| codex    | `<dir>/config.toml` → `[mcp_servers.<name>]` | `http_headers_helper` | `/bin/sh` wrapper |
| opencode | `<dir>/config/opencode/opencode.json` → `mcp.servers.<name>` | `{file:<path>}` in the header value | `environment` value `{file:<path>}` |

The header helper reads the files and prints every header of the server, literal ones included, as one JSON object when the runtime connects, so nothing relies on how a runtime merges static headers with helper output. The wrapper reads each file, exports the variable and runs the original command with its arguments. A server with only literal values runs directly.

## Rendering

| | Claude | Codex | OpenCode |
| --- | --- | --- | --- |
| literal headers only | `headers` | `http_headers` | `headers` |
| any file-backed header | `headersHelper` | `http_headers_helper` | `{file:<path>}` in the value |
| `cwd` | `cd` in the `/bin/sh` wrapper | `cwd` | `cwd` |
| `startupTimeout` | dropped, reported by `plan` | `startup_timeout_sec` | `timeout.startup` (ms) |
| `toolTimeout` | `timeout` (ms) | `tool_timeout_sec` | `timeout.execution` (ms) |
| `bearerTokenFile` or any header | — | — | `oauth: false` |

Claude has no per-server startup timeout, so `plan` warns about each server whose `startupTimeout` a Claude harness leaves out. OpenCode gets `oauth: false` so that static auth never falls back to OAuth; Claude and Codex never start OAuth on their own.

## Ownership

These files belong to the runtime too, and Codex and OpenCode keep the harness's [settings](settings.md) in them as well, so Harnessy owns only its entries. The rollout record lists each owned entry by file and key, with the content hash of the value Harnessy wrote. A rollout:

- creates a declared entry that is missing, and claims one that is already identical;
- resets an owned entry that differs to the declaration, whether its server changed in the catalog or the entry was edited since the last rollout, which `plan` marks `! changed since the last rollout` without showing values;
- removes an owned entry the harness no longer references, and leaves the maps around it, even empty ones;
- stops, before writing anything, when an owned entry it would remove differs from what it wrote last, or when an entry it doesn't own has a declared name but a different value.

Everything else in the file is kept. A file with nothing to set or remove keeps its bytes. A rewritten file keeps its values but not its formatting: JSON comes out with sorted keys and two-space indents, and TOML with sorted keys and without comments. A native file that doesn't parse stops the rollout, which includes an `opencode.json` with comments, and so does one that is a symlink or lies behind a symlinked dir. A new native file is created with mode 0600, since the runtime keeps its own state in it; an existing one keeps its mode, and is copied byte for byte to `~/.local/state/harnessy/backups/<harness>/<path>.<n>` before it is rewritten.

The runtime rewrites these files itself, Claude while it runs, so roll out while the harness is not running. Otherwise one of the two writes can be lost.

A harness whose harness file is gone keeps its entries: Harnessy stops rolling it out and removes nothing.
