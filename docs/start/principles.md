# Principles

<Status s="built" />

These are the rules the existing code already follows. This page does not list intentions for parts that do not exist.

## Every check blocks

There is no baseline, no allow-list, no suppression comment and no switch that turns a check off. A check that is wrong is fixed for everyone. Every check has a test that feeds it a violation and expects it to refuse. See [the gates](../gates.md).

## A change cannot weaken the checks that judge it

The judge runs the gates of the main branch over the protected files of the main branch, so a change cannot loosen them to pass. A change to a protected file needs the owner's approval. See [the judge](../learn/gates-and-the-judge.md).

## One way to do each thing

Waiting, telling the time, starting a process, making an HTTP client, starting background work, reading configuration and evaluating an expression each have one home package. Everywhere else is refused by a check.

## Queries are written as SQL and generated

Every statement the code runs is written in a `.sql` file and turned into typed code. SQL text written in Go is refused, and a migration or query that breaks the data conventions fails the build. See [the data layer](../data.md).

## The wall between Organizations is held by the database

An Organization owns its data, and no Organization can read or change another's rows. The database enforces this, so a mistake in the code above it cannot open the wall. See [the wall](../learn/organizations-and-the-wall.md). This part is in review.

## One expression language

There is one expression language, CEL, checked when it is saved. No other template or scripting engine is allowed, and a check refuses one. See [the expression language](../learn/the-expression-language.md). This part is in review.

## Every feature free to everyone

Names in the code that stand for a plan or a paid edition are refused by a check. The paid part of the project is support.
