# Glossary

**Runtime**: An agent application: Claude Code, Codex or OpenCode. Harnessy knows a fixed set of runtimes.

**Runtime binary**: The executable a runtime runs from. A harness declares it with `bin`, or Harnessy finds it on `PATH`. Apply puts a missing runtime binary on the machine the way its upstream docs declare, and never installs a declared `bin`.

**Harness**: One isolated instance of a runtime, bound to its own harness dir (e.g. claude-personal, enmass, codex). It is declared by a harness file, and the file's presence on a machine creates the harness. Without the file, Harnessy stops rolling out the harness and removes nothing from it; its rollout record stays, so ownership resumes if the file returns.

**Agent**: A subagent definition (e.g. david, steve) that a harness can reference. It never means a harness or a runtime.

**Catalog**: The declared set of resources that harnesses can reference: skills, agents and MCP servers.

**Source**: An upstream repository, pinned to a ref, that provides skills or agents to the catalog.

**Bundle**: A named group of catalog resources, referenced by a harness as one unit.

**Import**: Turning a plugin from a marketplace into ordinary catalog entries. After import, the plugin is gone as a unit; the catalog knows no plugins.
_Avoid_: install (plugins are never installed)

**Config dir**: A directory holding a catalog and harness files, separate from the Harnessy code. A machine can have several; each is applied on its own and owns the harnesses it rolls out.

**Rollout**: Bringing every harness on the machine in line with its declaration: installing what is declared and removing what no longer is.

**Rollout record**: What Harnessy last rolled out to a harness. It belongs to one config dir and is the only basis for removing things from the harness; another config dir can't roll out to that harness until the harness is transferred or forgotten.

**Transfer**: Making a config dir the owner of a harness that another config dir rolled out. The harness keeps its rollout record and everything it owns, so the new owner's next rollout removes what it no longer declares. Transfer is about a whole harness; taking over a single unowned item that already matches is a claim.
_Avoid_: adopt

**Forget**: Abandoning a harness for good by dropping its rollout record, so that no config dir owns it anymore. Everything the record owned stays in place, and nothing will ever remove it. A harness whose harness file is gone is not forgotten.
