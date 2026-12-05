# The SQLite quarantine list {#sqlite-quarantine}

PostgreSQL is becoming the only database the tests use. Tests on it run in *template mode* (see "Databases in tests" in [quality gates](quality-gates.md)): a database cloned from one migrated template for every test, reached as an application role that is not a superuser and cannot change tables. Packages move to it one at a time, each fix green on its own, so `main` is never red. The quarantine list is how that stays honest.

## What the list is

`quality/sqlite-quarantine.json` names every package whose tests are not yet done with SQLite. Each entry says:

| Field | Meaning |
|---|---|
| `package` | the directory, relative to the module root |
| `template` | `fails`: its tests fail in template mode. `passes`: they pass there, but the package's tests still open SQLite themselves, so they prove nothing about PostgreSQL where they do |
| `failing` | how many tests failed when the entry was last set (0 for `passes`) |
| `cause` | one or more of `wall-rebuild` (the engine, opened for several Organizations, rebuilt its tables as the application role; no entry has this cause now that opening only checks the wall, and the cause stays known so that the check refuses it being added back), `needs-owner` (a test changes tables or roles and has to ask for the owner role), `sqlite-bypass`, `statistics`, `timing` (a time budget met on SQLite and missed on PostgreSQL), `other` |
| `reason` | the first failing test and a line of cause |

Every other package with database tests runs in template mode, in three places that take the same set from the same command, `go run ./scripts/quality/quarantine packages` (every package with database tests, minus the entries with `template: fails`):

- `make test-template` (its `TEMPLATE_PACKAGES`), on a throwaway server (`make test-postgres-up`);
- the product's own pipeline, step `test-postgres-template`, which is required;
- the hosted workflow's `postgres-template` job, which runs `make test-template`.

None of the three names a package, and `internal/pipeline`'s tests fail if one starts to. A package has database tests when its test binary links `internal/testdb` or its tests open a SQLite file themselves (they import the driver, or name a `.db` file and open something).

## It only shrinks

- A new package is never added to the list: it must pass in template mode from the start.
- An entry can be removed, never added or made worse. `make quarantine` (part of `make check`, and run by the product's `check-architecture` step and the hosted `postgres-template` job) compares the list with its copy at the merge base with `main` and fails on an entry the base does not have, on an entry that went from `passes` to `fails`, on a `failing` count that rose, and on a cause the entry was not listed for. In the pipeline and the hosted job the base is required: a checkout that has no `main` (the script tries to fetch it) fails the step with what to do, it is never skipped. `TestSQLiteQuarantineOnlyShrinks` (in `make arch`) proves each rule on lists made for the test, and `TestSQLiteQuarantineCheckNeedsItsBaseInCI` proves the missing base fails.
- A package off the list is run in template mode, so it fails there when it does not pass. A package off the list whose tests import the SQLite driver or open a `.db` file fails `TestQuarantineListNamesRealPackages`, because it would pass in template mode without reaching PostgreSQL.
- An entry must name a package that has tests, in sorted order, with a known cause, a reason, and a failing count that agrees with its `template`.
- No single test is quarantined, only whole packages.

## What still runs for a quarantined package

`internal/engine` is on the list for other tests, so `make test-template` and the pipeline's `test-postgres-template` step skip it. Its wall-check tests (`internal/engine/wall_check_test.go`: opening checks the wall and never builds it) are too important to wait for that, so both end with `scripts/ci/template-named.sh`, which runs them by name in template mode and fails when one fails, is skipped or does not run. It goes when the package leaves the list.

## The list of packages with row-level security

`quality/rls-packages.json` is the mirror image: the test packages whose walled databases (`testdb.NewWalled`) carry the policies. It only grows. `make quarantine` compares it with its copy at the merge base and refuses a package that left it, and names packages that are not packages with database tests. A package is added when its statements are all bound to an Organization, in a change of its own.

## Taking a package off the list

1. Start the server and run the package in template mode:

       export LAUNCHWAY_TEST_POSTGRES="$(sh scripts/ci/test-postgres.sh up)"
       LAUNCHWAY_TEST_DB=template go test -count=1 ./internal/work/

2. Fix what fails, in the test or in the product (a product defect gets a test that fails first). The usual causes: a test that changes tables asks for the owner explicitly with `testdb.AsOwner`; a test that inserts without binding its Organization binds it; SQL that only SQLite accepts becomes SQL both accept, then only PostgreSQL's. Do not add `t.Skip` or filter tests by name.
3. Run `make quarantine-update`. It runs every listed package in template mode and removes the entries that now pass and open no SQLite themselves; for a package that passes but still has SQLite in its tests it sets `template: passes`.
4. A package that stays on the list only because its tests open SQLite is taken off by moving those tests to `internal/testdb`; run `make quarantine-update` again.
5. Commit the shorter list with the fix. A reviewer sees the list lose an entry.

`make quarantine` checks the result; `make test-template` runs it.
