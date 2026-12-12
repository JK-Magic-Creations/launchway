# Contributing

This repository is early, small and strict. Read this page and the `CONTRIBUTING.md` file in the repository before you change anything.

## The rules

1. **One way to do each thing.** If the repository already has a way to wait, tell the time, run a process, read configuration, make an HTTP request, start background work or evaluate an expression, use it. Do not add a second way.
2. **Every check blocks.** There is no "report only" step.
3. **No suppressions.** No `nolint` comment, no skipped test, no rule switched off for one file. If a check is wrong, fix it for everyone.
4. **No tolerated lists.** Findings are fixed, not recorded.
5. **A gate proves it bites.** A new gate comes with a test that makes it refuse.
6. **Layers.** The kernel never imports a module. A module never imports another module. Nothing imports a command.
7. **Small changes.** One idea per commit, with a plain message that says what changed and why.

Run `make check` before you commit. See [Development](development.md) and [the gates](gates.md).

## Agreeing to the contributor licence

By contributing you agree your change is under the same licence as the code, the GNU Affero General Public License, version 3. You also agree to the contributor licence agreement in the file `CLA.md` in the repository, and you keep the copyright to your own contributions. The agreement is awaiting review by a lawyer, and until that review is complete no agreement can be recorded and no change that needs one can be merged. If you want to contribute code, ask first.

## Conduct

Everyone taking part is expected to follow the code of conduct in the file `CODE_OF_CONDUCT.md`.

## How decisions are made

One person maintains the project today. Small changes are decided in the pull request. Larger changes start as a discussion, so the reasoning is written down before the work. `GOVERNANCE.md` says more.

## Getting help

`SUPPORT.md` says where to ask a question and where to report a problem. Report a security problem privately, as the [security policy](security.md) describes, never in a public issue.
