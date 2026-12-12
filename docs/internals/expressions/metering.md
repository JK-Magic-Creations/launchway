---
title: "Expression metering: internals"
level: internals
status: exists
question: "How is the cost of an evaluation priced and bounded?"
---

# Expression metering: internals

**Question.** How is the cost of an evaluation priced and bounded?

**Up:** [Expression language](../../architecture/expressions.md)  
**Down:** [Expressions reference](../../reference/expressions.md)

## Code map

| File in `kernel/expression` | Holds |
|---|---|
| `meter.go` | `meter`, `charge`, `weigh`, the decorator, `meteredCall`, `meteredMake`, `meteredEqual`, `workRules`, `compareSteps` |
| `table.go` | The closed table of overloads and the `made` kind of each, for each language version |
| `price.go` | The static estimate: `sizeBytesPerStep`, `formatGrowth`, `formatNumberBytes`, `quoteGrowth` |
| `regexguard.go` | `maxRegexWork`, `regexWork` |
| `prechecks.go` | `maxScalarText`, `maxZoneText`, `maxPathText`, `maxShownBytes` |
| `eval.go` | `EvalMeasured`, `Usage`, `EvalError`, `ErrLimit` |
| `surface.go` | `MemoryCeiling`, `HeapFactor` |

## Algorithm

### The estimator

At save time the CEL cost estimator prices each call from the declared sizes of its arguments. A text read costs one step for each `sizeBytesPerStep` (32) bytes. A call that writes a list as text can grow it `formatGrowth` (4) times, and one number takes at most `formatNumberBytes` (512) bytes. A call that quotes text can grow it `quoteGrowth` (6) times. A key that is not a literal is priced by its length (`@keyread`). The estimate of an expression is the maximum over all branches, and it is refused above `CheckCost`.

### The account of one run

Each run has a `meter` that holds `bytes` made, `steps` taken, their limits (`MemoryBytes` and `RunCost`) and the first error `failed`. A hidden value `@meter` carries it to every call. A template shares one meter among all its segments.

`charge(bytes, steps)` adds both, saturating, and returns an error for the limit passed: `ErrLimit` joined with `ErrMemory` for bytes, and `ErrLimit` for steps. The error is also stored in `failed`, so an expression that absorbs the error with `||` or `?:` is still stopped when the run ends (`TestALimitThatTheExpressionAbsorbsStillStopsTheRun`).

### What a call makes

The table of functions gives each overload one `made` kind.

| Kind | What the call makes | Bytes charged |
|---|---|---|
| `madeFixed` | A number, flag or time | none |
| `madeShared` | A value that already existed | none |
| `madeEntries` | A list or map that holds values that already existed (sorting, slicing, zipping) | `entryBytes` (16) for each entry |
| `madeGrown` | A list that grows by appending | twice the entry bytes, because the library ends with up to twice the room |
| `madeFresh` | New text, bytes, list or map | the text and bytes in full, and 16 bytes for each entry or text |

The decorator wraps each call in the program.

- `meteredCall` runs the call, then charges the bytes of its answer by its kind. An error or unknown answer passes unchanged. A list joined to another is charged for what the join added.
- `meteredMake` charges a list or map literal before it is made: `entryBytes × (n + 1)`. For a map it then charges the bytes of the keys, divided by `sizeBytesPerStep`, as steps.
- `meteredEqual` charges `compareSteps` before `==` and `!=`: one step for numbers, flags and times, and the smaller of the two sizes for text, bytes, lists and maps.
- A call that compares each item with other items is charged before it runs, from the `workRules`:

  | Overloads | Steps |
  |---|---|
  | `sets.equivalent`, `hasExactly` | `len(a) × weigh(b) + len(b) × weigh(a)` |
  | `sets.contains`, `sets.intersects`, `hasAll`, `hasAny`, `hasOnly` | `len(a) × weigh(b)` |
  | `distinct` | `len(a) × weigh(a)` |
  | `in` on a list | `weigh` of the item |
  | sorts of each element type | `weigh(a) × (bits.Len64(len(a)) + 1)` |

  `weigh` is the size of a value: its text and bytes, and `entryBytes` for each entry. It stops counting at the limit, so a huge value is not walked to its end.
- A call whose operands have the type `dyn` is resolved at run time to the most expensive matching overload by `kindRank` and the largest work rule, so a call through `dyn` is charged as the same call with its kinds known (`TestACallThroughDynIsStoppedByTheMeterLikeAnyOther`, `TestEveryOverloadIsChargedTheSameThroughDyn`). The calls that the test generator cannot write are listed in `TestTheCallsTheGeneratorCannotWriteAreChargedTheSameThroughDyn`. An overload that is not on the table is refused when the environment is built (`TestAnOverloadOffTheTableDoesNotRun`). The charge of the most such a call could make in `meter.go` is a fallback that no test runs.

### The regular expression guard

A pattern is a literal and is compiled once at check time, with its step count `compiled.steps`. Before a match, `regexWork` computes `len(text) × steps`, times 4 for `regex.extractAll` and `regex.replace` because they also make a piece of text for each match. When the work exceeds `maxRegexWork` (8,000,000), the call is refused with a message that names `contains`, `startsWith` and `endsWith` for fixed text. For `regex.replace` a replacement is refused when `len(text) × len(replacement)` exceeds `16 × TextBytes`. After extraction or replacement, `chargeMatches` charges `matchBytes` (96) for each match found (`TestARegularExpressionIsBoundedBeforeItStarts`, `TestARegularExpressionRefusesQuickly`, `TestARegexLoopThatMakesMatchesIsStoppedByTheMemoryLimit`).

### Checks before a call

Some conversions are length-capped before they run: a text given to a number, time or duration conversion at most `maxScalarText` (256) bytes, a path at most `maxPathText` (4,096), a time-zone name at most `maxZoneText` (64). A message shows at most `maxShownBytes` (40) bytes of the text (`TestAConversionOfLongTextIsCheapWhateverItsLength`).

### The ceiling

The memory one evaluation holds live is at most `MemoryBytes + ValueBytes + ResultBytes + 2 × TextBytes`: what the calls make, the values handed in, the answer, and the working space of the one call that is running when the limit is reached (`Surface.MemoryCeiling`). A run goes over its limit by at most the one call that is running.

| Limits | `MemoryBytes` | `ValueBytes` | `ResultBytes` | `TextBytes` | Ceiling |
|---|---|---|---|---|---|
| Default | 16,777,216 | 1,048,576 | 262,144 | 262,144 | 18,612,224 |
| Maximum | 67,108,864 | 8,388,608 | 4,194,304 | 1,048,576 | 81,788,928 |

A server that runs evaluations at the default collector setting reserves `HeapFactor` (2) times the ceiling for each. `Checked.EvalMeasured` reports `Usage.MemoryBytes` and `Usage.Steps`, failed runs included.

## State machine

The meter has three states.

```mermaid
%% alt: State diagram of a meter. It is within limits while charges stay under MemoryBytes and RunCost. A charge that passes a limit makes the call fail and stores the error. After that the run is over limit and ends with that error even if the expression absorbs it.
stateDiagram-v2
  [*] --> within: "newMeter"
  within --> within: "charge under the limits"
  within --> over: "charge passes MemoryBytes or RunCost"
  over --> [*]: "run ends with ErrLimit"
  within --> [*]: "run ends with a Value"
```

*Figure: Once a charge passes a limit the meter keeps the error, so the run cannot end as a success.*

## Transactions and locks

The package opens no database transaction. A meter has one mutex, which guards its counters. A template's segments run one after another and share the meter.

## Concurrent cases

```mermaid
%% alt: Sequence diagram. A call of text.split runs. The meter charges the bytes of its answer. The charge passes the memory limit, so the call is replaced by an error that wraps ErrMemory and ErrLimit. The meter stores the error. The run returns an EvalError with the usage.
sequenceDiagram
  participant P as Program
  participant D as meteredCall
  participant F as Function
  participant M as Meter
  P->>D: "Exec(split(text, ','))"
  D->>F: "run the overload"
  F-->>D: "a list of very many texts"
  D->>M: "charge(weigh(list), 0)"
  M-->>D: "error: ErrMemory, ErrLimit"
  D-->>P: "an error value in place of the list"
  P-->>P: "EvalError and Usage"
```

*Figure: A call that makes too much is replaced by an error after it returns, so a run goes over by at most one call.*

A function that could make more than `TextBytes` computes the size of its answer and refuses before building it (`TestFunctionsRefuseToBuildMoreThanTheLimitBeforeBuildingIt`, `TestPaddingBuildsOnlyWhatIsNeeded`), so the call that goes over the memory limit is itself bounded.

## Complexity and scale

| Quantity | Bound | Constant |
|---|---|---|
| Steps of one run | 5,000,000 by default, 20,000,000 at most | `RunCost` |
| Bytes made by one run | 16 MiB by default, 64 MiB at most | `MemoryBytes` |
| Text, bytes or list made by one call | 256 KiB by default, 1 MiB at most | `TextBytes` |
| Work of one regular expression call | 8,000,000 | `maxRegexWork` |
| Entries of a value handed in | 1,000 by default, 5,000 at most | `VarSize` |
| Time of one run | 1 s by default, 5 s at most | `Timeout` |
| Time of one call on the largest input | 100 ms, judged only by `make timing` | `TestNoSingleCallRunsLong` |

The allocation test `TestNoCallAllocatesMoreThanItIsCharged` runs every overload on the table with the largest values a surface allows and with the largest whole number a limit allows for each that takes one. It holds what the call allocates to three times the bytes counted. It adds 4 bytes for each byte handed in, 96 for each list item (`conversionPerItem`) and, for runs on large values, 32 bytes for each step. It is part of `make check`. `TestAnUnderChargedNumberDrivenEntryIsFound` checks that the test finds a call that is charged too little. The time of a call is held to 250 nanoseconds a step, three times over, by `TestNoCallTakesLongerThanItIsCharged`, which runs only under `make timing` (the variable `LAUNCHWAY_TIMING`) and takes the median of nine runs. It is not a gate.

## Constants

| Constant | Value | File |
|---|---|---|
| `entryBytes` | 16 | `values.go` |
| `baseAlloc` (test) | 65,536 | `table_ratio_test.go` |
| `sizeBytesPerStep` | 32 | `price.go` |
| `formatGrowth` | 4 | `price.go` |
| `formatNumberBytes` | 512 | `price.go` |
| `quoteGrowth` | 6 | `price.go` |
| `maxRegexWork` | 8,000,000 | `regexguard.go` |
| `matchBytes` | 96 | `meter.go` |
| `maxScalarText` | 256 | `prechecks.go` |
| `maxZoneText` | 64 | `prechecks.go` |
| `maxPathText` | 4,096 | `prechecks.go` |
| `maxShownBytes` | 40 | `prechecks.go` |
| `HeapFactor` | 2 | `surface.go` |

## Errors

| Error | Meaning |
|---|---|
| `ErrLimit` | Wrapped by every error that says a limit was reached: steps, memory, size of the answer, time |
| `ErrMemory` | The data the calls made passed `MemoryBytes`; it also wraps `ErrLimit` |
| `EvalError` | `Message` and `Hint` in plain words, with the cause attached for `errors.Is` |
| `ValueError` | A value handed in does not match its declaration, checked before the run |

## Tests

| Test | Proves |
|---|---|
| `TestTheMemoryOfARunIsCountedAndLimited`, `TestAnEvaluationThatStaysUnderTheMemoryLimitIsNotCounted` | The account |
| `TestATemplateSharesOneMemoryAccount`, `TestSegmentsShareOneRunBudget`, `TestSegmentsShareOneDeadline` | A template shares its limits |
| `TestNoCallAllocatesMoreThanItIsCharged` | Allocation against charge |
| `TestOneEvaluationAtTheHighestLimitsMakesUnderTheMemoryLimit`, `TestARunAllocatesUnderTheCeiling`, `TestTheLiveHeapOfARunStaysUnderTheCeiling` | The ceiling and `HeapFactor` |
| `TestACallThroughDynIsStoppedByTheMeterLikeAnyOther`, `TestEveryOverloadIsChargedTheSameThroughDyn` | `dyn` is charged like typed calls |
| `TestTheRunBudgetStopsWhatTheCheckLetsThrough` | The meter stops what the estimate lets through |
| `TestAListBuiltInALoopCanBeReadInOneCall`, `TestCelFunctionsAreChargedBySize`, `TestCountingTheCharactersOfTextIsChargedByTheText` | Charges by size |
| `TestAllocationBudgets` | Budgets of the library functions |
