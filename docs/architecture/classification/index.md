---
title: "Data classification"
level: architecture
status: exists
question: "How does a migration declare what a column holds, and what does the build refuse?"
---

# Data classification

**Question.** How does a migration declare what a column holds, and what does the build refuse?

**Up:** [Data classification](../../concepts/data-classification.md)  
**Down:** [The checks](../../internals/classification/checks.md) · [Encryption at rest](../crypt/index.md) · [Data inventory](../../reference/data-inventory.md)

## Problem and scope

The platform stores secrets, personal data and customer content next to operational data. The scope is `tools/migcheck` (the declaration and query rules, the catalog comparison), `tools/inventory` (the generated page), `quality/stores.json` (the kinds of object store), `internal/testlib` (the run-time scan) and the declarations in `kernel/data/migrations`. Callers are the `arch` gate and `make test`.

Out of scope: sealing a value ([Encryption at rest](../crypt/index.md)), blob storage itself, and objects other than tables and columns (a file, a queue message, a log field).

## Invariants

The Test column names a test in `tools/migcheck`, `tools/inventory` or `internal/testlib`. Each rule has a fixture that it must refuse and a control that it must pass, kept in `tools/migcheck/testdata`.

| Id | Property | Enforced by | Test |
|---|---|---|---|
| CLASS-1 | Every table and column has one declaration, and a declaration names a thing a migration of the source made. | Rules `class-missing`, `class-duplicate`, `class-target`. | `TestEachClassRuleRefusesItsFixtures`, `TestAFixtureIsRefusedForItsOwnRuleAndNoOther` |
| CLASS-2 | A declaration follows one grammar; an unknown key, a repeated key or a long value is refused. | Rule `class-grammar`. | `TestEachClassRuleRefusesItsFixtures` |
| CLASS-3 | A class does not become weaker, and a column does not change its protection, with no `reencrypt` statement. | Rules `class-change`, `class-table`. | `TestEachClassRuleRefusesItsFixtures` |
| CLASS-4 | A secret, personal or customer-content column is never in the clear. | Rule `encryption-required`. | `TestEachClassRuleRefusesItsFixtures` |
| CLASS-5 | A column of kind `blob` names a registered store of its own class or stricter, and a store of class secret, personal or customer-content is `envelope-per-organization`, never `provider-managed` or `none`. | Rule `blob-store`; `quality/stores.json` read strictly. | `TestStoreKindsAreReadStrictly`, `TestTheRepositoryStoreKindsAreRead`, `TestEachClassRuleRefusesItsFixtures` |
| CLASS-6 | A sealed, reference, blind and wrapped column has the type, the name and the CHECK of its kind, and a later `ALTER` that drops a CHECK, renames a column or retypes it is followed. A constraint the migration does not name is named as PostgreSQL names it (the table, the one column a CHECK names, a suffix numbered on a clash anywhere in the schema, the parts of one `ALTER TABLE` in PostgreSQL's order), so a drop by that name is followed. An envelope CHECK added `NOT VALID` counts only once validated. | Rules `sealed-type`, `ref-type`, `blind-shape`, `wrapped-table`. | `TestEachClassRuleRefusesItsFixtures`, `TestTheModelNamesConstraintsAsPostgreSQLDoes` |
| CLASS-7 | No index, unique constraint, primary key or foreign key is made over a protected column, except a blind index. | Rules `sealed-index`, `key-class`. | `TestEachClassRuleRefusesItsFixtures` |
| CLASS-8 | A query takes a sealed or wrapped column only as itself: it does not compare, order, group, cast or pass it to a function, and it does not read it through a derived table, a CTE, a function in `FROM`, a subquery or a set operation. A table with a sealed or wrapped column, and a derived table or CTE that reads one, is not given a list of column names (`t AS x(a, b)`, `WITH s(a, b) AS ...`), since a column renamed so would no longer be seen as protected. The same holds however the column is reached: through a row (`(t).col`), by the whole row of its table (`t`, or `t.*` and `schema.t.*` anywhere but the statement's own select list, so `ROW(t.*)` too), by its place in the select list (`ORDER BY 1`, `GROUP BY 1`, inside `GROUPING SETS`, `ROLLUP` and `CUBE`, `DISTINCT ON (1)`, a star counted as the columns it stands for, and any place at all when a star stands for columns the model cannot list), with `DISTINCT`, in a `USING` clause or a `NATURAL` join, as the target of `ON CONFLICT`, or in a `UNION`, `INTERSECT` or `EXCEPT` that compares rows. A bulk write is only from `unnest` of a parameter of the same kind. Every generated field of a sealed or wrapped column has the type `crypt.Sealed` or `crypt.Wrapped`. | Rule `sealed-query`; the types of the generated code. | `TestEachQueryRuleRefusesItsFixturesAndTheControlsPass`, `TestEveryGeneratedFieldOfAProtectedColumnHasItsType` |
| CLASS-9 | A `sqlc` entry whose queries touch a sealed or wrapped column carries the override that types it. | Rule `sealed-override`. | `TestEachQueryRuleRefusesItsFixturesAndTheControlsPass` |
| CLASS-10 | A clear column does not carry a derived value of a protected one by name, and no statement copies a protected column into a clear one. Best effort. | Rules `operational-derived`, `operational-flow`. | `TestEachClassRuleRefusesItsFixtures`, `TestEachQueryRuleRefusesItsFixturesAndTheControlsPass` |
| CLASS-11 | The comments of the migrated database equal what the files declare, and every sealed column has a validated CHECK whose definition, as the database prints it, is exactly the envelope shape: one that holds more or less (`... OR true`), or is `NOT VALID`, is not it. | `CheckClassificationCatalogue`, rule `class-catalogue`. | `TestTheMigratedDatabaseHoldsTheClassificationTheFilesDeclare`, `TestTheComparisonOfTheClassificationRefusesEveryDifference` |
| CLASS-12 | A test whose database holds anything but null or an envelope in a protected column fails, and so does a test whose marker is in any other column or in a log. With no marker the shape of each table's protected columns is judged by one aggregate in the database, whatever the size of the table, under a limit of 15 minutes. | `testlib.Guard`, installed by `wall.NewCellWith` for every database test; protection is read from the declaration comment. | `TestTheBackstopFindsPlaintextWhereTheDeclarationSaysEnvelope`, `TestTheBackstopReadsARealDatabaseAndRefusesAShortMarker`, `TestTheBackstopJudgesEachTableInOneStatementWithNoMarker` |
| CLASS-13 | The inventory page is written from the declarations only, and the generated gate fails when the committed page differs. | `tools/inventory`; `make data-inventory`. | `TestThePageIsWrittenFromTheDeclarationsAndThenChecked`, `TestNothingIsWrittenWhileADeclarationBreaksARule` |
| CLASS-14 | The kernel's own migrations follow every rule. | The `arch` gate runs the check on them. | `TestTheRepositoryMigrationsFollowTheConventions` |
| CLASS-15 | A function of a migration that reads a byte of a value, `get_byte`, appears only inside the envelope CHECK of the column it protects. | Rule `unlisted-function`. | `TestEachStatementRuleRefusesItsFixtures` |

## Components

| Component | Path | Responsibility |
|---|---|---|
| Declarations | `tools/migcheck/class.go`, `classcheck.go` | Parse and check the comments of the files. |
| Query rules | `tools/migcheck/classqueries.go` | `sealed-query`, `sealed-override`, `operational-flow`. |
| Catalog comparison | `tools/migcheck/classcatalogue.go` | Compare the migrated database with the files. |
| Model | `tools/migcheck/model.go` | The final state of each table after every statement, including `ALTER`. |
| Stores | `tools/migcheck/stores.go` | Reads `quality/stores.json`. |
| Inventory | `tools/inventory`, `tools/migcheck/inventory.go` | Writes `docs/reference/data-inventory.md`. |
| Run-time scan | `internal/testlib/backstop.go` | `Guard` and `ScanText`. |

```mermaid
%% alt: Flowchart of the checks. The migration files feed the declaration rules and the query rules. The migrated database feeds the catalog comparison. All three feed the gate. The files also feed the inventory writer.
flowchart LR
  F["migration files"] -- "comments, DDL" --> R["declaration rules"]
  Q["sqlc queries"] -- "statements" --> W["query rules"]
  D[("migrated database")] -- "comments, CHECKs" --> C["catalog comparison"]
  R -- "findings" --> G["arch gate"]
  W -- "findings" --> G
  C -- "findings" --> G
  F -- "same comments" --> I["inventory writer"]
```

*Figure: three readers of the same declarations refuse a change, and a fourth writes the inventory.*

## Mechanism

```mermaid
%% alt: Sequence of a migration that adds a column. The author writes the column and its comment. The check builds the model of the table, applies the declaration rules, and refuses when the column is personal and in the clear.
sequenceDiagram
  participant A as author
  participant M as migcheck
  participant G as gate
  A->>M: migration with a column and its COMMENT
  M->>M: BuildModel(statements in order)
  M->>M: class rules on the final state
  M-->>G: findings, or none
  G-->>A: the build fails, naming rule and file
```

*Figure: the check reads the final state of each table after every migration, so a later `ALTER` counts.*

1. `BuildModel` walks the parse tree of each file in order and keeps, for each table, its columns, constraints, indexes and comments.
2. The declaration rules run on the final state of each source. The comment may be in the migration that makes the column or in a later one, and the last one counts.
3. The query rules parse each `sqlc` query and look at every use of a protected column (`sealedReader`), including through aliases, derived tables and set operations.
4. `CheckClassificationCatalogue` reads the comments and CHECKs of the migrated database and compares them.
5. `tools/inventory` writes the page from the declarations, and `inventory -check` fails when the committed page differs.

## Data model

The declarations are comments, so there is no table. The kinds of store are in `quality/stores.json`.

| Field | Values |
|---|---|
| `name` | The kind a `store=` names |
| `class` | One of the five classes |
| `encryption` | `envelope-per-organization`, `provider-managed` or `none` |
| `key_custody` | `platform` or `customer-capable` |
| `reason` | Why the store exists |

## The decisions on the kernel's own tables

| Column | Class | Protection | Why |
|---|---|---|---|
| `kernel.jobs.payload_sealed` | customer-content | Sealed, row is the job id | A payload carries what a customer asked to be done. The claim path never reads it; the claim statement returns it and the claim transaction opens it. A payload that will never open is parked with the class of the failure, and the claim goes on with the next job. |
| `kernel.jobs.last_error_sealed` | customer-content | Sealed, row is the job id | An error text can quote the content the handler was working on. |
| `kernel.organization_profiles.name_sealed` | customer-content | Sealed, row is the Organization id | A display name is the customer's own. The slug stays in the clear, because it is an address and is what operator listings across Organizations show. |
| `kernel.organization_create_keys.principal_ref` | personal | A uuid reference, retention 1 day | The identity part owns the person; this table keeps only an identifier to tell callers apart in a retried request. |
| `kernel.org_keys.key_wrapped` | secret | Wrapped | The data keys. |

The name column of `kernel.organizations`, the principal and name columns of `kernel.organization_create_keys`, and the payload and last-error columns of `kernel.jobs` are replaced by these and dropped in the contract migration `0012_contract_plain_columns.sql`.

## Failure modes

| Situation | What happens | Error value | Test |
|---|---|---|---|
| A column has no declaration | The check names the rule `class-missing` and the file. | Finding | `TestEachClassRuleRefusesItsFixtures` |
| A sealed column lost its CHECK in a later `ALTER` | `sealed-type`. | Finding | `TestEachClassRuleRefusesItsFixtures` |
| The migrated database differs from the files | `class-catalogue`. | Finding | `TestTheComparisonOfTheClassificationRefusesEveryDifference` |
| A test leaves plaintext in a sealed column | The test fails at its end. | Test failure | `TestTheBackstopFindsPlaintextWhereTheDeclarationSaysEnvelope` |
| A fixture is refused by a rule other than its own | The check test fails. | Test failure | `TestAFixtureIsRefusedForItsOwnRuleAndNoOther` |

## Limits

| Limit | Value | Source |
|---|---|---|
| Length of a declaration value | 300 bytes | `class-grammar` |
| Characters of a value | Letters, digits, space and `, . : / ( ) + _ -` | `class-grammar` |
| Retention | A number from 1 to 9999 and `h`, `d` or `y`; or `org-lifetime`, `row-lifetime` | `class-attributes` |
| Shortest marker the scan accepts | 8 bytes | `testlib.Guard` |

## Trade-offs

| Decision | Alternatives rejected | Why | Cost accepted |
|---|---|---|---|
| The declaration is a `COMMENT` next to the thing. | A file beside the migrations. | It cannot be forgotten or drift, and the database carries it. | A comment grammar to learn. |
| No exception list, baseline or waiver. | A list of known violations. | A rule that is wrong is changed for everyone. | A change of a rule updates every fixture. |
| Query rules read the text of the queries. | Run-time checks of every statement. | They run in the build, before a test database exists. | A statement built at run time from strings is outside them. |

## Verification

A fixture for every refusal and a control that passes for every rule; a test that every fixture is refused by its own rule and no other; a test that the rules and the generated inventory agree on the kernel's own migrations; the generated gate; and the run-time scan.

## Known limits

- `operational-derived` and `operational-flow` look at names, at the columns a statement names, and at CHECKs. They do not follow a value through a function, a view, a trigger or application code, and cannot tell that a free-text column holds an address. A column's honest class is the author's to say and the reviewer's to read in the inventory.
- The query rules read the text of queries. A statement built at run time from strings is outside them; `testlib.Guard` and review are what remain.
- The scan sees what the tests wrote, not what no test wrote.
- Blob storage does not exist, so no column of kind `blob` exists and the registry is empty.
- Nothing checks what a handler puts in a job payload; the payload is sealed whatever it holds.
- A tool that re-encrypts existing values after a change of class is not built: `reencrypt=` says it was done.
