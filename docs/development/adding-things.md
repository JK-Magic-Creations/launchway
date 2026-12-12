# Add a migration, a query or a rule

<Status s="built" />

## A migration

A migration is a plain `.sql` file named `NNNN_what_it_does.sql`, with numbers that start at 1 and have no gaps, in the `migrations` folder of the part that owns the table. The data layer applies it as the owner login and records it in a ledger with a checksum. Never edit a migration that has been merged: fix a mistake with a new one.

The migration checker parses the SQL with PostgreSQL's own parser, runs it in a throwaway database, and refuses a migration that breaks the data conventions. [Data conventions](../data.md) lists them and what each check refuses.

## A query

A query is written as SQL in a `.sql` file in the `queries` folder beside the package, with a name. Run `make generate`, and `sqlc` writes typed Go code from it. Commit the result. The `generated` gate fails when the committed code differs from what the queries produce. SQL text written in Go code is refused.

## A rule

A rule is an entry in `quality/rules.json`: an id, what it refuses, the exact package that is its home, the reason, and what to use instead. A rule changes a protected path, so it needs the owner's approval, and it needs a test that gives it a violating example and expects refusal.

## A gate

A new gate is a script or a program, a make target, a step in the pipeline file, and a test that makes it refuse. A test refuses a pipeline that does not match the make targets.
