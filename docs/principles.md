# Principles

These are the rules the design follows. They describe how Launchway is meant to work. Where a rule needs a part that is not built yet, the [status page](status.md) says so.

## Security first

Everything Launchway offers is pulled in, scanned, approved and stored before anyone uses it. That covers modules, extensions, shared libraries, templates and the tools a pipeline step runs. Nothing is fetched from a third party at the moment it runs.

There are no hidden network flows. Every outside connection is one the customer configured, and a part of Launchway that wants to reach outside has to be told where. The repository already enforces a piece of this in code: only one package may make HTTP clients, and it refuses private, loopback and metadata addresses unless a named range is allowed.

A security check is never weakened to make a change pass. If a check is wrong, it is fixed for everyone.

## Good practice by default

The platform enforces good practice out of the box: reviews before a merge, tests that must pass, scans that must come back clean. Wizards walk a person through the choices and explain each one. A team that has a reason to do otherwise can opt out, in the open, and the opt-out is recorded.

## Records as a side effect of work

Doing the work fills in the records. Every action leaves an audit entry, keeps the inventory of what exists up to date, and feeds the delivery metrics, with no separate step and no form to fill in. A single developer gets all of it with zero set-up.

## Built-in or connected

Each area of the product has a version of its own and a connection to outside systems. The connection has the same features as the built-in version wherever the outside system's interface allows it. Nobody is forced onto the built-in version, and an outside system stays the source of truth for what it holds.

## Small to very large

One developer with one repository needs no set-up. The design aims at a million Organizations on one product, with thousands of pipeline runs going at once and an interface that stays quick. Every design is held to those numbers.

## One expression language

There is one expression language, CEL. An expression is checked when it is saved, with errors in plain words, and evaluated later within strict limits on time and memory. No other template or scripting engine is allowed anywhere in the code, and the checks refuse one.

## Quality gates that block

Every check blocks. There is no baseline, no allow-list, no suppression comment and no switch that turns a check off. Every check has a test that feeds it a violation and expects it to refuse. See [the gates](gates.md).

## Every feature free to everyone

There are no plans, tiers or paid editions. Names in the code that stand for a plan are refused by a check. The paid part is support. See [Contributing](contributing.md) for the licence.
