# Settings and instructions

A harness file can carry native settings for its runtime, name one instructions file, and, for Claude, name an API key file.

```yaml
runtime: claude
dir: ~/.claude-personal
instructions: instructions/personal.md   # relative to the config dir
apiKeyFile: ~/.secrets/anthropic-key     # claude only; absolute or ~/
settings:
  model: opus
  permissions:
    allow: [Read, Grep]
  statusLine: null                       # removes the key
```

## settings

`settings` is a mapping merged into the runtime's native settings file:

| Runtime  | Settings file                           |
| -------- | --------------------------------------- |
| claude   | `<dir>/settings.json`                   |
| codex    | `<dir>/config.toml`                     |
| opencode | `<dir>/config/opencode/opencode.json`   |

Nested maps merge key by key, while strings, numbers, bools and lists replace what is there. An explicit `null` removes the key, whoever set it. Every other key in the file is kept. Each value that is not a map is one owned entry in the rollout record, as with [MCP servers](mcp.md): a rollout creates a missing one, claims one that is already identical, and resets an owned one that differs to the declaration, whether the declaration changed or the runtime changed the value since. A list is one value, so when a runtime appends to an owned list, as Claude does when you always allow a tool, the next rollout resets the whole list. A key it doesn't own that differs from what is declared stops the rollout.

A key dropped from `settings` stops being managed and stays in the file with its last value, as do the settings in the old dir when a harness dir moves. To clear a key, declare it `null` instead. Declaring `null` for one rollout is also how a key changes between a map and another value, since a rollout never replaces a value it doesn't own as a whole.

`plan` groups settings by file and shows recognized safe values as compact JSON, such as `~ model  "sonnet" → "opus"` or `- permissions.deny  ["WebFetch"]`. Reformatting alone produces no change. Permission rules show tool names and replace arguments with `(…)`. Environment values, values of unknown keys and unexpected value shapes appear as `<redacted>`, including when the runtime changed them or `null` removes them. Keep secrets out of settings.

The key MCP servers live under can't be set here, since MCP servers come from the catalog: `mcpServers` (claude), `mcp_servers` (codex) and `mcp` (opencode). Keys must be non-empty strings, and a map must not be empty, since it would declare nothing. A list can't hold `null`, even inside a map in it, numbers must be finite 64-bit values, and a value YAML reads as a timestamp must be quoted.

Harnessy doesn't check keys or values against the runtime, so a misspelled key or a value of the wrong type is written as declared. The runtimes react differently. Claude ignores an unknown key, and a wrong type makes it drop the whole settings file, permission rules and hooks included, with a warning at startup. `claude doctor` lists such errors under "Invalid settings" but exits 0. Codex refuses to start on a wrong type, and `codex doctor` also reports unknown keys. OpenCode ignores an unknown key and skips a value of the wrong type, which it logs only with `--print-logs`. After a rollout that changes settings, run the doctor of the runtime in the harness's environment, for example `CLAUDE_CONFIG_DIR=~/.claude-personal claude doctor`.

## instructions

`instructions` is a path inside the config dir. Its content is written as the runtime's global instructions file, a generated file like a converted agent: `<dir>/CLAUDE.md` for Claude, `<dir>/AGENTS.md` for Codex, and `<dir>/config/opencode/AGENTS.md` for OpenCode. Dropping `instructions` removes the file.

## apiKeyFile

A Claude harness can name the file holding its API key. Harnessy writes `apiKeyHelper` in `settings.json` as `cat '<path>'`, with the path expanded and quoted for the shell, since Claude runs the helper through `/bin/sh` ([settings reference](https://code.claude.com/docs/en/settings-reference#apikeyhelper)). Unlike a setting, the entry is removed once `apiKeyFile` is dropped, so Claude stops reading the file. `check` fails when the file is missing, empty, not a regular file, or open to its group or others in any way. Setting `apiKeyHelper` in `settings` as well is an error.

## OpenCode service

Every OpenCode harness gets `<dir>/config/opencode/service.json` with `{"disabled":true}`, a generated file. OpenCode's background service listens on one fixed port, so isolated harnesses would otherwise collide on it.
