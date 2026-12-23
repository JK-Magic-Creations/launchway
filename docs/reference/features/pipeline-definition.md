---
title: "Feature ledger: Pipeline definition"
level: reference
status: next
question: "Which capabilities does the platform specify in pipeline definition, and where is each specified?"
---

# Feature ledger: Pipeline definition

**In short.** 36 capabilities in this area. Each row carries its own status: this area mixes rows that are built, being built and planned. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Files and identity

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Default pipeline file at a fixed location in the repository, with a file size limit | - | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Built |
| Each Flight records the pipeline it ran, so history follows the pipeline across commits | - | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Pipelines live in Git at the commit the Flight is for; each branch runs its own pipeline text | No sync engine; the database only caches Git | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Planned |
| Pipeline file is plain data with a typed graph and closed conditions, no program logic in the file | Conditions stay data; CEL supplies meaning where a value must be computed | [Pipeline definition: Files and identity](../../architecture/pipelines/definition.md#files-and-identity) | Built |

### Top-level keys

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Pipeline name that is required and follows a fixed pattern and length | - | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Built |
| On: what starts a Flight; absent means manual only | - | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Built |
| Defaults block applying image, container, environment, timeout, retry and cache to every plain step unless it sets its own, with environment merged key by key | Image, environment and timeout are read; container, retry and cache are refused as not yet supported | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Building |
| Steps as a list that runs top to bottom with parallel blocks, or as a mapping, with at least one step and a cap on the count | - | [Pipeline definition: Top-level keys](../../architecture/pipelines/definition.md#top-level-keys) | Built |

### Steps

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Steps as a mapping keyed by name, with a name rule and a one-line description | - | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Built |
| Script step that runs commands in exactly one image or named container, with environment, working directory and shell | Image, commands and environment are read; the working directory, the shell and named containers are not yet supported | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Building |
| Values reach scripts only as environment variables and are never pasted into script text | - | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Built |
| Per-step environment values merged with defaults, with a reserved platform prefix protected | - | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Built |
| Per-attempt step timeout with a different default for each step kind, and separate waiting timeouts for input and approval steps | Plain steps are read, with their default and maximum as settings; approval and input steps are not yet supported | [Pipeline definition: Steps](../../architecture/pipelines/definition.md#steps) | Building |

### Order and conditions

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| CEL condition on a step over the trigger, inputs and outputs, for what the closed fields cannot say | Covered by CEL, one expression language for every condition | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Building |
| Template if condition that keeps or drops a step or list entry by parameter value | Covered by CEL, one expression language for every condition | [Pipeline definition: Order and conditions](../../architecture/pipelines/definition.md#order-and-conditions) | Planned |

### Inputs and forms

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Conditional field visibility, required, enabled and default rules, with dependencies tracked, circular references refused and a hidden input taking its default | Covered by CEL, one expression language for every condition | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Computed default for an input | Covered by a CEL expression | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |
| Option source parameter that is itself an expression over other inputs | Covered by a CEL expression | [Pipeline definition: Inputs and forms](../../architecture/pipelines/definition.md#inputs-and-forms) | Planned |

### Expressions

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| CEL decisions with a typed yes or no result, no loops or side effects, and a cost limit | - | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Expressions checked when saved for type and cost | - | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Conditions over arbitrary data with payload, variables, boolean logic and regular expressions | Covered by CEL, one language in every field | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Building |
| Numeric and pattern tests on outputs and inputs, such as greater than, matches and in a set | - | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |
| Status logic across steps, such as succeeded, failed, skipped and omitted | - | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |
| Expression-driven retry, approval and gate conditions | Covered by CEL, one language in every field | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |
| Event filters, event-to-input mappings and dedupe keys over the event body, headers and source | Covered by CEL | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |
| Result-trigger filters and mappings over the finished Flight, its outputs and Launch | Covered by CEL | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |
| Form context of inputs, the current person with groups, and the Flight event, for input visibility, computed defaults and option parameters | Covered by CEL | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |
| Verification rules, verify placeholders, routing matches and access rules written as expressions | Covered by CEL | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |
| Notification text and policy conditions written as expressions, and dynamic pipeline generation from Flight data | Covered by CEL | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |
| Expression-driven change risk weights and standard-change conditions over the change, service, component, environment, Flight and variables | - | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |
| Expression-driven transforms for software inventory records over record and value | - | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Planned |
| Shared helper functions for path walk, comparisons, membership, text, pattern match, glob, default, join, dates, hash, encoding and version | Dates, hashes, encoding and version helpers added | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Standard CEL library with optional types and literal-pattern limits | - | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Evaluation work budget, timeout, depth, length, result size and per-owner and global limits, run sandboxed | Every limit is a visible setting | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| Compile cache of programs shared across evaluations | - | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
| JSON Schema check of event bodies with a size cap and no remote references | - | [Pipeline definition: Expressions](../../architecture/pipelines/definition.md#expressions) | Built |
