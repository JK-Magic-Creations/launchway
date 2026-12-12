# Contributing

Read this before you change anything. The rules are short, and the checks enforce them.

## The rules

1. **One way to do each thing.** If the repository already has a way to wait, tell the time, run a process, make an HTTP request, start background work, evaluate an expression, generate an identifier or build a query, use it: `kernel/wait`, `kernel/clock`, `kernel/proc`, `kernel/httpclient`, `kernel/spawn`, `kernel/expression`. Do not add a second way. The environment is not read by product code at all: the `environment` rule names a home, `kernel/config`, that does not exist. If the one way is not good enough, improve it. [docs/gates.md](docs/gates.md) lists each refusal and what to use instead.
2. **Every check blocks.** A check that can fail without stopping the build is not a check. There is no "report only" step.
3. **No suppressions.** No `nolint` comment, no `#nosec` comment, no skipped test, no rule switched off for one file. If a check is wrong, fix the check for everyone.
   **Gates are judged by `main`.** `make judge` runs the gates of `main` over the gate files of `main` and the rest of your change, and the pipeline does the same first. A change to a protected path (the Makefile, the scripts, the tools, `quality/`, the lint configuration, the pipeline, the surface-pinning tests) needs the owner's approval; see the gates page.
4. **No tolerated lists.** No baseline, no allow-list, no exemption, no ignore file, no per-package floor. Findings are fixed, not recorded. `quality/rules.json` is the only rules file.
5. **A gate proves it bites.** Every new gate comes with a test that gives it a violating fixture and expects refusal. A gate that cannot fail is not merged.
6. **Layers.** The kernel never imports a module. A module never imports another module. Nothing imports a command.
7. **Small changes.** One idea per commit, with a plain message that says what changed and why.

## Before you commit

```
make check
```

It must pass with no findings. It runs exactly what the pipeline runs.

## Where things go

- A new kernel part: a package under `kernel/` with a `doc.go` that says in plain words what it is for.
- A new module: only after it has been discussed and admitted. See `modules/README.md`.
- A new gate: a script under `scripts/` or a program under `tools/`, a make target, a step in `.launchway/pipeline.yaml`, and a bite test. A test in `tools/archtest` refuses a pipeline that does not match the make targets.
- Tests that need an outside tool call `testlib.NeedTool`, which fails when the tool is missing. Tests that need PostgreSQL call `testlib.NeedPostgres`, which fails with a clear message when the database is not there. Tests never skip, never check `testing.Short()`, and every test calls something that can fail.
- Code is written without package-level variables, `init` functions and `panic`; pass values in, return errors. A new helper home is an exact package under `kernel/` with a small exported surface that a test pins (`testlib.PinSurface`).

## License and contributor license agreement

The code is under the GNU Affero General Public License, version 3 (AGPL-3.0-only); see [LICENSE](LICENSE), and [LICENSING.md](LICENSING.md) for what that means in plain words. JK Magic Creations, which owns Launchway, also offers a commercial license to organizations that cannot accept the AGPL's terms.

To make that possible, every contributor agrees to the [contributor license agreement](CLA.md) (CLA):

- **You keep the copyright** to what you write.
- **You grant JK Magic Creations a license** to your contribution, including a patent license and the right to sublicense it. Read [CLA.md](CLA.md) for the exact terms; it, not this summary, is the agreement.
- **A pull request cannot be merged until its author has agreed to the CLA.** To agree, comment on your pull request with the statement given in [How to agree](CLA.md#how-to-agree). You only need to do this once.

The CLA text is awaiting review by a lawyer. Until that is done, no agreement is accepted, so pull requests from anyone but the owner cannot be merged yet. If you want to contribute code, ask first.

## Conduct, governance and support

Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md). How decisions are made is in [GOVERNANCE.md](GOVERNANCE.md), and where to ask for help is in [SUPPORT.md](SUPPORT.md). Report security problems as [SECURITY.md](SECURITY.md) describes.
