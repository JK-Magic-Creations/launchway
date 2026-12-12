---
title: Writing documentation pages
level: contributing
status: exists
question: Which rules does a documentation page follow?
---

# Writing documentation pages

**Question.** Which rules does a documentation page follow?

Every page answers one question, stated under its title and in its front matter. This page lists the rules for voice, the required sections of each level, the diagram rules and the phrases a page may not contain. [This documentation site](../development/this-site.md) lists the checks that refuse a page.

## Front matter

| Field | Value |
|---|---|
| `title` | The page title, the same as the first heading. |
| `level` | One of `frame`, `concepts`, `architecture`, `internals`, `reference`, `how-to`, `contributing`. |
| `status` | `exists` (on the main branch), `in-development` (on a branch or being written) or `next` (not built). The site shows the status above the page; the text never states it. |
| `question` | The one question the page answers. |

A page whose status is `in-development` names its branch in the front matter (`branch: name`); the theme prints the notice under the title, so no page writes one.

## Voice

- Write in the present tense, in the third person, as a statement: "The judge refuses a shallow clone."
- Put one claim in a sentence. Split a sentence over 35 words. Split a paragraph over six sentences, or make it a table.
- Define a term once, in the glossary and at its first use in bold. Then use exactly that term.
- Take every number from a named constant, a migration, a default or a test assertion, and name the source in the same row or sentence. Do not publish a measured figure that no test asserts.
- Follow every "cannot", "never" and "always" with its enforcer: a constraint, a rule id, a type or a test.
- State a partial property as the property and the gap: "The judge does not restrict the network of a run."
- Describe what exists on the main branch or is in development on a branch. Do not describe how a page or a design came to be.
- Use American spelling, the words of record in `docs/vocabulary.json`, and code identifiers in backticks exactly as in the code.

## Required sections

**Concepts** (at most 120 lines: one screenful of prose and one diagram).

| Section | Holds |
|---|---|
| Opening paragraph | What the area is, in two to four sentences, with the defined term in bold. |
| The problem it solves | A concrete failure, in three to five sentences. |
| Guarantees | A table: guarantee, meaning, held by, with a link to the invariant on the Architecture page. |
| How it fits | One diagram with a caption: what calls the area and what it calls. |
| What it is not | The adjacent responsibility and the part that owns it. |
| Go deeper | Links to Architecture, Internals, Reference and How-to pages. |

**Architecture** (every heading is required; "None" is an allowed answer, silence is not).

| Section | Holds |
|---|---|
| Problem and scope | What is in, what is out, who calls it. |
| Invariants | A table: id, property stated so that a test can fail it, what enforces it (database, type, gate or code), the test. |
| Components | A table: component, path, responsibility, and one dependency diagram with labeled edges. |
| Mechanism | A sequence diagram of the main flow and numbered steps that name identifiers. |
| Data model | An entity diagram with real table and column names, walled or global, and the constraints that carry invariants. |
| Failure modes | A table: situation, what happens, error value, test. |
| Limits | A table: limit, value, source constant or constraint. |
| Trade-offs | For each decision: the decision, the rejected alternatives, why, the cost accepted. |
| Verification | The gates and test files that hold the page true, which are integration and which are unit, and what is not tested. |
| Known limits | What the design does not cover, stated plainly. |

**Internals** (mechanisms; the reader has the source open).

| Section | Holds |
|---|---|
| Code map | A table: path, what it holds. |
| Algorithm | Numbered steps; each names the function and the statement it runs. |
| State machine | A state diagram in which each transition is named by the statement or function that makes it. |
| Transactions and locks | A table: step, transaction, isolation, lock taken, who else can hold it, behavior when held. |
| Concurrent cases | One sequence diagram for each race: two claimants, a takeover, an abandoned statement, a replay. |
| Complexity and scale | The cost of each operation in rows and indexes touched, and the plan test that asserts it. |
| Constants | A table with the file and identifier of each. |
| Errors | A table: value, raised when, what the caller does. |
| Tests | A table: file, what it proves, kind (unit, integration against PostgreSQL, fuzz, benchmark). |

**Reference** pages hold tables only, sorted, one row per identifier, each with its source path, and one introductory sentence. A page generated from code says so and names the generator.

**How-to** pages hold numbered steps (each a command or a file edit), then "What the gates check" with the rule ids that refuse a mistake, then "Done when".

**Next** pages state the problem, the principles the design holds to, the existing code it builds on, and the boundary of what is decided. They contain no protocol, table name, number or API name that does not exist, and they carry the sentence "Nothing on this page is built. It states the design's fixed points; the mechanism is not chosen."

## Diagrams

- Write a diagram in Mermaid, with `%% alt:` on the first line, and draw it with `npm run diagrams`. The light and dark drawings are committed.
- Choose the type by purpose. Use a sequence diagram for protocols, concurrency and races. Use a state diagram for the states of one object over time. Use an entity diagram for data, with real table and column names, and say in the caption which tables are walled. Use a flowchart only for a decision with labeled branches, or for a trust boundary or an import rule in which every edge is labeled with what crosses it.
- An unlabeled edge is a defect. A diagram has at most 12 nodes. Node names are code identifiers where one exists.
- Put a caption directly below the diagram, in the form `*Figure: <the one thing it shows, as a claim>.*` A claim such as "A paused worker cannot commit after a takeover, because every write matches its fence" is a caption. "The components of the queue" is not.
- Remove a diagram that restates the text. Every Architecture page has at least two diagrams. Every Internals page with a concurrent path has a sequence diagram of the race.

## Phrases a page does not contain

A reviewer searches for these words and phrases. A page that contains one fails review, unless the word is a code identifier in backticks.

| Kind | Phrases |
|---|---|
| Praise and filler | `simply`, `just`, `easily`, `seamless`, `robust`, `powerful`, `elegant`, `honest`, `basically`, `essentially`, `of course`, `note that`, `it is worth noting`, `as mentioned`, `various`, `a lot of`, `etc.`, `and so on`, `and more` |
| Intent instead of behavior | `should` (for behavior), `meant to`, `designed to`, `aims to`, `tries to`, `deliberately`, `carefully` |
| Time words | `currently`, `today`, `at the time of writing`, `for now` |
| Unmeasured claims | `fast` or `quickly` without a number, `scalable`, `secure` without the property, `safely` without the mechanism, `measurably`, `roughly`, `about` or `around` before a number |
| Person | `we`, `our`, `you should` |

**Up:** [How to contribute](index.md)  
**Down:** [This documentation site](../development/this-site.md)
