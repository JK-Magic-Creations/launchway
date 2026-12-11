# The gates

`make check` runs every gate in turn and prints how long each took. Each gate is one make target, and the pipeline calls the same targets.

| Gate | What it refuses |
|---|---|
| `fmt` | code that `gofmt` or `goimports` would change |
| `vet` | anything `go vet` reports |
| `tidy` | a `go.mod` or `go.sum` that `go mod tidy` would change |
| `arch` | import-rule violations, banned calls, forbidden comments, tolerated-list files, a pipeline that differs from the make targets |
| `lint` | anything the strict `golangci-lint` configuration reports |
| `lint-shell` | anything `shellcheck` reports in any script |
| `docs` | a broken relative link or a misspelling in the Markdown |
| `vulncheck` | a reachable known vulnerability in the code or its dependencies |
| `licenses` | a dependency whose licence is not on the permitted list |
| `secrets` | a secret anywhere in the Git history |
| `test` | a failing test under the race detector, or a package below 80% statement coverage |

Every gate has a test that proves it refuses a violating fixture (`tools/archcheck`, `tools/covercheck`, `tools/doccheck`, `tools/gates`).

The tools are pinned to exact versions in the `Makefile` and installed into `bin/tools` from checksum-verified sources.

## Later

- The test step will be split into shards when the suite is large enough to need it. Each shard runs a fixed set of packages and a test checks that every package is in exactly one shard.
