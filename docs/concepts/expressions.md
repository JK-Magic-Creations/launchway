---
title: "Expression language"
level: concepts
status: exists
question: "What can an expression say, and what bounds it?"
---

# Expression language

**Question.** What can an expression say, and what bounds it?

**Up:** [Concepts](index.md)  
**Down:** [Expression language](../architecture/expressions.md)

The platform has one expression language, CEL, for every condition and computed value: whether a step runs, what a name is built from, which of two paths to take. An **expression** is a short text that computes one value from named input values. It is checked when saved and evaluated when it runs.

## What it is for

Conditions, names and branch choices need computed values. If each part of the platform invented its own language, authors would learn several, and each would need its own safety checks. One language gives them one syntax, one set of messages and one set of limits. Expressions are written by users and evaluated by a server, so the language is untrusted input to the server: it declares no function that reads a clock, a file, the network or the environment, and its cost is bounded before and during a run.

## The model

- A **surface** is a named place where expressions are used, such as a step condition. It declares the values an expression can read there, their types, the kind of answer required and the limits.
- Checking an expression against a surface gives either a checked expression or a list of problems. Evaluating a checked expression against values gives a value or an error.
- A template is text with expression segments. It is the only templating the platform has.
- Surfaces are declared by the parts that use expressions. The language itself declares none.

```mermaid
%% alt: Expression text and a surface go into check. Check returns a checked expression or problems. A checked expression and values go into evaluate, which returns a value or an error.
flowchart LR
  T["text"] -- "check" --> C["checked expression"]
  S["surface"] -- "values, result kind, limits" --> C
  C -- "problems" --> P["problem list"]
  C -- "evaluate" --> E["evaluation"]
  V["values"] -- "validated against the surface" --> E
  E -- "success" --> R["value"]
  E -- "limit or fault" --> X["error"]
```

*Figure: an expression is checked against a surface once, and the checked expression is evaluated against values each time it runs.*

## Guarantees

| Guarantee | Condition | Held by |
|---|---|---|
| Syntax errors, unknown names, wrong types and an answer of the wrong kind are reported when the expression is saved, with a line, a column and a message. An unknown name gets the closest declared name. | None. | [Expression invariants](../architecture/expressions.md#invariants) |
| Cost is bounded twice: an estimate from the declared sizes refuses an expression that is too costly when saved, and a meter stops a run that exceeds its step or memory limit. | The limits are those of the surface. | [Expression invariants](../architecture/expressions.md#invariants) |
| A run stops at its deadline: 1 second by default, 5 seconds at most. | None. | [Expression invariants](../architecture/expressions.md#invariants) |
| The same values give the same answer. | There is no clock, and a walk over a map is in sorted key order. | [Expression invariants](../architecture/expressions.md#invariants) |
| Only the functions on the language's closed table run. | None. | [Expression invariants](../architecture/expressions.md#invariants) |
| A saved expression keeps its meaning across versions of the language. | The checked expression records its language version, and a corpus of expected results fixes each version. | [Expression invariants](../architecture/expressions.md#invariants) |
| No surface can raise a limit above its maximum. | None. | [Expression invariants](../architecture/expressions.md#invariants) |

## What it does not do

- It is not a scripting language. It has no loops except named operations over lists and maps. It cannot read a file, call a network, run a program, read the environment or ask for the time. A surface that needs the time passes it in as a value.
- It does not cap how many evaluations run at once. The program that evaluates caps them.
- It does not declare surfaces. Each part that uses expressions declares its own.

## Go deeper

- Architecture: [expression language](../architecture/expressions.md).
- Internals: [expression check](../internals/expressions/check.md), [expression metering](../internals/expressions/metering.md).
- Reference: [expressions](../reference/expressions.md).
- Related: [job queue](job-queue.md). Terms are in the [glossary](../glossary.md).
