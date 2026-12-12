---
title: "Expression language: architecture"
level: architecture
status: exists
question: "How is an expression checked and metered?"
---

# Expression language: architecture

**Question.** How is an expression checked and metered?

**Up:** [Expression language](../concepts/expressions.md)  
**Down:** [Expression check](../internals/expressions/check.md) · [Expression metering](../internals/expressions/metering.md)

## Problem and scope

Conditions and computed values are written by users and evaluated on a server. An expression must be refused when it is saved if it can be too expensive, and must be stopped when it runs if it is. It must give the same answer for the same values, and it must read nothing but the values it is given.

The scope is the package `kernel/expression`. The package defines no surface. A module declares each **Surface**, the named place where expressions are used, with its values, the kind of result and its limits. The package is the only one that may import the CEL library (rule `expression-library`), and rule `expression-engines` refuses every other expression, template or scripting engine. A template, text with <code v-pre>${{ }}</code> segments, is the only templating.

## Invariants

| Id | Property | Enforced by | Test |
|---|---|---|---|
| EXP-1 | The same values on the same surface under the same language version give the same answer. | The library reads no clock and no file; map walks are in sorted key order. | `TestEvalIsRepeatableAcrossCalls`, `TestMapOrderNeverLeaks` |
| EXP-2 | An expression can call only the overloads on the table of its language version. | `Surface` building refuses an environment with an overload that is not on the table; the table is closed. | `TestTheTableOfFunctionsIsClosed`, `TestAnOverloadOffTheTableDoesNotRun` |
| EXP-3 | An expression whose worst-case cost exceeds `CheckCost` is refused when saved. | `estimate` compares the estimate with `Limits.CheckCost`. | `TestCheckTimeLimitsRefuse`, `TestHostileExpressionsAreRefusedAtSave` |
| EXP-4 | A run stops when it has taken `RunCost` steps. | The program has `cel.CostLimit(RunCost)` and the meter charges before each call. | `TestTheRunBudgetStopsWhatTheCheckLetsThrough`, `TestRunTimeLimitsStop` |
| EXP-5 | The data one run makes does not exceed `MemoryBytes`, and one run holds at most `MemoryCeiling` live. | The meter charges the bytes of each call as it returns; the answer of a call that passes the limit is replaced by an error wrapping `ErrMemory` after the call returns. | `TestTheMemoryOfARunIsCountedAndLimited`, `TestOneEvaluationAtTheHighestLimitsMakesUnderTheMemoryLimit`, `TestTheLiveHeapOfARunStaysUnderTheCeiling` |
| EXP-6 | A run stops at its deadline, and no single call runs long. | `context.WithTimeout(Timeout)`; loops check cancellation at each step; each function bounds its result before it builds it. | `TestLoopsAreStoppedPromptlyAtTheTimeout`, `TestNoSingleCallRunsLong` (the 100 ms bound is asserted only when `LAUNCHWAY_TIMING` is set, so it is not part of `make check`) |
| EXP-7 | A saved expression keeps its meaning under its language version. | The version is recorded with the checked expression; a golden corpus fixes every result and estimate. | `TestGoldenCorpus`, `TestAnExpressionIsRunByTheVersionItWasCheckedUnder` |
| EXP-8 | No surface can raise a limit past its maximum, and a call allocates no more than it is charged. | `NewSurface` refuses values over `MaxLimits`; the allocation test compares each overload with its charge. | `TestNoSurfaceCanRaiseALimitPastItsMaximum` (no case for `MemoryBytes` or `StringBytes`, which the code also refuses), `TestNoCallAllocatesMoreThanItIsCharged` |

## Components

| Component | File | Role |
|---|---|---|
| `Surface`, `Var`, `Limits` | `surface.go`, `limits.go` | What a place declares. |
| `Check`, `CheckVersion`, `Template` | `check.go`, `template.go` | Save-time pipeline. |
| `Checked`, `CheckedTemplate` | `check.go`, `template.go` | A checked expression; `Eval` and `EvalMeasured`. |
| Meter | `meter.go`, `table.go`, `price.go` | Charges steps and bytes. |
| Table of functions | `table.go` | One row for each overload and language version. |
| Mistakes table | `mistakes.go` | Messages and suggestions for common mistakes. |
| Library versions | `version.go`, `library.go` | `LibraryVersion` and the pinned CEL libraries. |
| Describe | `describe.go` | The values, limits and functions of a surface, for an editor. |

## Mechanism

```mermaid
%% alt: Sequence diagram. At save time the host calls Check with the surface and text. Check parses, type-checks, lints, estimates the cost and returns a Checked or the problems. At run time the host calls Eval with values. Eval validates the values, starts a meter, runs the program under the cost limit and deadline, and returns a Value or an error.
sequenceDiagram
  participant H as Host
  participant C as Check
  participant E as Eval
  participant M as Meter
  H->>C: "Check(surface, text)"
  C->>C: "parse, type-check, lint"
  C->>C: "estimate <= CheckCost"
  C-->>H: "Checked, or []Problem"
  H->>E: "Eval(ctx, values)"
  E->>E: "validate values against the surface"
  E->>M: "new meter, Timeout, RunCost"
  M->>M: "charge each call"
  M-->>E: "ErrLimit or ErrMemory when over"
  E-->>H: "Value, or EvalError"
```

*Figure: An expression is checked once when saved and evaluated many times, and the same limits are applied at both.*

A check runs these steps, and the first stage that refuses returns problems with a line, a column, a message and a suggestion. The details are in [Expression check](../internals/expressions/check.md).

1. Length against `SourceBytes`, valid UTF-8, not empty.
2. Parse, type check and lint.
3. Result kind against the surface.
4. Cost estimate against `CheckCost`.
5. Program preparation.

A run takes these steps.

1. Validate every value against the surface. A missing or undeclared name, a value of the wrong kind, a text or list over its declared size and a nesting deeper than 64 levels are refused with a `ValueError`.
2. Run the program under the deadline and the meter.
3. Convert the answer to a native value with a depth of 64 and a budget of `ResultBytes`, and check its kind against the surface again. An optional value that was not opened is refused.

```mermaid
%% alt: State diagram of one run. A run is validated, then running. A limit, a canceled context or an error stops it. A finished run is converted to a native value and ends done, or fails when the kind is wrong or the answer is too large.
stateDiagram-v2
  [*] --> validating
  validating --> failed: "ValueError"
  validating --> running: "values match the surface"
  running --> failed: "ErrLimit, ErrMemory or ctx error"
  running --> converting: "program ends"
  converting --> failed: "answer too large or wrong kind"
  converting --> done: "native value"
  done --> [*]
  failed --> [*]
```

*Figure: A run ends done or failed, and a limit that the expression absorbs still ends it failed.*

### Budgets

| Stage | Limit | Default | Maximum | Refusal |
|---|---|---|---|---|
| Save | `SourceBytes` | 4,096 bytes | 65,536 | a problem at line 1, column 1 |
| Save | `ParseDepth` | 40 | 100 | a syntax problem |
| Save | `PatternBytes` | 256 bytes | 1,024 | a lint problem |
| Save | `CheckCost` | 5,000,000 steps | 20,000,000 | a problem that names the estimate |
| Run | `RunCost` | 5,000,000 steps | 20,000,000 | `EvalError` wrapping `ErrLimit` |
| Run | `MemoryBytes` | 16 MiB | 64 MiB | `EvalError` wrapping `ErrMemory` and `ErrLimit` |
| Run | `Timeout` | 1 s | 5 s | `EvalError` wrapping `ErrLimit` |
| Run | `ResultBytes` | 256 KiB | 4 MiB | `EvalError` wrapping `ErrLimit` |
| Entry | `ValueBytes` | 1 MiB | 8 MiB | `ValueError` |
| Entry | `StringBytes` | 64 KiB | 1 MiB | `ValueError` |
| Entry | `VarSize` | 1,000 entries | 5,000 | `ValueError` |
| Call | `TextBytes` | 256 KiB | 1 MiB | `EvalError` before the call builds |

### Cost model

| Quantity | Rule | Constant |
|---|---|---|
| `CheckCost` | The CEL cost estimator with the declared sizes of the values: `Var.MaxEntries` or `VarSize` entries, `Var.MaxText` or `StringBytes` bytes. | `sizeBytesPerStep` 32 |
| `RunCost` | Steps charged before a call for work that grows with its input (set operations, sorts, `distinct`, `hasAll`, `in`), and one step for each byte a call reads or makes by its row in the price table. | `workRules` |
| `MemoryBytes` | The bytes a call makes, charged as it returns: fixed, shared, entries, grown or fresh. A list or map entry counts 16 bytes. | `entryBytes` 16 |
| Template | One shared deadline, one budget of steps, one memory account and one check ceiling for all segments, at most 200 segments. | `MaxSegments` 200 |
| Ceiling | `MemoryBytes + ValueBytes + ResultBytes + 2 × TextBytes`. | `Surface.MemoryCeiling` |
| Heap | `HeapFactor` times the ceiling, for a server at the default collector setting. | `HeapFactor` 2 |

At the default limits the ceiling is 18,612,224 bytes, and at the maximum limits it is 81,788,928 bytes. The package does not limit how many evaluations run at once. The program that runs them admits each by `MemoryCeiling`.

## Data model

The package stores nothing. A saved expression is the text and the language version, kept by the module that saved it. `Checked.LibraryVersion` reports the version. `CheckVersion` checks text saved under a stated version, and refuses a version the release cannot check with a message that lists `SupportedLibraryVersions`.

| Type | Meaning |
|---|---|
| `Problem` | `Line`, `Column`, `Message`, `Suggestion`, from 1 |
| `ProblemsError` | A list of problems as an `error` |
| `EvalError` | `Message`, `Hint`, and a cause that wraps `ErrLimit` or `ErrMemory` for a limit |
| `ValueError` | A value does not match its declaration; the fault is the caller's |
| `DeclarationError` | A surface declaration is refused when the surface is made |
| `Usage` | `MemoryBytes` and `Steps` of one evaluation, from `EvalMeasured` |

## Failure modes

| Failure | Error | Result | Test |
|---|---|---|---|
| Text over `SourceBytes`, invalid UTF-8, empty | `Problem` at line 1, column 1 | Nothing is stored. | `TestCheckProblems` |
| Syntax, unknown name, wrong type | `Problem` with the table message | The closest declared name for an unknown name. | `TestCheckProblems` |
| A pattern that is not a literal, over `PatternBytes`, or not RE2 | `Problem` from the lint stage | Nothing is stored. | `TestCheckProblems` |
| Estimate over `CheckCost` | `Problem` that names the estimate | Nothing is stored. | `TestCheckTimeLimitsRefuse` |
| A run over `RunCost`, `MemoryBytes`, `Timeout` or `ResultBytes` | `EvalError` wrapping `ErrLimit` | The run stops. | `TestRunTimeLimitsStop`, `TestResultSizeLimit`, `TestTheMemoryOfARunIsCountedAndLimited` |
| A regular expression whose text bytes times pattern steps exceed 8,000,000 | `EvalError` wrapping `ErrLimit` | Refused before the match. | `TestARegexLoopThatMakesMatchesIsStoppedByTheMemoryLimit` |
| A value that does not match its declaration | `ValueError` | Nothing runs. | `TestValuesAreCheckedAgainstTheirDeclarations` |
| An error that the expression absorbs, such as the result of a limit | `EvalError` wrapping `ErrLimit` | The run still stops, because the meter records `failed`. | `TestALimitThatTheExpressionAbsorbsStillStopsTheRun` |

## Limits

The limits are the table under [Budgets](#budgets). The source of each is the field of `Limits` with the same name in `kernel/expression/limits.go`, and the maximum is checked by `NewSurface`. The text of a regular expression is bounded by `maxRegexWork` (8,000,000, times 4 for `regex.extractAll` and `regex.replace`) in `regexguard.go`.

## Trade-offs

| Decision | Chosen | Not chosen | Reason | Cost accepted |
|---|---|---|---|---|
| Where cost is bounded | Twice: an estimate at save and a meter at run. | One of them. | The estimate rejects the expression before it is stored, and the meter covers what the estimate cannot know. | Both are kept in step by a corpus of estimates. |
| Functions | A closed table of overloads. | Whatever the library provides. | An upgrade of a library cannot add a function unseen (EXP-2). | Each library upgrade needs the table updated by hand. |
| Missing data | An error. | An empty value. | A mistyped key does not become a condition that is quietly false. | An author must write a default for data that may be absent. |
| Time | No clock. | `now()`. | The same expression gives the same answer (EXP-1); a surface passes the time as a value. | Each surface that needs the time declares it as a value. |
| Charge | Bytes made, charged after the call, plus steps charged before work that grows with input. | Counting wall time. | Time is not a number a gate can be built on; the timing test is not a gate. | A call's time is judged only by `make timing`. |

## Verification

The tests of the invariants are in the table. `TestGoldenCorpus` runs the 472 expressions of `testdata/corpus_v1.txt` (the test requires at least 150) and compares each result and each estimate. `TestNoCallAllocatesMoreThanItIsCharged` runs every overload on the table with the largest values a surface allows and holds what it allocates to three times the bytes counted plus what it reads, and it is part of `make check`. `TestNoCallTakesLongerThanItIsCharged` holds the time of a call to its steps with the median of nine runs; it runs under `make timing` with `LAUNCHWAY_TIMING` set and is not a gate. `FuzzCheck` and `FuzzEval` run the pipeline on generated text.

## Known limits

- The package gives no cap on the number of evaluations that run at once.
- The time of a call against its steps is checked by `make timing`, which is not a gate, because time on a loaded machine cannot be asserted.
- Language version 1 is the only version. The rule for a version 2 is in the [reference](../reference/expressions.md#versions-of-the-language-and-the-rule-that-keeps-them-still).
