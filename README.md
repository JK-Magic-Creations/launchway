# Launchway kernel

This repository is the foundation of a build and delivery platform: a small, stable kernel, a module interface, and the checks that keep both honest.
It holds no product code yet. What exists is the layout, the tooling and the gates, with a placeholder so everything runs green.

## The three layers

1. **Kernel** (`kernel/`): the few things every feature needs. Tenancy, access, data, events, jobs, storage, the API framework, keys, the module interface and observability. Nothing else.
2. **Modules** (`modules/`): one folder per feature. A module uses the kernel and nothing else; it never imports another module. Modules are admitted one at a time.
3. **Commands** (`cmd/`): the programs that start the kernel with its modules. Nothing imports a command.

Around them: `web/` (the web shell), `deploy/chart/` (the one chart), `quality/` (the rules the gates read), `scripts/` (the gate scripts), `tools/` (the gate programs and their tests), `docs/`.

## The rules

- One way to do each thing. The one place that may wait, tell the time, start a process, read the environment, make an HTTP client, start background work or evaluate an expression is an exact package named in `quality/rules.json`; everywhere else is refused.
- Every check blocks. Every check runs at zero findings.
- No suppressions: no `nolint`, no `#nosec`, no skipped tests.
- Gates are judged by `main`: the pipeline runs the gates of the target branch over the change, and a change to the gate files needs the owner's approval.
- No tolerated lists: no baseline, allow-list, exemption or ignore file. `quality/rules.json` is the only rules file, and a test refuses any other.
- Every gate has a self-test that feeds it a violating fixture and expects refusal.

The full list is in [CONTRIBUTING.md](CONTRIBUTING.md) and the gates are described in [docs/gates.md](docs/gates.md).

## How to run the checks

You need Go (the version in `go.mod`), `make`, `git`, `curl`, `tar` and `xz`, and network access for the first run. The pinned tools install themselves into `bin/tools` on first use, and the self-tests of the vulnerability and licence gates download a small dependency.

```
make check      # every gate, in the order the pipeline runs them, with the time each took
make prepush    # the same as make check
make help       # the gates one by one
```

The pipeline in `.launchway/pipeline.yaml` calls the same make targets. There is one definition of each gate.
