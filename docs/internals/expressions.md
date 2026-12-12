# Expression language: internals

<Status s="review" />

This page documents the mechanisms of the `kernel/expression` package, from the `expression` branch. For the structure see [architecture](../architecture/expressions.md). Identifiers are quoted from the code.

## Public surface of the package

| Identifier | Role |
|---|---|
| `NewSurface(name, doc, result, vars, limits)` | Declares a place. Returns `*DeclarationError` for an unnamed surface, a limit over `MaxLimits()`, or a value declared larger than any surface may hold. |
| `Check(s, text)`, `CheckVersion(s, text, version)` | Save-time check. Returns `(Checked, []Problem)`. |
| `Template(s, text)` | Save-time check of text with <code v-pre>${{ }}</code> segments. Returns `(CheckedTemplate, []Problem)`. |
| `Checked.Eval(ctx, values)`, `EvalMeasured` | Run-time evaluation. `EvalMeasured` also returns `Usage{MemoryBytes, Steps}`, including on failure. |
| `Checked.Text()`, `LibraryVersion()`, `Estimate()` | What to store, and the worst-case cost found at save time. |
| `Surface.Describe()`, `Namespaces()` | Machine-readable description for editors and the API, and the reserved namespace names. |
| `Surface.MemoryCeiling()`, `HeapFactor` | Admission figures for callers that run evaluations concurrently. |

Value types are built with constructors such as `BoolType()`, `StringType()`, `IntType()`, `ListOf(t)`, `MapOf(k, v)`, `OptionalOf(t)` and `AnyType()`, so no other package imports the CEL library. `Result` kinds: `ResultAny`, `ResultBool`, `ResultString`, `ResultStringList`, `ResultMap`, `ResultNumber`, and `ResultScalar` (what one template segment may give).

## The check pipeline

`checkAt` in `check.go` runs these stages in order and returns at the first stage that finds problems.

```mermaid
%% alt: The check pipeline in order: source length, UTF-8 validity, non-empty, parse, key-read rewrite, type check, lint, result kind, cost estimate, and program construction.
flowchart TB
  A["Length, UTF-8, not empty"] --> B["Parse"]
  B --> C["Key-read rewrite"]
  C --> D["Type check against the surface"]
  D --> E["Lint: disabled functions,<br/>pattern rules, literals"]
  E --> F["Result kind accepted?"]
  F --> G["Static cost estimate<br/>vs CheckCost"]
  G --> H["Build program with RunCost"]
  H --> I["Checked"]
```

*Figure: Stages of Check, in order.*

1. Reject text longer than `Limits.SourceBytes`, text that is not valid UTF-8, and empty text.
2. Parse. Syntax problems are translated into plain words by the table in `mistakes.go`, whose rows are each run by `TestEveryMistakeIsExplainedByItsRow`. Parse depth is bounded by `Limits.ParseDepth`.
3. Type-check against the surface's declared values. An unknown name gets a suggestion drawn from the known names.
4. Lint: calls of functions that are not available are refused with the replacement named (`lowerAscii` and `upperAscii` are refused in favor of `lower` and `upper`, which cover every alphabet by one rule); patterns must be written out as literals, within `PatternBytes`, and valid RE2; literal times and durations that cannot be read are refused; a <code v-pre>${{ }}</code> marker inside quotes is refused.
5. Accept the output type only if it fits the surface's `Result`. A type known only at run time is accepted here and verified again when the answer exists.
6. Estimate the worst-case cost (below) and refuse above `Limits.CheckCost`.
7. Build the CEL program with a cost limit of `Limits.RunCost`.

### Static cost estimate

`Surface.estimate` calls the CEL environment's `EstimateCost` with a `sizeEstimator` that knows each value's declared bounds: `Var.MaxEntries` (default `VarSize`, 1000) for lists and maps at every depth, and `Var.MaxText` (default the surface's `StringBytes`) for text and bytes. Functions added by the package carry their own prices (`price.go`): `constant()` for fixed work, `reads(...)` for one pass over inputs, and `builds(most, ...)` for calls that make text, a list or a map of at most a stated size. One unit is about one byte read or made. The estimate's maximum is compared with `CheckCost`; an unbounded estimate is reported as "no limit that can be found". The accepted estimate is available as `Checked.Estimate()`.

## Evaluation

```mermaid
%% alt: Evaluation stages: names declared, context live, values validated, meter created, program runs under a timeout, meter checked, answer converted within the result limit, kind verified.
flowchart TB
  A["beforeRun:<br/>names declared, context live"] --> B["validateValues:<br/>kind, sizes, depth"]
  B --> C["newMeter(Limits)"]
  C --> D["ContextEval under<br/>WithTimeout(Timeout)"]
  D --> E["meter.exceeded()?"]
  E --> F["toNative within ResultBytes"]
  F --> G["verify result kind"]
```

*Figure: Stages of EvalMeasured.*

`beforeRun` refuses a name the surface does not declare and a context already done. `validateValues` walks each value against its declared type and refuses a wrong kind, a `nil` where only an `OptionalOf` value may be nil, a list or map over its entry bound, a text over its byte bound, nesting deeper than `maxValueDepth` (64), or a total over `Limits.ValueBytes`. The walk looks at the context every `checkEvery` (1024) items so that a stopped caller does not wait for a large value. A fault is a `*ValueError{Name, Path, Message}`.

`run` evaluates under `context.WithTimeout(ctx, Limits.Timeout)`; an earlier caller deadline wins. When the step budget available is below the expression's estimate (the case for later segments of a template), it builds a program with that smaller limit. After the run, `meter.exceeded()` turns a remembered limit error into the failure even when the expression absorbed it. The answer is converted by `toNative` into `bool`, `int64`, `uint64`, `float64`, `string`, `[]byte`, `time.Time`, `time.Duration`, `[]any`, `map[string]any` or `nil`, charging `ResultBytes` for the text and entries; nesting over 64 levels is refused.

## The cost metering algorithm

Two budgets run together: steps (`RunCost`) and bytes made (`MemoryBytes`). The `meter` struct holds `bytes`, `steps`, `maxBytes`, `maxSteps` and `failed`, under a mutex.

1. A decorator (`meterDecorator`) wraps every call and every list or map literal in the program.
2. Every overload is on the closed table with one of five kinds of `made` (`table.go`): `madeFixed` (a fixed-size value), `madeShared` (a value that already existed), `madeEntries` (a new list or map of existing values: charges entries, not the text they hold), `madeGrown` (a list built by appending: charged at twice the entry size, because the final list has up to twice the room), and `madeFresh` (new text, bytes, list or map: charged at the size of the answer).
3. An entry of a list or map, and a text, counts `entryBytes` (16) beyond its own content. A list or map literal is charged `entryBytes * (entries + 1)` each time it is built.
4. The charge is made as the call returns. If `bytes > maxBytes`, the call is replaced by a `libraryError` wrapping `ErrLimit` and `ErrMemory`; if `steps > maxSteps` it wraps `ErrLimit`. The first such error is kept in `failed`, so a run goes over by at most the one call that was running.
5. Functions whose time depends on more than their input size are charged before they run: comparisons that look at every item against others (`in`, `distinct`, `sets.*`, the `has*` functions, sorting) by the bytes they would go through, and `size` of text by the text's length. A call whose work would exceed the steps left is refused without running (`stepsLeft`).
6. Regular expression calls are bounded before they start: bytes of text times steps of the compiled pattern must be at most `maxRegexWork` (8,000,000), or the call is refused with the numbers (`regexguard.go`, test `TestARegularExpressionIsBoundedBeforeItStarts`). Patterns are compiled once, at save time.
7. Calls that take text meant to be short are looked at first (`prechecks.go`): text read as a number, flag, time or duration is limited to 256 bytes (`maxScalarText`), a time zone name to 64 (`maxZoneText`) and a path given to `getPath` to 4096 (`maxPathText`); an error quotes at most 40 bytes (`maxShownBytes`).

A template shares one meter, one deadline and one step budget across its segments (tests `TestATemplateSharesOneMemoryAccount`, `TestSegmentsShareOneCheckCeiling`, `TestSegmentsShareOneRunBudget`, `TestSegmentsShareOneDeadline`).

### Estimate versus measured allocation

The charge is compared with what the Go runtime actually allocates by `table_ratio_test.go`, which runs in `make check`. `measureAlloc` runs a call twice and takes the lower `TotalAlloc` difference (reading `runtime.MemStats`), then holds it to its charge. The constants in that test: `allocPerChargedByte = 3` (the tightest value that holds; 2 fails only for `regex.replace` and `regex.extractAll`), `baseAlloc = 64 << 10`, `workingCopyPerInputByte = 4`, `workingPerStep = 32` and `conversionPerItem = 96`. The gate judges no wall-clock time, because time on a loaded machine is not a number a gate can be built on. Time is held to steps by a separate check that is not a gate, `make timing` (`LAUNCHWAY_TIMING=1`, median of nine runs on a quiet machine): `table_timing_test.go` for every function, and every bound of time in the other tests (`overBound`, among them a per-call bound of 100 ms on the largest inputs, `callBound`). The memory ceiling is held by `TestTheLiveHeapOfARunStaysUnderTheCeiling`, which watches the heap while the worst runs go on; `HeapFactor` (2) is the factor for a server that leaves the collector at its default.

## Limits

Defaults are in `limits.go` (`DefaultLimits()`); a zero field takes its default, and a field above `MaxLimits()` makes `NewSurface` fail.

| Limit | Default | Highest | Applied |
|---|---|---|---|
| `SourceBytes` | 4096 | 65536 | save |
| `ParseDepth` | 40 | 100 | save |
| `CheckCost` | 5,000,000 | 20,000,000 | save |
| `RunCost` | 5,000,000 | 20,000,000 | run |
| `PatternBytes` | 256 | 1024 | save |
| `MemoryBytes` | 16 MiB | 64 MiB | run |
| `StringBytes` | 64 KiB | 1 MiB | values handed in |
| `TextBytes` | 256 KiB | 1 MiB | one function's result; template source |
| `ResultBytes` | 256 KiB | 4 MiB | run |
| `ValueBytes` | 1 MiB | 8 MiB | values handed in |
| `Timeout` | 1 s | 5 s | run |
| `VarSize` | 1000 | 5000 | entries of declared values |

Also fixed in code: `MaxSegments` = 200 template segments, `maxValueDepth` = 64, and `maxRegexWork` = 8,000,000. `Surface.MemoryCeiling()` = `MemoryBytes + ValueBytes + ResultBytes + 2 * TextBytes`.

## Templates

`Template` scans for <code v-pre>${{</code>, ends a segment at the first `}}` outside quotes and outside any `{ }` of the expression, and treats <code v-pre>$${{</code> as a literal <code v-pre>${{</code>. Strings may be single-quoted, double-quoted, triple-quoted or raw. Each segment is checked by `checkAt` with `ResultScalar`, with positions mapped into the whole text. The segments together are held to `CheckCost` by the sum of their estimates. Evaluation renders whole numbers in decimal, other numbers in their shortest exact form, and booleans as `true` or `false`.

```cel
'registry/app:' + build.version
```

A template that uses it in text: <code v-pre>image: registry/app:${{ build.version }}</code>.

## Language versions

`LibraryVersion` is 1. `SupportedLibraryVersions()` lists what a release can run. The rule (`version.go`): nothing an expression written under an existing version means or gives may change under it. Extension libraries are pinned (for example `pinStrings = 5`, `pinMath = 2`, `pinLists = 5`, `pinCostModel = 3`); the encoder library is held to base64, because the product has its own JSON functions (`json.parse`, `json.encode`). `CheckVersion` refuses a version this release cannot run and lists the supported ones. `TestAnExpressionIsRunByTheVersionItWasCheckedUnder` shows one source giving two answers under two versions side by side.

## Error catalog

| Type or value | Raised when | Notes |
|---|---|---|
| `Problem{Line, Column, Message, Suggestion}` | Any save-time fault | Columns count characters; in a template they point into the whole text. |
| `ProblemsError` | A caller wants one error from several problems | Lists one problem per line. |
| `DeclarationError{Surface, Message}` | `NewSurface` or a language addition fails | A fault of the program, not of an author. |
| `ValueError{Name, Path, Message}` | A value handed to `Eval` does not match its declaration | Different type from `EvalError`. |
| `EvalError{Message, Hint}` | A run fails | `Unwrap` exposes the cause. |
| `ErrLimit` | Any limit reached: cost, answer size, time | Test with `errors.Is`. |
| `ErrMemory` | The memory account passed `MemoryBytes` | Also wraps `ErrLimit`. |

## Tests that hold this together

| Kind | Examples |
|---|---|
| Behavior tests of limits | `TestCheckTimeLimitsRefuse`, `TestRunTimeLimitsStop`, `TestResultSizeLimit` |
| Hostile-input tests | `TestFunctionsRefuseToBuildMoreThanTheLimitBeforeBuildingIt`, `TestTheRunBudgetStopsWhatTheCheckLetsThrough` |
| Metering tests | `TestTheMemoryOfARunIsCountedAndLimited`, `TestALimitThatTheExpressionAbsorbsStillStopsTheRun` |
| Allocation measurement | `table_ratio_test.go` (in `make check`) |
| Golden corpus | `TestGoldenCorpus` over `testdata/corpus_v1.txt`; `TestCorpusCoversEveryFunction` |
| Fuzz | `FuzzCheck`, `FuzzEval` (seeds in `make check`, longer runs by `make fuzz`) |

## Source files

`kernel/expression/`: `surface.go` (surfaces, types), `limits.go`, `check.go`, `template.go`, `eval.go`, `meter.go`, `table.go`, `price.go`, `prechecks.go`, `regexguard.go`, `values.go`, `mistakes.go`, `problem.go`, `version.go`, `describe.go`, `tz.go`. The import rules are in `quality/rules.json` (`expression-engines`, `expression-library`).

Back to [architecture](../architecture/expressions.md) or [concepts](../concepts/expressions.md). Related: [data layer internals](data-layer.md), [job queue internals](job-queue.md).
