---
title: "How to contribute"
level: contributing
status: exists
question: "What must I read before I open a pull request?"
---

# How to contribute

**Question.** What must I read before I open a pull request?

**Up:** [Build and check](../development/build-and-check.md)  
**Down:** [License and the contributor agreement](licensing.md) · [Writing documentation pages](writing-pages.md)

This page lists what to read and do before a pull request. The rules are short, and the checks enforce them.

## Before you start

| Read | Why |
|---|---|
| `CONTRIBUTING.md` at the repository root | The seven rules: one way to do each thing, every check blocks, no suppressions, no tolerated lists, a gate proves it bites, layers, one idea per commit. |
| [Build and check](../development/build-and-check.md) | How to run every gate on your machine. |
| [Gates](../gates.md) | Each refusal and what to use instead. |
| [Review standard](../development/review-standard.md) | What a reviewer looks for. |
| [Commits](../development/commits.md) | The form of a commit message. |
| [License and the contributor agreement](licensing.md) | The license of the code and the agreement a contribution needs. |
| [Security policy](security.md) | Where to send a vulnerability: not in a pull request. |

Everyone who takes part follows `CODE_OF_CONDUCT.md`. `GOVERNANCE.md` states how decisions are made and `SUPPORT.md` where to ask for help.

A new module is added only after it has been discussed and admitted; `modules/README.md` states the steps. A change to a protected path needs the [owner](../glossary.md#owner)'s approval, and the judge exits with status 3 until it is given.

## Opening a pull request

1. Branch from `main`. Name the branch `feat/`, `fix/` or `chore/` and a short description; the pipeline runs on pushes to those names.
2. Make one change. One idea goes in one commit, with a plain message that says what changed and why.
3. Run `make check` until it passes with no findings. It runs the same gates as the pipeline, in the same order.
4. Write tests that can fail. A new gate comes with a test that gives it a violating fixture and expects refusal.
5. Update the documentation page of the part you changed, and run `make docs`.
6. Open the pull request and say what it changes and which gates it touches.

The pipeline runs the judge first. It takes the gates and rules from `main` and runs them over your change, so a change cannot loosen the checks that judge it.

A pull request cannot be merged until its author has agreed to the contributor agreement. No agreement is accepted until the text has passed legal review, so an outside pull request cannot be merged; open an issue before writing code.
