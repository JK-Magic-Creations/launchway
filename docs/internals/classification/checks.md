---
title: "The classification checks"
level: internals
status: exists
question: "What does a declaration look like, and how does each rule read it?"
---

# The classification checks

**Question.** What does a declaration look like, and how does each rule read it?

**Up:** [Data classification](../../architecture/classification/index.md)  
**Down:** [Data inventory](../../reference/data-inventory.md)

## Code map

| Path | What it holds |
|---|---|
| `tools/migcheck/class.go` | The classes, the grammar of a declaration, and the kinds of protection. |
| `tools/migcheck/classcheck.go` | The declaration rules. |
| `tools/migcheck/classqueries.go` | The query rules and `sealedReader`. |
| `tools/migcheck/classcatalogue.go` | `CheckClassificationCatalogue` and `compareClassification`. |
| `tools/migcheck/model.go` | `BuildModel`: tables, columns, constraints, indexes after each statement. |
| `tools/migcheck/stores.go` | The registry of kinds of store. |
| `tools/migcheck/testdata` | A fixture for each refusal and a control for each rule. |
| `internal/testlib/backstop.go` | `Guard` and `ScanText`. |

## The classes

From the strictest:

| Class | What it holds | May be stored as |
|---|---|---|
| `secret` | A password, a token, a key, anything that grants access | Sealed, a reference to a secret store (`_ref`), or a wrapped key (`_wrapped`, in the pinned key table only) |
| `personal` | What identifies or describes a person | Sealed, a blind index (`_bidx`) of a sealed column, or a reference |
| `customer-content` | What a customer put into the platform | Sealed, a blind index, or an object in a registered store (`_object`) |
| `operational` | What the platform needs to run | In the clear |
| `public` | What anyone may read | In the clear |

A table's class is the strictest class of its columns.

## The declaration

`COMMENT ON TABLE schema.table IS '...'` and `COMMENT ON COLUMN schema.table.column IS '...'`, a list of `key=value` pairs separated by a semicolon and a space. A key twice, an unknown key, a value with a character outside the allowed set, a value over 300 bytes, a pair that is not `key=value` or a comment without `class` is `class-grammar`.

| Key | Where | Meaning |
|---|---|---|
| `class` | Table, column | One of the five classes |
| `enc` | Column | `sealed`, `blind`, `ref`, `wrapped` or `blob`; absent means in the clear (only for `operational` and `public`) |
| `about` | Table (required) | What the table is for |
| `purpose` | Personal columns (required) | Why it is kept |
| `retention` | Personal columns (required) | `30d`, `12h`, `7y`, `org-lifetime` or `row-lifetime` |
| `note` | Any | A reason or a warning for the reader of the inventory |
| `blind_of` | `enc=blind` | The sealed column of the same table it indexes |
| `store` | `enc=blob` | The kind of store in `quality/stores.json` |
| `reencrypt` | A change | What was done to the existing values |

The suffix says the kind, and the check holds both ways: `_sealed` is `sealed`, `_bidx` is `blind`, `_ref` is `ref`, `_wrapped` is `wrapped`, `_object` is `blob`.

```sql
COMMENT ON TABLE accounts.users IS 'class=personal; about=the people who sign in';
COMMENT ON COLUMN accounts.users.email_sealed IS 'class=personal; enc=sealed; purpose=signing in and notices; retention=org-lifetime';
COMMENT ON COLUMN accounts.users.email_bidx IS 'class=personal; enc=blind; blind_of=email_sealed; purpose=finding a person by address; retention=org-lifetime';
```

A sealed column is `bytea` with `CHECK (octet_length(c) >= 62 AND get_byte(c, 0) = 1)`. The model follows a later `DROP CONSTRAINT`, a rename of the constraint or the column, and a change of type, so a CHECK dropped later is `sealed-type`. A reference column (`_ref`) is a uuid (`ref-type`).

Changing a merged migration is refused by the ledger of checksums, so a class changes by a new migration that says so. Dropping a column follows the expand and contract rule: the new columns come first, the old ones are dropped in a `_contract_` file.

### The kinds of store

```json
{"kinds": [{"name": "build-logs", "class": "customer-content", "encryption": "envelope-per-organization", "key_custody": "customer-capable", "reason": "the output of runs"}]}
```

`encryption` is `envelope-per-organization`, `provider-managed` or `none`. A kind of class `secret`, `personal` or `customer-content` must be `envelope-per-organization`, so that destroying an Organization's keys destroys its content in the store. A column that names a kind whose class is weaker than its own is refused. The file starts empty.

## The rules

| Rule | Refuses |
|---|---|
| `class-grammar` | A comment that is not a declaration as above |
| `class-target` | A declaration on a table or column no migration of the source made |
| `class-duplicate` | Two declarations of one thing in one migration |
| `class-missing` | A table or column with none |
| `class-change` | A weaker class, or another protection, with no `reencrypt`; also at the table |
| `class-table` | A table whose class is not that of its strictest column, or that has no `about` |
| `class-attributes` | A personal column with no `purpose` or `retention`, or a key that belongs to another kind |
| `encryption-required` | A secret, personal or customer-content column in the clear |
| `sealed-type` | A sealed column that is not `bytea`, has no envelope CHECK (including one a later `ALTER` dropped, by the name it was given or the one PostgreSQL chose), has one added `NOT VALID` and never validated, or whose name and declaration disagree |
| `ref-type` | A reference column that is not a uuid, or whose name and declaration disagree |
| `blind-shape` | A blind index that is not `bytea`, is not of a sealed column of its own table, or is not named for it |
| `wrapped-table` | A wrapped key anywhere but a table pinned in `quality/rules.json` |
| `blob-store` | A blob column with no registered store, or of a store weaker than the column or not encrypted |
| `sealed-index` | An index, a unique constraint or a primary key over a sealed column (a blind index is allowed) |
| `key-class` | A primary key or foreign key over a secret, personal or customer-content column |
| `operational-derived` | A clear column whose name says it derives from protected data, and a CHECK that relates a clear column to a sensitive one |
| `sealed-query` | See below |
| `sealed-override` | A `sqlc.yaml` entry whose queries touch such a column and lacks the two overrides that type them |
| `operational-flow` | A statement that copies a sensitive column into a clear one |
| `class-catalogue` | A difference between the migrated database and the files: a comment, or a sealed column with no validated CHECK whose printed definition is exactly the envelope |

### The query rules

Every column named `*_sealed` is typed `crypt.Sealed` in generated code, and every column named `*_wrapped` is `crypt.Wrapped`, by the overrides of `sqlc.yaml`. `sealed-query` refuses a query that:

- uses such a column in an expression: compares it, orders or groups by it, casts it, passes it to a function;
- reaches it any other way: through a row (`(t).col`), by the whole row of its table (`t`, or `t.*` or `schema.t.*` anywhere but the statement's own select list, `ROW(t.*)` included), by its place in the select list (`ORDER BY 1`, `GROUP BY 1`, inside `GROUPING SETS`, `ROLLUP` and `CUBE`, `DISTINCT ON (1)`; a star counts as the columns it stands for, and when it stands for columns the model cannot list, a derived table, a function or a join that merges columns by name, any place is refused), with `DISTINCT`, in `USING` or a `NATURAL` join, as the target of `ON CONFLICT`, or in a `UNION`, `INTERSECT` or `EXCEPT` that compares rows (all but `UNION ALL`);
- writes it from anything but a plain parameter, or, for a bulk write, from `unnest` of a parameter whose name ends as the column does;
- reads it through a derived table, a CTE, a function in `FROM`, a subquery or a set operation, or gives it an alias that does not end `_sealed` or `_wrapped`, or gives such a name to something else;
- gives a list of column names to a table with a protected column (`t AS x(a, b, c, d)`), or to a derived table or a CTE that reads one: the rule does not follow a column through such a list, so a list is refused even where it renames only the clear columns;
- inserts without a column list into a table that has one.

`sealedReader` resolves each column reference through aliases and nested queries before it decides. A reference it cannot resolve to a table column is refused, not passed. `TestEveryGeneratedFieldOfAProtectedColumnHasItsType` reads the generated Go and holds the other side: every field of such a column in a query is `crypt.Sealed` or `crypt.Wrapped`; the one bulk parameter, `[][]byte`, is filled only by `crypt.SealedBytes`; and a table struct whose column the package does not type is used by none of its queries.

### Constraint names

A later `ALTER TABLE` drops a constraint by name, so the model names one the migration left unnamed as PostgreSQL does: the table, then the one column a CHECK names (none for a CHECK of several columns or of none), all the columns of a key, then `check`, `key`, `pkey` or `fkey`; cut to 63 bytes; and a number from 1 on when the name is taken by any constraint of the schema (or, for a key, by any relation). `CREATE TABLE` makes its CHECKs, then its keys, then its foreign keys; one `ALTER TABLE` drops first, then changes types, adds columns, keys, then CHECKs and foreign keys. `TestTheModelNamesConstraintsAsPostgreSQLDoes` migrates each shape of `testdata/constraint-names` into a real database and compares every name.

## Concurrent cases

None: the checks read files and one migrated database in one process.

## Complexity and scale

The model is built once for each source. The cost grows with the number of statements, and the kernel's own migrations check in the time of one `go test` of the package.

## Constants

| Constant | File | Meaning |
|---|---|---|
| The five classes and their order | `class.go` | Strictest first |
| 300 bytes, the allowed characters | `class.go` | The grammar of a value |
| `MinSealedBytes` 62 | `kernel/crypt/envelope.go` | The length in the CHECK |

## Errors

| Value | Raised when | What the caller does |
|---|---|---|
| A finding with a rule id and a file | A rule refuses | Change the migration or the query |

## The run-time scan

`testlib.Guard(t, url, markers...)` reads the database as the superuser when the test ends. It fails when a column named `_sealed` or `_wrapped`, or declared so in its comment, holds bytes that are not an envelope (for `_wrapped`, nothing), or when a marker of at least 8 bytes is in any other column, as text or inside bytes. `wall.NewCellWith` installs it with no marker, so every database test is scanned for the shape of the protected columns. With no marker the scan sends one statement for each table, an aggregate the database computes over every row, so the time grows with the rows but the traffic does not; the scan has 15 minutes. `testlib.ScanText` does the same for a captured log. It cannot find what a test never wrote or a value derived from a marker.

## Tests

| File | What it proves | Kind |
|---|---|---|
| `tools/migcheck/class_test.go` | Each rule refuses its fixtures and passes its controls; no fixture is refused by another rule | Unit |
| `tools/migcheck/classcatalogue_test.go` | The comparison refuses every difference; the kernel's migrations match | Integration against PostgreSQL |
| `tools/migcheck/check_test.go` | The migrations follow every convention | Integration against PostgreSQL |
| `tools/inventory/main_test.go` | The page is written from the declarations and checked | Unit |
| `internal/testlib/backstop_test.go` | The scan finds plaintext and refuses a short marker | Integration against PostgreSQL |
