# Cutover from agent-config

Migrate one machine at a time. Back up your profiles and stop the old rollout
before handing those directories to Harnessy.

1. Copy your own skills into `catalog/skills/` and Claude-format agents into
   `catalog/agents/`. Declare upstream skills in [sources.yaml](sources.md)
   and run `harnessy update --lock-only`. For marketplace plugins, use
   [`harnessy import <repo> <plugin>`](import.md) and review any skipped items.
2. Write [one harness file](config.md) per existing profile. Keep the original
   directory to keep its login and history. Match each existing [T3 provider
   ID](t3.md) with `t3.id` to avoid duplicates. Move credentials into private
   files using [`apiKeyFile`](settings.md) or [MCP file references](mcp.md).
3. Review the links at `~/.config/skillshare` and `~/.agents/skills`. Move old
   links aside once their replacements are ready. Keep the targets intact.
   Codex and OpenCode both discover skills through `~/.agents/skills`.
4. Check for duplicate Skillshare plugins in Codex (jira, ci, code-review,
   aro-jira, caveman, atlassian, gopls-lsp). Verify replacements before
   uninstalling any plugin.
5. Run `harnessy check` and `harnessy plan`. Resolve conflicts one at a time.
   Back up conflicting files before moving them aside. Replace symlinked
   parent directories such as `skills/` or `agents/` with real directories.
   Individual links to identical content can be claimed and repointed.
6. Close affected runtimes and T3. Review the full plan again before running
   `harnessy apply`. Confirm a second plan shows no changes.
7. Test each profile with `harnessy start <name>`. If you registered a new
   OpenCode instance in T3, enable it once in the T3 UI.
