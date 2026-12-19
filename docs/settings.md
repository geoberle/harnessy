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

Nested maps merge key by key, while strings, numbers, bools and lists replace what is there. An explicit `null` removes the key, whoever set it. Every other key in the file is kept. Each value that is not a map is one owned entry in the rollout record, as with [MCP servers](mcp.md): a rollout creates a missing one, adopts one that is already identical, and resets an owned one that differs to the declaration, whether the declaration changed or the runtime changed the value since. A list is one value, so when a runtime appends to an owned list, as Claude does when you always allow a tool, the next rollout resets the whole list. A key it doesn't own that differs from what is declared stops the rollout.

A key dropped from `settings` stops being managed and stays in the file with its last value, as do the settings in the old dir when a harness dir moves. To clear a key, declare it `null` instead. Declaring `null` for one rollout is also how a key changes between a map and another value, since a rollout never replaces a value it doesn't own as a whole.

`plan` shows settings by key path with their values, as compact JSON: `create setting model in settings.json: "opus"`, `update setting model in settings.json: "sonnet" → "opus"`, `remove setting statusLine in settings.json: {...}`. An update that resets a value changed since the last rollout ends in `(changed since the last rollout)`. Values are compared, not bytes, so reformatting a file changes nothing. Values are shown as they are, including the one a `null` removes, so keep secrets out of settings.

The key MCP servers live under can't be set here, since MCP servers come from the catalog: `mcpServers` (claude), `mcp_servers` (codex) and `mcp` (opencode). Keys must be non-empty strings, and a map must not be empty, since it would declare nothing. A list can't hold `null`, even inside a map in it, numbers must be finite 64-bit values, and a value YAML reads as a timestamp must be quoted.

## instructions

`instructions` is a path inside the config dir. Its content is written as the runtime's global instructions file, a generated file like a converted agent: `<dir>/CLAUDE.md` for Claude, `<dir>/AGENTS.md` for Codex, and `<dir>/config/opencode/AGENTS.md` for OpenCode. Dropping `instructions` removes the file.

## apiKeyFile

A Claude harness can name the file holding its API key. Harnessy writes `apiKeyHelper` in `settings.json` as `cat '<path>'`, with the path expanded and quoted for the shell, since Claude runs the helper through `/bin/sh` ([settings reference](https://code.claude.com/docs/en/settings-reference#apikeyhelper)). Unlike a setting, the entry is removed once `apiKeyFile` is dropped, so Claude stops reading the file. `check` fails when the file is missing, empty, not a regular file, or open to its group or others in any way. Setting `apiKeyHelper` in `settings` as well is an error.

## OpenCode service

Every OpenCode harness gets `<dir>/config/opencode/service.json` with `{"disabled":true}`, a generated file. OpenCode's background service listens on one fixed port, so isolated harnesses would otherwise collide on it.
