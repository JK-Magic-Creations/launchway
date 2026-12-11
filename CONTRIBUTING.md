# Contributing

Read this before you change anything. The rules are short, and the checks enforce them.

## The rules

1. **One way to do each thing.** If the repository already has a way to wait, run a process, read configuration, make an HTTP request, start background work, generate an identifier or build a query, use it. Do not add a second way. If the one way is not good enough, improve it.
2. **Every check blocks.** A check that can fail without stopping the build is not a check. There is no "report only" step.
3. **No suppressions.** No `nolint` comment, no `#nosec` comment, no skipped test, no rule switched off for one file. If a check is wrong, fix the check for everyone.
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
- A new gate: a script under `scripts/` or a program under `tools/`, a make target, a step in `.launchway/pipeline.yaml`, and a bite test. A test in `tools/archcheck` refuses a pipeline that does not match the make targets.
- Tests that need an outside tool call `testlib.NeedTool`, which fails when the tool is missing. Tests never skip.

## Licence

The code is AGPL-3.0-only; see `LICENSE`. By contributing you agree your change is under the same licence.
