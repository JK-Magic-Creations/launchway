# Commit conventions

<Status s="built" />

- One idea per commit, with a plain message that says what changed and why.
- Small commits. A reviewer reads each one.
- Run `make check` before you commit. It must pass with no findings.
- Never commit a secret. The history is scanned for them on every branch.
- A commit by an automated assistant ends with a line naming it as a co-author.
- Never edit a merged migration. Add a new one.

## Why these rules

A commit is one saved change with a note. Small commits with a clear note let a second reviewer read each change on its own, and let anyone later find out why a line is the way it is. A large commit that mixes ideas hides faults.

## A good message

The first line says what changed, in plain words, in about 70 characters. A short paragraph below it says why. For example: "Refuse a login that can change the database shape" on the first line, then two sentences about the risk it removes.

## Before it is merged

The gates run on every change, and the judge runs them with the main version's rulebook. See [the judge](../learn/gates-and-the-judge.md) and [the review standard](review-standard.md).
