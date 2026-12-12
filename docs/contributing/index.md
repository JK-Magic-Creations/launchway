# How to contribute

<Status s="built" />

This repository is early, small and strict. Read this page and `CONTRIBUTING.md` in the repository before you change anything.

## The rules

1. **One way to do each thing.** Use the package that already does it. Do not add a second way.
2. **Every check blocks.** There is no report-only step.
3. **No suppressions.** No `nolint` comment, no skipped test. If a check is wrong, fix it for everyone.
4. **No tolerated lists.** Findings are fixed, not recorded.
5. **A gate proves it bites.** A new gate comes with a test that makes it refuse.
6. **Layers.** The kernel never imports a module. A module never imports another module. Nothing imports a command.
7. **Small changes.** One idea per commit.

Run `make check` before you commit. See [Development](../development/index.md) and [the review standard](../development/review-standard.md).

## The contributor agreement

Every contributor agrees to the contributor license agreement, `CLA.md` in the repository. It is awaiting review by a lawyer, so no agreement is accepted yet and a pull request from anyone but the owner cannot be merged yet. If you want to contribute code, ask first. [License and the contributor agreement](licensing.md) explains it.

## Conduct

Everyone taking part follows the code of conduct, `CODE_OF_CONDUCT.md` in the repository.

## How decisions are made

One person maintains the project today. Small changes are decided in the pull request. Larger changes start as a discussion, so the reasoning is written down before the work. `GOVERNANCE.md` says more.

## Getting help

`SUPPORT.md` says where to ask a question and where to report a problem. Report a security problem privately, as the [security policy](security.md) describes.
