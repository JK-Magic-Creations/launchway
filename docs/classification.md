# Data classification

Every table and every column the platform stores says, in its migration, what it holds. The migration check reads those statements and refuses a change that leaves a value in the clear that must not be, so that the question "where do we keep a secret or a person's data" has an answer that is true because the build fails when it is not. [The inventory](reference/data-inventory.md) is the answer, written from the same statements. How a value is sealed is in [encryption at rest](crypt.md).

## Principles

- **Nothing is unclassified.** A table or column with no declaration is refused, and so is a second one.
- **The declaration is next to the thing.** It is a `COMMENT ON` in the migration that makes the table or column, so it cannot be forgotten or kept in another file that drifts.
- **Classes only get stricter.** A column may move to a stricter class freely; to a weaker one, or to another way of being protected, only with the re-encryption declared.
- **The check does not trust a name alone.** A column named as sealed must be declared sealed and typed and checked as sealed; one declared sealed must be named so.
- **No exception list.** The rules block. A rule that is wrong is changed for everyone.

## The classes

From the strictest:

| Class | What it is | May be stored as |
|---|---|---|
| `secret` | a password, a token, a key, anything that grants access | sealed, a reference to a secret store (`_ref`), or a wrapped key (`_wrapped`, in the pinned key table only) |
| `personal` | what identifies or describes a person: a name, an address, a telephone number | sealed, a blind index (`_bidx`) of a sealed column, or a reference |
| `customer-content` | what a customer put into the platform: logs, artifacts, files | sealed, a blind index, or an object in a blob store of a kind registered in `quality/stores.json` (`_object`) |
| `operational` | what the platform needs to run, with nothing of the above in it | in the clear |
| `public` | what anyone may read | in the clear |

A table's class is the strictest class of its columns, and it must say so.

## The declaration

`COMMENT ON TABLE schema.table IS '...'` and `COMMENT ON COLUMN schema.table.column IS '...'`, with a list of `key=value` pairs separated by `; ` (a semicolon and a space). The first key is `class`. The grammar is strict: a key twice, an unknown key, a value that has characters outside letters, digits, space and `, . : / ( ) + _ -`, a value longer than 300 bytes, or a comment that does not start with `class=` is refused with `class-grammar`.

| Key | Where | Meaning |
|---|---|---|
| `class` | table, column | one of the five classes |
| `enc` | column | `sealed`, `blind`, `ref`, `wrapped` or `blob`; absent means in the clear (only for `operational` and `public`) |
| `about` | table (required) | what the table is for |
| `purpose` | personal and customer-content columns (required) | why it is kept |
| `retention` | personal and customer-content columns (required) | `30d`, `12h`, `7y` (a number from 1 to 9999 and `h`, `d` or `y`), `org-lifetime` or `row-lifetime` |
| `note` | any | a reason or a warning, read by the person who reads the inventory |
| `blind_of` | `enc=blind` | the sealed column of the same table it is the index of |
| `store` | `enc=blob` | the kind of store, as registered in `quality/stores.json` |
| `reencrypt` | a change | what was done to the existing values when the class or the protection changed |

The suffix says the kind and the check holds both ways: `_sealed` is `sealed`, `_bidx` is `blind`, `_ref` is `ref`, `_wrapped` is `wrapped`, `_object` is `blob`; a column of one of those kinds must end so, and a column that ends so must be declared so.

```sql
COMMENT ON TABLE accounts.users IS 'class=personal; about=the people who sign in';
COMMENT ON COLUMN accounts.users.email_sealed IS 'class=personal; enc=sealed; purpose=signing in and notices; retention=org-lifetime';
COMMENT ON COLUMN accounts.users.email_bidx IS 'class=personal; enc=blind; blind_of=email_sealed; purpose=finding a person by address; retention=org-lifetime';
```

A sealed column is `bytea` and has `CHECK (octet_length(c) >= 62 AND get_byte(c, 0) = 1)`. (`get_byte` is on the list of functions a migration may call for this, and only this.)

The check reads the declaration of the final state of each source: the comment may be in the migration that makes the column or in a later one, and the last one counts. Changing a merged migration is refused anyway (the ledger holds their checksums), so a class is changed by a new migration that says so.

### The kinds of store

`quality/stores.json` registers the kinds of object store that columns of kind `blob` may name. The blob storage itself is another part; this file is how the check knows what it may be told about.

```json
{"kinds": [{"name": "build-logs", "class": "customer-content", "encryption": "envelope-per-organization", "key_custody": "customer-capable", "reason": "the output of runs"}]}
```

`encryption` is `envelope-per-organization` (sealed with the Organization's key before it is stored), `provider-managed` (the store encrypts) or `none`; `key_custody` is `platform` or `customer-capable`. A kind with class `secret`, `personal` or `customer-content` and encryption `none` is refused, and so is a column that names a kind whose class is weaker than its own. The file starts empty.

## What is refused

Each of these is a rule with a fixture in `tools/migcheck/testdata` that it must refuse, and one that it must pass.

| Rule | Refuses |
|---|---|
| `class-grammar` | a comment that is not a declaration as above |
| `class-target` | a declaration on a table or column that no migration of the source has made |
| `class-duplicate` | two declarations of one thing in one migration |
| `class-missing` | a table or column with none |
| `class-change` | a weaker class, or another protection, with no `reencrypt`; also at the table |
| `class-table` | a table whose class is not that of its strictest column, or has no `about` |
| `class-attributes` | a personal or customer-content column with no `purpose` or `retention`, or a key that belongs to another kind |
| `encryption-required` | a secret, personal or customer-content column in the clear |
| `sealed-type` | a sealed column that is not `bytea`, has no envelope CHECK, or whose name and declaration disagree |
| `ref-type` | a reference column that is not text or uuid, or whose name and declaration disagree |
| `blind-shape` | a blind index that is not `bytea`, or is not of a sealed column of its own table, or is not named for it |
| `wrapped-table` | a wrapped key anywhere but a table pinned in `quality/rules.json` |
| `blob-store` | a blob column with no registered store, or of a store that is weaker than the column or is not encrypted |
| `sealed-index` | an index, a unique constraint or a primary key over a sealed column (a blind index is allowed) |
| `key-class` | a primary key or foreign key over a secret, personal or customer-content column |
| `operational-derived` | a clear column whose name says it is derived from protected data (`last4`, `hash`, `domain`, `initials` and the like), and a CHECK that relates a clear column to a sensitive one |
| `sealed-query` | a query that uses a sealed or wrapped column in an expression, writes it from anything but a plain parameter, or inserts without a column list into a table that has one |
| `sealed-override` | a `sqlc.yaml` entry whose queries touch such a column and which lacks the two overrides that type them |
| `operational-flow` | a statement that copies a sensitive column into a clear one (an `UPDATE ... SET` or an `INSERT ... SELECT`) |

### Honest limits of the clear-column rules

`operational-derived` and `operational-flow` are best effort. They look at names (a column called `card_last4` is flagged however it was filled), at the columns a statement names, and at CHECKs; they do not follow a value through a function, a view, a trigger or application code, and they cannot tell that a free-text column holds an address. They catch the careless case. **A column's honest class is the author's to say, and the reviewer's to read in the inventory.** The same holds for `class=operational` on a column that in fact holds a person's data: the check cannot know.

Decisions on the existing tables are in the inventory's notes: no existing column holds a secret or a person's data in the clear. Two are worth a second look when the parts that fill them arrive: `kernel.organization_create_keys.principal` is declared operational because it is an opaque identifier from the identity part (if it ever holds an address or a name, it is personal and must be sealed), and `kernel.organizations.name` is a display name of a business, in a table that is global and so cannot be sealed with an Organization's key. The payload of a job is addressed below.

### Jobs: a payload is parameters, never data

`kernel.jobs.payload` is declared operational. That is a contract and not an enforcement: a payload is the identifiers and settings a handler needs to find its work (a row id, a version, a name of a kind of run) and never a secret, a person's data or a customer's content, which the handler reads from the table that holds it. Nothing checks the JSON. Sealing every payload was not done: the claim path reads payloads in bulk and the enqueue path writes thousands in one statement, so sealing would change both. `last_error` and `dedup_key` are operational on the same terms: an error text is the message of the handler's error, which must not hold a value (the same rule as for logs), and a deduplication key is an identifier.

## The run-time backstop

The migration check proves what is declared. `testlib.Guard(t, url, markers...)` looks at what the tests did: when the test ends, it reads every table of the database as the superuser and fails if a column named `_sealed` holds bytes that are not an envelope, a `_wrapped` column holds nothing, or a marker (a plaintext the test used, at least 8 bytes) is found in any other column, as text or inside bytes. `testlib.ScanText` does the same for a captured log. It does not find what the test never wrote, nor a value derived from a marker; it is used by the tests of `kernel/crypt`, and a package that stores a sealed column should use it in its own.

## Verified by

A fixture for every refusal and a control that passes for every rule; a test that every fixture is refused by its own rule and no other; a test that the rules and the generated inventory agree on the kernel's own migrations; the generated gate, which fails when `docs/reference/data-inventory.md` differs from what `make data-inventory` writes.

## What is NOT done

- Blob storage, and so no column of kind `blob` exists yet; the registry is empty.
- A check of what a handler puts in a job payload or an error text.
- Following a value through functions, views, triggers or code (see the limits above).
- A re-encryption tool: `reencrypt=` says it was done; nothing here does it.
- Declarations for objects other than tables and columns (a file, a queue message, a log field).
