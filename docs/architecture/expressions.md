# Expression language: architecture

<Status s="review" />

This page describes how the expression package is built and how an expression moves from text to a value. The package lives in `kernel/expression` on the `expression` branch. The ideas are introduced in [the concepts page](../concepts/expressions.md); mechanisms and numbers are in [internals](../internals/expressions.md).

## Components

```mermaid
%% alt: A module registers a surface with the expression package. The package contains a checker, a closed table of functions, a cost estimator, a meter and an evaluator, all built on one pinned CEL library that only this package may import.
flowchart TB
  M["Module<br/>(registers surfaces)"] --> SF["Surface<br/>values, result, Limits"]
  SF --> CK["Check / Template<br/>save time"]
  CK --> TB["Closed table of functions<br/>per language version"]
  CK --> ES["Cost estimator"]
  SF --> EV["Eval / EvalMeasured<br/>run time"]
  EV --> MT["Meter<br/>bytes and steps"]
  EV --> VC["Value checks<br/>declared types and sizes"]
  TB --> CEL["Pinned CEL library<br/>imported by this package only"]
  ES --> CEL
  MT --> CEL
```

*Figure: The components of the expression package and what each depends on.*

| Component | Responsibility | Source |
|---|---|---|
| `Surface` | A named place: its values (`Var`), the required `Result`, its `Limits`. Created with `NewSurface`, which refuses a declaration over any maximum. | `surface.go`, `limits.go` |
| `Check`, `CheckVersion`, `Template` | Turn text into a `Checked` or `CheckedTemplate`, or return `[]Problem`. Nothing is evaluated. | `check.go`, `template.go` |
| Table of functions | Every overload an expression may call is named on a closed table, per language version, with what the call makes. | `table.go` |
| Cost estimator and prices | Worst-case cost at save time, from declared input sizes and per-function prices. | `check.go`, `price.go` |
| `Checked.Eval`, `EvalMeasured` | Run a checked expression with values, under a deadline, a step budget and a memory account. | `eval.go`, `meter.go` |
| Value validation | Checks every value the caller hands in against its declaration before anything runs. | `values.go` |
| `Describe` | A machine-readable description of a surface, built from the same declarations the checker uses. | `describe.go` |

## Check, then evaluate

The two phases have two types, so they cannot be confused: `Check` returns a `Checked`, and only a `Checked` has `Eval`. The zero `Checked` is not valid, and evaluating it is an error. A `Checked` is safe to evaluate from many goroutines at once.

```mermaid
%% alt: At save time the caller calls Check and gets a Checked or problems. At run time the caller calls EvalMeasured. The package validates values, creates a meter, evaluates under a deadline, checks the meter, converts the answer within the result limit and verifies its kind.
sequenceDiagram
  participant App as Calling module
  participant X as expression package
  participant L as CEL library
  App->>X: Check(surface, text)
  X->>X: length, UTF-8 and empty checks
  X->>L: parse, then type-check
  X->>X: lint, result kind, cost estimate
  X-->>App: Checked, or Problems
  Note over App,X: the text and LibraryVersion are stored
  App->>X: EvalMeasured(ctx, values)
  X->>X: names declared, context live, values valid
  X->>X: new meter for this run
  X->>L: ContextEval under timeout
  L->>X: each call charged to the meter
  X->>X: meter exceeded? answer within ResultBytes? kind verified?
  X-->>App: Value, Usage, or error
```

*Figure: Save-time check and run-time evaluation of one expression.*

## State of an expression

An expression has no stored state in the package. It is text that is either refused or turned into a `Checked`, and a `Checked` is immutable. The caller stores the text together with `LibraryVersion`.

```mermaid
%% alt: Text is checked and either refused with problems or becomes a Checked expression. A Checked expression is evaluated and ends in a value, a value error, or an evaluation error such as a limit.
stateDiagram-v2
  [*] --> Text
  Text --> Refused: Check returns Problems
  Text --> Checked: Check succeeds
  Checked --> Running: Eval
  Running --> Answered: Value
  Running --> ValueFault: ValueError
  Running --> Failed: EvalError, ErrLimit, ErrMemory
  Refused --> [*]
  Answered --> [*]
  ValueFault --> [*]
  Failed --> [*]
```

*Figure: The lifecycle of one expression, from text to outcome.*

## Invariants and where each is enforced

| Invariant | Enforced by |
|---|---|
| Only CEL is used to evaluate expressions; no other expression, template or scripting engine is imported anywhere. | Quality gate: rule `expression-engines` in `quality/rules.json` (an import ban, scope all). |
| Only `kernel/expression` imports the CEL library. | Quality gate: rule `expression-library`, with home `kernel/expression`. |
| An expression cannot read a clock, files, the network or the environment. | The environment declares no such functions; `now()` and `readFile(...)` are refused at save time (test `TestCheckTimeLimitsRefuse`). |
| Every callable overload is known and priced. | The table of functions is closed: the environment is refused at build if an overload is missing from it, and `TestTheTableOfFunctionsIsClosed` lists every overload. |
| What an expression means does not change under a language version. | `LibraryVersion` rules, pinned CEL library versions, and a golden corpus (`testdata/corpus_v1.txt`, 485 lines) held by `TestGoldenCorpus`. |
| Every limit refuses. | `limits_test.go` and `hostile_test.go` (behavior tests with hostile inputs). |
| Values handed in match their declaration. | `validateValues` before the run, returning a `ValueError`. |

## Failure modes

| Situation | Result |
|---|---|
| Syntax or type mistake, wrong result kind, over the cost ceiling | `Check` returns `[]Problem` with line, column, message and suggestion; `ProblemsError` wraps them for callers that want one error. |
| Value of the wrong kind or size handed to `Eval` | `*ValueError`: a fault of the calling program, a different type from `EvalError`. |
| Run exceeds step budget, memory, answer size or time | `*EvalError` wrapping `ErrLimit` (and `ErrMemory` for memory). |
| Caller's context cancelled or past its deadline | `*EvalError` wrapping the context error. |
| Missing field, bad conversion at run time | `*EvalError` with a message and a hint. |
| Expression saved under a version this release cannot run | `CheckVersion` returns a problem naming the supported versions. |

## Scale characteristics

Limits are per evaluation, and the package does not cap how many evaluations run at once; the program that runs them must. `Surface.MemoryCeiling()` gives the most one evaluation holds live, and the constant `HeapFactor` (2) gives the heap multiple to reserve. At the default limits the ceiling is the memory limit (16 MiB) plus values (1 MiB), answer (256 KiB) and twice the text limit (512 KiB). Tests assert the bounds:

- Every function's allocation is held to its charge in `make check` (`table_ratio_test.go`, an allocation measurement that is the same on every run).
- Time per call is held by a periodic check, `make timing`, which is not a gate because time on a loaded machine is not a number a gate can be built on.
- The heap of the worst runs is held to the ceiling (`TestTheLiveHeapOfARunStaysUnderTheCeiling` in `bounds_time_test.go`, which returns under the race detector and runs in the plain run of the package).
- Fuzz tests (`FuzzCheck`, `FuzzEval`) run their seeds in `make check`; `make fuzz` mutates them for longer.

## Security considerations

- Patterns are RE2, written out in the expression, never taken from data, so no input can bring its own slow pattern. A regular expression call is refused before it starts when the bytes of text times the pattern's compiled steps exceed 8,000,000.
- Values from callers are parsed and size-checked by the caller's program; raw JSON text is not handed in for expressions to parse.
- The time zone database is compiled in (`tz.go`), so results do not depend on the host.

## Design decisions

**One language, one package.** Alternatives: a language per area, or a general scripting language. Several languages multiply what must be learned, secured and audited; a scripting language cannot be bounded by a static cost estimate. CEL is non-Turing-complete by design, and confining it to one package, with a gate, keeps every expression checked the same way.

**Check at save time.** Alternative: report mistakes when the expression runs. Mistakes in a rule that runs rarely would surface in production. Save-time checking gives positions and suggestions to the author while the context is fresh.

**Estimate and meter.** Alternative: a timeout only. A deadline cannot stop a single long call, and it is not deterministic. Pricing every function by the bytes it reads and makes bounds each call before it runs, and the meter gives a second, run-time bound.

**Closed table with language versions.** Alternative: take whatever the CEL library offers. A library upgrade could silently change what saved expressions mean. Versions pin each extension library, and a test compares each pin with the newest release so an upgrade that adds functions fails until it is reviewed.

**One templating form.** <code v-pre>${{ }}</code> segments in text, with <code v-pre>$${{</code> as the escape, instead of a second template language. Each segment must give text, a number or true/false; lists and maps are written out explicitly, for example with `json.encode`.

Next: [internals of the expression language](../internals/expressions.md). Back to [concepts](../concepts/expressions.md). See also [the data layer](data-layer.md) and [the job queue](job-queue.md).
