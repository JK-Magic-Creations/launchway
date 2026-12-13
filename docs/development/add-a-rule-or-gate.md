---
title: "Add a rule or a gate"
level: how-to
status: exists
question: "How do I add a rule to the arch gate or a new gate?"
---

# Add a rule or a gate

**Question.** How do I add a rule to the arch gate or a new gate?

**Up:** [Gates](gates/index.md)

Two changes are covered: a new ban for the `arch` gate, and a new gate. Both change protected paths, so the judge exits 3 and the [owner](../glossary.md#owner) approves the change. See [The judge](gates/judge.md).

## Steps

### Add a ban

1. Choose the kind of an existing checker. The kinds are the keys of `checkers` in `tools/archtest/bans_test.go`; `ref` bans a package-level object, a method or a builtin by key, such as `time.Sleep`.
2. Add one object to `bans` in `quality/rules.json` with `id`, `kind`, `targets`, `scope`, `home`, `reason` and `use`. `home` is a list of packages, each one package and never a tree, where the rule does not apply; use `[]` for none. Keys other than the ones in [Rules](rules.md) are refused.
3. Add fixtures to `banFixtures` in `tools/archtest` (the files `bans_bite_test.go` and `bans_more_bite_test.go`). Add one source that the rule refuses, whose last field is the `id`. Add one that it passes, whose last field is empty. Add one for each way to reach the target: an alias, a method value, a test file, the home. A rule that spans files goes in `crossFixtures`.
4. Run `make arch`. The gate fails first on the repository, where each existing use of the target is listed as `file:line: [id] ...`. Replace each use with the form in `use`.
5. If the rule needs a new kind of check, add a function to `checkers` and the kind to `knownKinds` in `tools/archtest/rules_test.go`, with fixtures for it.
6. Add the row to the reference table in [Rules](rules.md) and run `make docs`.

### Add a gate

1. Write the check as a script in `scripts/quality/` or `scripts/security/`, or as a tool in `tools/`. The script starts with `set -eu`, fails when it finds nothing to check, and takes nothing from a variable that a change could set.
2. Add a target in the `Makefile` with the gate's name, and put the name in `GATES` at the place it runs. Keep the recipe free of lines that start with `-` and of `|| true`.
3. If the gate uses a tool, pin an exact version in the `Makefile` and add it to `deploy/images/kernel-ci/Containerfile`.
4. Add a step in `.launchway/pipeline.yaml` that runs `. scripts/ci/go-env.sh` and `make` with the target, with a `timeout`, and add the step to the `needs` of `test`.
5. Add tests in `tools/gates`: one that the gate accepts compliant input and one for each input it refuses, using the helpers `runScript`, `accepts` and `refuses`.
6. Add the gate to the table in [Gates reference](../gates.md) and to [Make targets](make-targets.md).
7. Run `make check`.

## What the gates check

| Gate | What it checks in this change |
|---|---|
| `arch` | The list in `Makefile` and the pipeline agree (`TestPipelineMatchesTheMakefileInRepository`); each ban has a refused fixture (`TestEveryRuleHasAFixtureThatIsRefused`); no tolerated list is added; the protected set still covers the pin tests. |
| `lint-shell` | The new script passes `shellcheck` with no configuration file. |
| `test` | The gate's tests, and the coverage floor for a new tool. |
| `docs` | The links in the updated pages. |

## Done when

- `make check` passes. For a change to the judge or the protected set, also run `make daily` (the daily gate `judge-e2e`) by hand.
- With the change committed, on a machine where `bwrap` runs, `make judge` exits 3 and its owner view shows only the lines you changed. Without a sandbox it prints the same view and exits 1.
- The pipeline file names the new target in a step, and no step may fail without stopping the run.
- [Gates reference](../gates.md) and [Rules](rules.md) list the addition.
