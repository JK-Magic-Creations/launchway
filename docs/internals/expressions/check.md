---
title: "Expression check: internals"
level: internals
status: exists
question: "How is an expression checked before it is stored?"
---

# Expression check: internals

**Question.** How is an expression checked before it is stored?

**Up:** [Expression language](../../architecture/expressions.md)  
**Down:** [Expressions reference](../../reference/expressions.md)

## Code map

| File in `kernel/expression` | Holds |
|---|---|
| `check.go` | `Check`, `CheckVersion`, `checkAt`, `lint`, `Checked` |
| `template.go` | `Template`, `scanTemplate`, `endOfExpression`, `endOfString`, `locate`, `CheckedTemplate` |
| `env.go` | `newEnv`: the CEL environment of one surface and one version |
| `surface.go`, `limits.go` | `NewSurface`, `Var`, `Limits`, `DefaultLimits`, `MaxLimits` |
| `mistakes.go`, `problem.go` | The table of common mistakes and the `Problem` type |
| `version.go`, `library.go`, `table.go` | `LibraryVersion`, the pins, the functions and the table of overloads |
| `disabled.go` | Functions refused with a replacement |
| `price.go` | `estimate` and the size estimator |

## Algorithm

`Check(surface, text)` calls `checkAt` with the surface's current language version and result kind. `CheckVersion` does the same for a stated version, and returns the problem "saved under version N, which this release cannot check" with a suggestion that lists the supported versions when the surface has no environment for it.

`checkAt` runs these stages in order. The first stage that finds problems returns them, and the later stages do not run.

1. **Size.** `len(text) > Limits.SourceBytes` is refused at line 1, column 1. The text must be valid UTF-8 and not empty after trimming space.
2. **Parse.** `env.Parse` runs with `ParserRecursionLimit(ParseDepth)` and `ParserExpressionSizeLimit(SourceBytes)`. Parse issues are rewritten by `syntaxProblems` through the mistakes table (see below).
3. **Key reads.** `withKeyReads` wraps every index key that is not a literal (`x[k]`, `x[?k]`) in the function `@keyread`, which returns the key and costs one step for each 32 bytes of it, at the check and at the run. Without it the library would follow the key without charging for reading it (`TestAKeyOfAnyLengthIsReadInTheStepsItIsCharged`).
4. **Type check.** `env.Check` runs with `CrossTypeNumericComparisons(true)`, so whole and decimal numbers compare. Issues are rewritten by `checkProblems`. The validator `disabledFunctions` refuses `lowerAscii` and `upperAscii` and names `lower` and `upper`.
5. **Lint.** `lint` visits the syntax tree once.
   - The pattern functions `matches`, `regex.replace`, `regex.extract` and `regex.extractAll` need a pattern written out as a literal, at most `PatternBytes` long and valid RE2. A pattern taken from a value is refused because a payload could bring its own slow pattern.
   - A text literal that contains <code v-pre>${{</code> is refused (`template-in-text`).
   - A `timestamp(...)` or `duration(...)` literal that cannot be read is refused (`timestamp-text`, `duration-text`).
6. **Result kind.** The type of the answer must be accepted by the surface's `Result` (`ResultAny`, `ResultBool`, `ResultString`, `ResultStringList`, `ResultMap`, `ResultNumber` or `ResultScalar`). Otherwise the problem says what the expression gives and what the surface needs.
7. **Estimate.** `estimate` runs the CEL cost estimator with the surface's size estimator. Sizes are `Var.MaxEntries` (or `VarSize`) entries and `Var.MaxText` (or `StringBytes`) bytes, with `sizeBytesPerStep` 32 bytes to a step. An estimate whose maximum exceeds `CheckCost` is refused with the estimate in the message.
8. **Program.** `program` builds the CEL program with `cel.CostLimit(RunCost)`, `InterruptCheckFrequency(1)` and the meter decorator. A failure here is reported as a fault of the language and not of the expression.

The checked expression holds the surface, the language of its version, the text, the typed syntax tree, the program, the wanted result kind and the estimate (`Checked.Estimate`).

### The mistakes table

`mistakes.go` holds 48 rows. Each row has an id, the text that was written, the text to write instead, a message and a suggestion. A parse or check issue is matched to a row, and the problem shows the row's words and never the words of the parser or the checker (`TestNoMessageShowsTheParsersOrCheckersOwnWords`). For a name that is not declared, the suggestion lists the declared names (`unquoted-word`), and for an unknown function it names the closest known name by edit distance (`unknown-function`: "the closest name is startsWith"). The table also drives the "Common mistakes" section of the reference (`TestCommonMistakesInTheDocumentComeFromTheTable`), and a test runs every row (`TestEveryMistakeIsExplainedByItsRow`). Positions are corrected for multi-line text (`TestMistakesPointAtThePlaceInAMultiLineText`).

### The template scanner

`Template(surface, text)` first refuses text longer than `TextBytes` or not valid UTF-8. `scanTemplate` then walks the bytes once.

| Input | Result |
|---|---|
| <code v-pre>$${{</code> | The literal <code v-pre>${{</code> |
| <code v-pre>${{</code> | The start of a segment; `endOfExpression` finds its end |
| Any other byte | Literal text, copied by whole characters |

`endOfExpression` returns the first `}}` that is outside string literals and outside any `{ }` of the expression. `endOfString` reads single, double, triple-quoted and raw (`r'...'`) strings. A segment that is never closed is reported at its <code v-pre>${{</code>. Each segment is checked with `checkAt` at its position in the whole text, with the result kind `ResultScalar` (text, number or boolean). The line and column of a problem are therefore in the whole text, counted from 1 and in characters. A text with more than `MaxSegments` (200) segments is refused. The estimates of all segments are added, with saturation, and the total is held to `CheckCost`.

### Language versions and pins

A **language version** is a number, `LibraryVersion` (1), that is recorded with each checked expression and stored by the module with the text. The surface keeps one environment and one table of functions for each supported version, and a checked expression carries its own, so an expression is run by the version it was checked under.

The libraries of CEL are pinned to explicit versions.

| Library | Pin |
|---|---|
| optional types | 4 |
| strings | 5 |
| math | 2 |
| lists | 5 |
| sets | 2 |
| encoders | 0 (base64 only) |
| regex | 2 |
| bindings | 2 |
| two-variable comprehensions | 2 |
| cost model | 3 |

`TestPinsAreTheNewestVersionsOfThePinnedRelease` compares each pin with the newest version of the pinned release and fails when a release adds functions, until they are examined and the pin and the table are changed together. `TestTwoVersionsOfTheTableCoexist` shows the same text under two versions giving two answers.

## State machine

```mermaid
%% alt: State diagram of the check pipeline. Text moves through size, parse, key reads, type check, lint, result kind, estimate and program. Each stage except key reads can end in problems, and the program stage ends in a problem that reports a fault of the language. After the program the result is a Checked expression.
stateDiagram-v2
  [*] --> size
  size --> parse: "Parse: within SourceBytes, UTF-8, not empty"
  parse --> keyreads: "withKeyReads: parsed"
  keyreads --> typecheck: "wrapped"
  typecheck --> lint: "Check: typed"
  lint --> kind: "lint: patterns and literals read"
  kind --> estimate: "Result: kind accepted"
  estimate --> program: "estimate <= CheckCost"
  program --> [*]: "Checked"
  size --> problems: "refused"
  parse --> problems: "syntaxProblems"
  typecheck --> problems: "checkProblems"
  lint --> problems: "pattern or literal"
  kind --> problems: "wrong kind"
  estimate --> problems: "over CheckCost"
  program --> problems: "fault of the language"
  problems --> [*]
```

*Figure: The check returns either a `Checked` or the problems of the first stage that refused.*

## Transactions and locks

The package opens no database transaction and takes no lock. `Check` and `Template` write no shared state. Each evaluation creates its own meter (`newMeter`), so evaluations share no mutable state, and the program that runs them caps how many are in flight.

## Concurrent cases

A checked expression may be evaluated by several callers at once. Each call has its own meter, deadline and converted answer. The package's tests run under the race detector, and the tests of time and memory run again in a plain build, because the race detector slows tight loops by a large factor (`underRace` in `race_test.go`).

## Complexity and scale

| Quantity | Bound | Constant |
|---|---|---|
| Text of an expression | 4,096 bytes by default, 65,536 at most | `SourceBytes` |
| Nesting | 40 by default, 100 at most | `ParseDepth` |
| Template text | 256 KiB by default, 1 MiB at most | `TextBytes` |
| Segments in a template | 200 | `MaxSegments` |
| Cost estimate | 5,000,000 by default, 20,000,000 at most | `CheckCost` |
| Pattern | 256 bytes by default, 1,024 at most | `PatternBytes` |

## Constants

| Constant | Value | File |
|---|---|---|
| `LibraryVersion` | 1 | `version.go` |
| `MaxSegments` | 200 | `template.go` |
| `sizeBytesPerStep` | 32 | `price.go` |
| `pinOptional`, `pinStrings`, `pinMath`, `pinLists`, `pinSets`, `pinEncoders`, `pinRegex`, `pinBindings`, `pinComprehensions`, `pinCostModel` | 4, 5, 2, 5, 2, 0, 2, 2, 2, 3 | `version.go` |

## Errors

| Type | Raised when | Caller action |
|---|---|---|
| `Problem` | Any stage refuses the text. It holds `Line`, `Column`, `Message` and `Suggestion` of one finding. | Show the message and the suggestion at the position. |
| `ProblemsError` | A caller turns the list of problems into an `error` (`TestProblemsErrorListsEachProblem`). | Return it to the author of the expression. |
| `DeclarationError` | A surface is made with a declaration that is refused: a name that is not an identifier, starts with `_`, is reserved, names a group of functions or is repeated, or a limit over its maximum. | Correct the declaration in the module that makes the surface. |

## Tests

| Test | Kind | Proves |
|---|---|---|
| `TestCheckProblems`, `TestCheckTimeLimitsRefuse` | Unit | Problems and limits at save |
| `TestHostileExpressionsAreRefusedAtSave` | Unit | Expressions with a high worst-case cost are refused when saved |
| `TestRegexPatternsWrittenOutAreAccepted` | Unit | Literal patterns are accepted |
| `TestTemplateRendersSegments`, `TestTemplateProblemsPointIntoTheWholeText`, `TestTemplateReportsEveryProblem` | Unit | The scanner and positions |
| `TestSegmentsShareOneCheckCeiling` | Unit | A template is held to one check ceiling |
| `TestATemplateMarkerInsideQuotesIsRefusedInATemplateToo` | Unit | <code v-pre>${{</code> inside a literal is refused |
| `TestPinsAreTheNewestVersionsOfThePinnedRelease` | Unit | Pins |
| `TestAnExpressionSavedUnderAnUnsupportedVersionIsRefusedWithAWayOut` | Unit | Versions |
| `TestSurfaceDeclarationsAreRefused`, `TestNamespacesCannotNameValues` | Unit | Declarations |
| `FuzzCheck` | Fuzz | The pipeline on generated text |
