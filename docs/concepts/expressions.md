# Expression language

<Status s="review" />

Launchway has one expression language, CEL, for every condition and computed value in the product: whether a step runs, what a name is built from, which of two paths to take. An expression is a short piece of text that computes one value from named input values. It is checked when it is saved and evaluated when it runs.

## Why it exists

Conditions and computed values appear everywhere a platform is configured. If each area invented its own mini-language, authors would learn several, and each one would have to be secured and audited separately. A single language, owned by one package, gives one syntax, one set of error messages, one set of limits and one place to review.

Because expressions are written by users and evaluated by a server, the language is deliberately small. An expression cannot loop forever, change state, read a file, call the network, run a program, read the environment or ask for the time. It computes a value from the values it is given, and the same values always give the same answer.

## What it guarantees

- **Mistakes are found at save time.** Syntax, unknown names, wrong types and an answer of the wrong kind are reported with a line, a column, a message in plain words and, where cheap, a suggestion.
- **Cost is bounded twice.** The checker estimates the worst case from declared input sizes and refuses an expression over the ceiling when it is saved. The evaluator then counts the steps and the bytes it makes, and stops at the limit.
- **Time is bounded.** Every evaluation has a deadline (one second by default), and cancellation is noticed inside loops.
- **Results are deterministic.** There is no clock and no input or output. Map walks are in sorted key order.
- **One language.** A quality gate refuses any other expression, template or scripting engine, and permits the CEL library to be imported in one package only.
- **Saved expressions keep their meaning.** Each checked expression records the language version it was checked under, and a golden corpus of expressions with exact results fails a test if a result changes.

## Overview

```mermaid
%% alt: Expression text is checked against a surface that declares values, a result kind and limits. A checked expression is evaluated with real values and returns a value or an error.
flowchart LR
  T["Expression text"] --> C["Check<br/>(at save time)"]
  S["Surface:<br/>values, result kind, limits"] --> C
  C -->|"problems"| P["Line, column,<br/>message, suggestion"]
  C --> K["Checked expression"]
  K --> E["Eval<br/>(at run time)"]
  V["Values from<br/>the caller"] --> E
  E --> R["Value"]
  E -->|"failure"| X["Error:<br/>limit, value, evaluation"]
```

*Figure: An expression is checked against a surface, and a checked expression is evaluated against values.*

A **surface** is a named place where expressions are used, for example a step condition. It declares which values an expression can read there, with their types, and what kind of result is required. Modules register surfaces; the kernel ships none.

A template is text with <code v-pre>${{ ... }}</code> segments, each of which is an expression. It is the only templating in the product, and its result is a string.

## Status

The `expression` package is in review on a branch and is not yet on the main branch.

## Go deeper

- [The expression language, for authors](../reference/expressions.md): the language taught from nothing, every function and operator, and the limits, generated from the code.
- [Architecture of the expression language](../architecture/expressions.md): components, the check and evaluate flow, invariants, failure modes and design decisions.
- [Internals of the expression language](../internals/expressions.md): the check pipeline, the metering algorithm, the limits table and the error catalog.
- Related: [multi-tenancy](tenancy.md), [the job queue](job-queue.md), [quality gates](quality-gates.md). Terms are in the [glossary](../glossary.md).
