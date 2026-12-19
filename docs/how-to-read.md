---
title: How to read these docs
level: frame
status: exists
question: Which page answers my question?
---

# How to read these docs

**Question.** Which page answers my question?

The documentation is about the platform: its parts, how they work and how they are designed, as far as they are built. It has three levels. Each level answers one question about the same part, and each page links to the next level down.

## Three levels

| Level | Answers | Length | Contains | Example |
|---|---|---|---|---|
| Concepts | What is the part for, and what does it guarantee? | One screen and one diagram | What the part is for, its model, its guarantees with the condition under which each holds, what it does not do | [Organizations and isolation](concepts/tenancy.md) |
| Architecture | How does it work? | One topic per page | Invariants with the check that holds each, components, mechanism, failure modes, limits, trade-offs | [The wall](architecture/tenancy/wall.md) |
| Internals | How does it work exactly? | One mechanism per page | Code map, algorithm, state machine, locks, races, constants, errors, tests | [Binding](internals/tenancy/binding.md) |

[Reference](reference/index.md) pages hold tables of exact values, one row per identifier, each with its source. A Concepts page names no file, package or test; those appear one or two levels down.

## Following a thread down

One question, followed through all four kinds of page. The question is whether one Organization can read another's rows.

```mermaid
%% alt: The four kinds of page, each answering the next question: what, how, exactly how, which value.
flowchart LR
  C["Concepts"] -- "what is it" --> A["Architecture"]
  A -- "how does it work" --> I["Internals"]
  I -- "exactly how" --> R["Reference"]
  R -- "which value" --> V["the source file"]
```

*Figure: a reader moves from what a part is, to how it works, to its exact steps, to the value in the source.*

1. [Organizations and isolation](concepts/tenancy.md) states the guarantee and the condition it holds under.
2. [The wall](architecture/tenancy/wall.md) lists the invariants that hold it and the test that fails each one.
3. [Binding](internals/tenancy/binding.md) shows the statements that bind a transaction to one Organization.
4. [Schema](reference/schema.md) lists every table, and whether it is walled.

## Statuses

The status of a page is read from its front matter and shown at the top of the page. It is never written in the text.

| Status | Meaning | What may change |
|---|---|---|
| Built | The code is on the main branch and the checks cover it. | Only by a reviewed change that keeps the page true. |
| Building | The code is partly on the main branch or being written. A page for code on an unmerged branch names the branch. | Names, limits and behavior, until the work is merged. |
| Planned | Nothing, or only a small part, is built. The page states the problem, the fixed points of the design and the code it builds on. | Everything not stated as fixed. |

The status of every area is in the table on [Concepts](concepts/index.md#areas) and in the [roadmap](roadmap.md); a check fails when either table disagrees with the front matter of the page it links to.

## How guarantees are identified

A guarantee on a Concepts page states the condition under which it holds, and links to the Architecture page that lists the invariant. An invariant has an id made of a part prefix and a number, such as TEN-1, the first invariant of [the wall](architecture/tenancy/wall.md#invariants). The row names what holds the invariant (a database object, a type, a check or a test) and the test that fails when it stops holding. The prefix names the part, so one id means one invariant in the whole site.

Other conventions:

- A code span is an identifier, path or value that exists in the repository.
- A number is taken from a named constant, a migration, a default or a test assertion, and the same row or sentence names the source.
- Words have one meaning each. The [glossary](glossary.md) defines them.

## Where to start

| Question | Page |
|---|---|
| Can one Organization see another's data? | [Organizations and isolation](concepts/tenancy.md), then [the wall](architecture/tenancy/wall.md) |
| What happens if a worker dies? | [Job queue](concepts/job-queue.md), then [leases and fencing](architecture/jobs/leases-and-fencing.md) |
| What does the platform defend against? | [Security model](concepts/security-model.md), then [security](architecture/security.md) |
| What do I control in my own pipeline? | [Your pipeline is yours](concepts/your-pipeline-is-yours.md) |

## The five sections

The top of every page has five sections, one per reader:

| Section | For | Holds |
|---|---|---|
| [Overview](overview/index.md) | Anyone deciding whether Launchway is worth their time | What it is, who it is for, what is different, where it stands. |
| [Guides](guide/index.md) | Someone with one task to do | Task-first steps with real files and commands. |
| [Design](design/index.md) | Architects and engineers judging the design | Concepts, Architecture and Internals, the three depths above. |
| [Reference](reference/index.md) | Someone looking up one value | Limits, errors, configuration, schema, the feature ledger, the glossary and decisions. |
| [Contributing](development/index.md) | People who change Launchway's own code | How this repository is built and checked. Nothing in it is required of anyone who uses the platform. |

**Up:** [Launchway](index.md)  
**Down:** [Concepts](concepts/index.md) · [Glossary](glossary.md)
