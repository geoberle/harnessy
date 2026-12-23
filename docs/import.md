# Import

`harnessy import <repo> <plugin>` turns a plugin from a Claude marketplace repo into ordinary catalog entries. After the import, the catalog knows no plugin, only the skills, agents and MCP servers it provided. Nothing is rolled out: review with `harnessy plan`, then run `harnessy apply`.

## Reading the plugin

import fetches the repo into the source cache, as [sources](sources.md) describes, and pins it to one commit:

- `--ref`, a full commit SHA or a tag;
- else the ref `sources.yaml` declares for the repo, if it does; a `--ref` that differs from it fails, so the skills already taken from the repo never move unseen;
- else upstream HEAD, written as a full commit SHA.

It finds the plugin by name in `.claude-plugin/marketplace.json`. The plugin's `source` must be a dir of the same repo: a `./` path, or a bare name below `metadata.pluginRoot`. A plugin at the repo root, or in another repo, can't be imported. `<plugin dir>/.claude-plugin/plugin.json` is optional; without it, the marketplace entry is the manifest, and with it, the entry's component paths add to the manifest's. Files of the plugin are read without following a link out of the plugin dir.

## What it imports

- **Skills** become paths of the repo's source in `catalog/sources.yaml`, and the lock records their hashes. import takes every `<name>/SKILL.md` dir in `skills/`, plus each dir the manifest's `skills` lists, which is a skill dir itself or holds skill dirs. A plugin with only a `SKILL.md` at its root is one skill, named after the plugin dir. A skill that uses `${CLAUDE_PLUGIN_ROOT}` is imported only where a source can [rewrite it](sources.md): at `<plugin dir>/skills/<name>`, referring only to the plugin's skills that import takes too.
- **Agents** are copied into `catalog/agents/<name>.md`, named after their frontmatter `name`. They are ordinary own agents from then on: neither pinned nor hashed, and `update` doesn't refresh them. import takes the `.md` files the manifest's `agents` lists, or else every `.md` file below `agents/`.
- **MCP servers** from `.mcp.json`, then from the manifest's `mcpServers` (inline, or a JSON file), become entries of `catalog/mcp.yaml`; a server declared later replaces one of the same name. An http server keeps its `url` and its literal `headers`. A stdio server keeps its `command`, `args` and literal `env` values. A server's `timeout`, a whole number of milliseconds, becomes its `toolTimeout`. import prints the url or the command line of each, since upstream chose what it runs, but never a header value, which may be a secret: move a secret into a `fromFile` reference, as [MCP servers](mcp.md) describes.

Comments in `sources.yaml` and `mcp.yaml` survive, but the files are written back in a canonical layout.

## What it leaves out

import reports, and doesn't import:

- commands, hooks, LSP servers and output styles, which the catalog has no kind for;
- a skill that uses `${CLAUDE_PLUGIN_ROOT}` where a source can't rewrite it;
- an MCP server the catalog can't express: a type other than http or stdio (such as sse), a field other than those above, `headersHelper`, a header or a `timeout` the [catalog rejects](mcp.md), such as a `timeout` under 1000, any `${...}` substitution in a url, command, args, env or header, `${CLAUDE_PLUGIN_ROOT}` and `Authorization: Bearer ${VAR}` included, any `{env:...}` or `{file:...}` reference in env or a header, or a name that is empty or holds control characters;
- an agent the catalog doesn't accept (without a name, description or body), or one that relies on what Claude does only for plugin agents: it sets `hooks`, `mcpServers`, `permissionMode` or `initialPrompt`, which Claude ignores for plugin agents but would honour for a catalog agent, or it uses `${CLAUDE_PLUGIN_ROOT}` or `${user_config...}`.

## Name collisions

A skill, agent or MCP server whose name the catalog already has for that kind fails the import. Rename it with a repeatable `--as`:

```
harnessy import --as skill:ci-fix=upstream-ci-fix --as agent:reviewer=ci-reviewer --as mcp:ci=ci-upstream <repo> ci
```

A renamed skill gets `as:` in `sources.yaml`. A renamed agent's frontmatter `name` line is rewritten, since an agent's name must match its file name. A rename of a name the plugin doesn't provide fails. Two skills or agents that the plugin provides under the same name fail too, since `--as` would rename both alike.

import writes nothing to the config dir unless every check passes and every fetch succeeds. It writes the new agent files, then `mcp.yaml`, then `sources.yaml` and the lock; if a write fails, it removes the agent files it created and puts back the content of the files it changed.
