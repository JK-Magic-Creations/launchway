# The wall between Organizations

<Status s="review" />

An Organization is the unit that owns data. Everything a customer makes belongs to one Organization, and no Organization can see or change another's rows. The wall is enforced in the database, so a mistake in the code above it cannot open it.

## How the wall works

Every table that holds an Organization's data has an `org_id` column and a row-level security policy keyed to the Organization that the current transaction is bound to. The application login cannot turn the policy off.

```mermaid
%% alt: A module function runs inside InOrg. InOrg binds the transaction to one Organization. A row of another Organization is refused on read, insert and update, by the database.
flowchart LR
  A["Module function<br/>takes a scope"] --> B["InOrg<br/>binds the transaction<br/>to one Organization"]
  B --> C[("Walled table")]
  C -->|"reads"| D["only this Organization's rows"]
  C -->|"insert or update<br/>with another Organization's id"| E["refused by the database"]
```

A module never opens a transaction itself. It is handed one that is already bound. The scope that names the Organization is a value only the kernel can make, and a module must take it as a parameter, so a function that forgets it does not compile.

## What a module can never do

| It cannot | What stops it |
|---|---|
| See another Organization's rows | Row-level security keyed to the bound Organization |
| Insert a row with another Organization's id | The policy's check on writes |
| Move a row to another Organization | The same check on updates |
| Forget the scope | It does not compile |
| Write while the Organization is suspended or deleting | `InOrg` refuses before the function runs |
| Read the Organizations table in its own queries | The query check refuses it |
| Run outside any Organization | Only a short, pinned list of kernel packages may, and they see no walled rows |

## The life of an Organization

```mermaid
%% alt: An Organization is active, may be suspended and resumed, then deleting, then deleted. The line only moves forward, except between active and suspended.
stateDiagram-v2
  [*] --> active
  active --> suspended
  suspended --> active
  active --> deleting
  suspended --> deleting
  deleting --> deleted
  deleted --> [*]
```

Active means reads and writes work. Suspended means reads work and writes are refused. Deleting means no module work runs, and a sweep removes the Organization's rows a batch at a time, table by table, found from the catalog, so a new walled table is swept the day its migration runs. Deleted means the data is gone and the row stays as a record. A trigger in the database enforces the line.

## Proof

A package that adds walled tables must run the wall suite. It finds every walled table in the catalog, runs each generated query as one Organization with another's ids, and fails on any leak. See [the tenancy API](../reference/tenancy.md).
