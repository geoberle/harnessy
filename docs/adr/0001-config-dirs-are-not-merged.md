# Config dirs are not merged

A machine can have several config dirs, such as a personal one on GitHub and a work one hosted elsewhere, which only ever meet on that machine. Each config dir is applied by its own run, is self-contained, and owns the harnesses it rolls out: a harness never references another config dir's catalog, and a config dir can't roll out to a harness, harness dir or T3 provider that another config dir owns. A harness changes owner only through an explicit transfer.

## Considered Options

- **A union of config dirs with one shared namespace.** Rejected: it couples repos that have nothing in common but the machine, and it brings back the overlay semantics (which file wins, how to null out an entry) that Harnessy deliberately has none of.
- **Moving a harness by deleting its rollout record by hand.** Rejected: the record is the only basis for removing anything, so the items it lists become orphans that neither config dir will ever remove.

## Consequences

- Resource names only need to be unique within one config dir; the same skill or agent can exist in both.
- Harness names and T3 provider IDs are effectively unique across all config dirs on the machine, because ownership refuses a second owner. Harness dirs are kept further apart: none can equal, contain or sit inside a harness dir that another config dir has rolled out, or that config dir itself.
- Moving a harness between config dirs needs a transfer, not a copy of the harness file.
