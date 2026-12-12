# Make targets

<Status s="built" />

| Target | What it does |
|---|---|
| `make check` | Runs every gate in order, and prints how long each took. |
| `make prepush` | The same as `make check`. |
| `make help` | Lists the gates. |
| `make GATE` | Runs one gate, for any gate in the list below. |
| `make judge` | Runs the judge against local main. |
| `make judge-e2e` | Runs the judge itself, end to end, on a fresh clone. |
| `make generate` | Rewrites the generated query code from the `.sql` files. |
| `make tools` | Installs the pinned tools into `bin/tools`. |
| `make warm` | Compiles everything the gates compile, so the judge can seed its cache. |

## The gates, in order

`fmt`, `vet`, `tidy`, `generated`, `arch`, `lint`, `lint-shell`, `docs`, `vulncheck`, `licenses`, `secrets`, `judge-e2e`, `test`. What each refuses is in [the gates](../gates.md).
