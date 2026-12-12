---
title: "Data classification"
level: concepts
status: exists
question: "Where does the platform keep a secret or a person's data, and how is that kept true?"
---

# Data classification

**Question.** Where does the platform keep a secret or a person's data, and how is that kept true?

**Up:** [Concepts](index.md)  
**Down:** [Data classification](../architecture/classification/index.md) · [Encryption at rest](encryption-at-rest.md)

**Data classification** is a statement, written in the migration that makes each table and column, of what the column holds. The migration check reads the statements and refuses a change that leaves a secret, a person's data or a customer's content in the clear. The [data inventory](../reference/data-inventory.md) is written from the same statements.

## The problem it solves

A list of where secrets live, kept in a document, drifts from the schema. The first column added after the list was written is the one that holds an address in the clear. Here the answer to "where do we keep a secret" is the schema itself, and the build fails when a column does not say.

## The model

- Five classes, strictest first: `secret`, `personal`, `customer-content`, `operational`, `public`.
- Every table and column carries a `COMMENT` that names its class. The first three must be sealed, referenced by a uuid, or stored as an object of a registered encrypted store.
- A class may become stricter freely. It may become weaker only with the re-encryption declared.
- The rules have no exception list. A rule that is wrong is changed for everyone.

```mermaid
%% alt: A migration declares a class in a comment; the migration check reads the files and the migrated database; the inventory page is generated from the same declarations.
flowchart LR
  F["migration files"] -- "COMMENT: class, enc" --> V["migcheck"]
  V -- "refuses or passes" --> G["the gate"]
  F -- "same comments" --> I["data inventory"]
  D[("migrated database")] -- "catalog comments" --> V
```

*Figure: the declarations are read from the files and from the migrated database, and the inventory page is generated from them.*

## Guarantees

| Guarantee | Meaning | Held by |
|---|---|---|
| Nothing is unclassified | A table or column with no declaration is refused. | [CLASS-1](../architecture/classification/index.md#invariants) |
| A protected value is not stored in the clear | A secret, personal or customer-content column must be sealed, a reference, a blind index or a registered object. | [CLASS-4](../architecture/classification/index.md#invariants) |
| A query cannot take a sealed column apart | A query may select, return or write a sealed column only as itself. | [CLASS-8](../architecture/classification/index.md#invariants) |
| The class of an existing table is not weakened silently | A weaker class needs the re-encryption declared. | [CLASS-3](../architecture/classification/index.md#invariants) |

Two of the rules read names and statements, not meaning. The [limits](../architecture/classification/index.md#known-limits) say where an author's honest declaration is what remains.

## What it is not

- It does not seal anything. [Encryption at rest](encryption-at-rest.md) does.
- It does not classify objects other than tables and columns: a file, a queue message or a log field.

## Go deeper

[Architecture](../architecture/classification/index.md) · [The checks](../internals/classification/checks.md) · [Data inventory](../reference/data-inventory.md)
