# The expression language

<Status s="review" />

This page is the reference for authors: the language, every function and operator, and the limits. How the language is built is in [architecture](../architecture/expressions.md) and [internals](../internals/expressions.md); why it exists is in [concepts](../concepts/expressions.md). The reference tables below are generated from the code and a test fails when they are out of date.

::: v-pre

An expression is a short piece of text that works out one value from other values. It is how a person says "run this step only on release branches", "name the image after the version", or "fail unless the score is above 80", without writing a program.

The product has exactly one expression language, called CEL (Common Expression Language). It has no loops that run forever, no variables that change, no way to read a file, call the network or ask the time. Everything an expression can use is either written in it or handed to it.

This page teaches the language from nothing, lists every function with an example, explains what happens to missing data, and explains the limits and why they exist. Every example in it is run by a test, so what you read here is what happens.

## Where expressions are used

A place where expressions are allowed is called a surface (for example "step condition"). Each surface says two things:

- which values you can read there, each with a type (for example `branch` is text and `tags` is a list of text), and
- what kind of answer it needs: true or false, text, a list of text, a map, a number, or anything.

Your expression is checked twice:

1. **When you save it.** Mistakes are found at once and shown with the line and column, a message in plain words, and a suggestion where one is cheap (for example "did you mean branch?"). A saved expression is known to be well formed, to give the right kind of answer, and to be cheap enough to run.
2. **When it runs.** The values are real now, so a few things can still go wrong (a missing field, a list that is too short, a bad conversion). Those are errors with a message that says what to do.

The examples below use these values. They are the same on every example line:

| Value | Type | What it holds |
|---|---|---|
| `branch` | text | `"release/1.2"` |
| `count` | whole number | `3` |
| `tags` | list of text | `["b", "a", "c"]` |
| `nums` | list of whole numbers | `[3, 1, 2]` |
| `build` | map | `{"id": "x9", "attempt": 2, "labels": {"team": "core", "env": "prod"}}` |
| `payload` | any | `{"items": [{"name": "one", "size": 5}, {"name": "two", "size": 7}]}` |

In the example blocks, the line `expression => answer` means that the expression gives that answer, and `expression => error: words` means it fails with a message containing those words. Both sides are written in the language itself.

## The language by example

### Values

```cel
1 + 2 * 3                    => 7
10 / 3                       => 3
10 % 3                       => 1
10.0 / 4.0                   => 2.5
7u + 1u                      => 8u
'single quotes'              => "single quotes"
"double quotes"              => 'double quotes'
r'a\nb'.size()               => 4
'''three quotes'''.size()    => 12
true && !false               => true
null == null                 => true
[1, 2, 3]                    => [1, 2, 3]
{'a': 1, 'b': 2}             => {'b': 2, 'a': 1}
b'bytes'.size()              => 5
```

Whole numbers and decimals do not mix in arithmetic: `1 + 1.5` is refused when you save it, and you write `double(1) + 1.5`. Whole numbers divide to whole numbers, rounding toward zero. A number followed by `u` is unsigned. Text can be written with single or double quotes, over several lines with three quotes, or raw (`r'...'`) when backslashes should stay as they are.

### Comparing and combining

```cel
count > 2                    => true
count < 3.5                  => true
double(count) == 3.0         => true
branch != 'main'             => true
'a' < 'b'                    => true
count > 2 && branch.startsWith('release/') => true
count > 5 || branch.endsWith('.2')         => true
!(count > 5)                 => true
count > 2 ? 'many' : 'few'   => 'many'
'a' in tags                  => true
'x' in tags                  => false
'team' in build.labels       => true
```

`&&` and `||` stop as soon as the answer is known, so `has(build.x) && build.x == 1` is safe when `x` may be missing. Numbers of different kinds can be ordered (`count < 3.5` works), but `count == 3.0` is refused when you save it: write `double(count) == 3.0`. Comparing a number with text is refused too.

### Reading inside values

```cel
tags[0]                      => 'b'
nums[1] + nums[2]            => 3
build.id                     => 'x9'
build['id']                  => 'x9'
build.labels.team            => 'core'
payload.items[1].name        => 'two'
size(tags)                   => 3
tags.size() == 3             => true
```

A dot reads a field of a map; square brackets read a position of a list (counting from 0) or a key of a map. Text is joined with `+`. Everything else about text is a function: `'abc'.contains('b')`, `'abc'.size()` and so on (see the reference below).

### Converting

```cel
int('42') + 1                => 43
int(3.9)                     => 3
double(3) / 2.0              => 1.5
string(3) + ' items'         => '3 items'
string(true)                 => 'true'
bool('false')                => false
int('forty')                 => error: conversion
int(1e30)                    => error: overflow
uint(-1)                     => error: overflow
```

A conversion that cannot be done is an error, never a quiet zero or an empty string. `int(3.9)` is 3 because cutting off the fraction is what `int` is documented to do; use `math.round`, `math.floor` or `math.ceil` first when you want something else.

## How long text is

Length is counted in code points, the units of Unicode: `size('héllo')` is 5 whether the é is one code point or an e
followed by a combining accent that was typed as two (then the answer is 6, because there are six code points). A
character that looks like one but is made of several code points (some emoji, letters with several accents) counts as
more than one. Every position and length that a text function takes or gives is in code points too: `charAt`,
`substring`, `indexOf`, `lastIndexOf`, `padStart`, `padEnd`, `truncate` and the like. Bytes are counted only for bytes:
`size(bytes('é'))` is 2. The limits on text (`TextBytes`, `PatternBytes`, `SourceBytes`) are in bytes, because they
protect memory, so a text of 1,000 code points can be up to 4,000 bytes.

```cel
size('héllo')              => 5
size('🙂')                  => 1
size('e\u0301')             => 2
size(bytes('é'))           => 2
'héllo'.indexOf('l')       => 2
'héllo'.substring(1, 3)    => 'él'
```

## Missing data

Reading something that is not there is an error, not an empty value. That is on purpose: a quiet empty value turns a typing mistake in `build.lables.team` into a condition that is silently false.

```cel
build.nothing                => error: the key "nothing" is missing
tags[9]                      => error: no item at position 9
build.labels.nothing         => error: orValue
```

The error message tells you the two ways to say that absence is fine:

```cel
has(build.nothing)                     => false
has(build.id)                          => true
has(build.labels.team)                 => true
has(build.nothing) ? build.nothing : 'none' => 'none'
build.?nothing.orValue('none')         => 'none'
build.?id.orValue('none')              => 'x9'
build.?labels.?team.orValue('none')    => 'core'
tags[?9].orValue('none')               => 'none'
tags[?0].orValue('none')               => 'b'
build.getPath('labels.team')           => 'core'
build.getPath('labels.zone', 'none')   => 'none'
```

- `has(a.b)` is true when `b` is there. Use it in a condition.
- `a.?b` ("optional navigation") gives an optional value, which is either something or nothing. `.orValue(default)` opens it with a default, `.value()` opens it and fails if it is empty, and `.hasValue()` asks. Once you use `.?` the rest of the chain is optional too, so `a.?b.c.d` does not fail if `b` or `c` is missing.
- `value.getPath('a.b.0.c', default)` reads deep into nested data in one step (see the reference).

A value that is present but `null` is present: `has` is true and `.?` gives `null`. A value that the surface lists but the caller did not pass is a different mistake, reported as "has no value here".

## Loops over lists and maps

There are no loop statements. A list or map is walked by a small set of named operations that take a name for each item and an expression using it:

```cel
nums.all(n, n > 0)                     => true
nums.exists(n, n > 2)                  => true
nums.filter(n, n >= 2)                 => [3, 2]
nums.map(n, n * 10)                    => [30, 10, 20]
nums.map(n, n > 1, n * 10)             => [30, 20]
tags.sortBy(t, t)                      => ['a', 'b', 'c']
nums.sort()                            => [1, 2, 3]
tags.exists(t, t == 'a')               => true
build.labels.exists(k, k == 'team')    => true
build.labels.transformList(k, v, k + '=' + v) => ['env=prod', 'team=core']
tags.transformList(i, v, string(i) + v)       => ['0b', '1a', '2c']
[3, 1, 2].map(n, [3, 1, 2].filter(m, m > n).size()) => [0, 2, 1]
cel.bind(total, nums.sum(), total * 2) => 12
```

When a loop walks a map, the entries come in sorted key order, always, so the answer never depends on an accident of memory. The same holds for `keys()` and `values()`.

## Optional values, and the empty list

`first()` and `last()` on a list give optional values, because an empty list has no first item:

```cel
nums.first().value()                   => 3
nums.last().orValue(0)                 => 2
[].first().orValue('empty')            => 'empty'
nums.sort().first().value()            => 1
```

## Times and durations

An expression cannot ask what time it is: `now()` does not exist, because the same expression would give different answers each time it ran. A surface that needs the time passes it in as a value (for example `run.started`), and the expression works with that.

```cel
timestamp('2024-03-01T10:00:00Z') + duration('36h') == timestamp('2024-03-02T22:00:00Z') => true
timestamp('2024-03-01T10:00:00Z') - timestamp('2024-03-01T08:30:00Z') == duration('90m')  => true
timestamp('2024-03-01T10:00:00Z').getHours()            => 10
timestamp('2024-03-01T10:00:00Z').formatTime('%F')      => '2024-03-01'
timestamp('2024-03-01T10:00:00Z').truncate(duration('24h')) == timestamp('2024-03-01T00:00:00Z') => true
timestamp('2024-01-31T10:00:00Z').addMonths(1).formatTime('%F') => '2024-02-29'
duration('90m') > duration('1h')                        => true
duration('90m').getMinutes()                            => 90
timestamp('2024-03-01T10:00:00+02:00') == timestamp('2024-03-01T08:00:00Z') => true
timestamp('last friday')                                => error: not a time that can be read
```

All times are in UTC. Parsing accepts RFC 3339 text only ("2024-03-01T10:00:00Z"), and anything else is an error. Adding a duration, subtracting two timestamps (which gives a duration) and comparing are the plain `+`, `-` and `<` operators.

## Text with expressions inside

Some places take text rather than an expression, such as a message or an image name. In them, anything between `${{` and `}}` is an expression, and its value is written into the text:

```
Deploying ${{ branch }} (attempt ${{ build.attempt }}) to ${{ build.labels.env.upper() }}
```

gives `Deploying release/1.2 (attempt 2) to PROD`. This is the only templating in the product.

- Each segment must give text, a number or true or false. A list or a map is an error with a hint: write it out yourself, for example `${{ json.encode(tags) }}` or `${{ tags.join(', ') }}`. Whole numbers are written in decimal and other numbers in their shortest exact form (`2.5`, and `2` for `2.0`).
- A literal `${{` is written `$${{`. Everything else, including a lone `$`, `{{` or `}}`, is ordinary text.
- The `}}` that ends a segment is the first one that is outside quotes and outside any `{ }` of the expression, so `${{ {'a': {'b': 1}}.a.b }}` and `${{ '}}' }}` both work. Quotes may be single, double, triple or raw.
- A segment that is never closed is reported at the `${{` that opened it. Every other problem in a segment is reported at its place inside the whole text, counting lines and columns from 1 and columns in characters.
- A segment may span lines. Each segment is checked on its own, and then the whole text is held to the same limits as one expression: the worst cases of all its segments added together must be under the save-time cost ceiling, and at run time the segments share one deadline, one budget of steps and one limit on the size of the text made, so a hundred heavy segments cannot each take a turn at the full limit. A template may hold at most 200 segments.

## What every surface has, and what none has

Every surface has the same functions and the same limits; only the values and the kind of answer differ. No expression can read a file, make a network call, run a program, read the environment, or read a clock. Given the same values, an expression always gives the same answer.

Names such as `math`, `json`, `semver`, `base64`, `sets`, `lists`, `regex`, `strings`, `optional` and `cel` start groups of functions, so no surface may use them as the name of a value. The words of the language (`true`, `in`, `if` and a few more) are reserved as well. A surface that declares such a name is refused when it is made.

### How functions are named

The names of the functions this product adds follow one rule, so you can guess them:

- A function that works on one value is written on that value, in lowerCamelCase: `text.trimPrefix('v')`, `list.chunk(2)`, `when.addMonths(1)`.
- A function with no natural subject, or one that makes a value from text, lives in a lowercase group: `json.parse(text)`, `semver.compare(a, b)`, `base64.decodeUrl(text)`.
- A failure is an error that names the function and says what was wrong. Nothing returns an empty or zero value to hide a failure. Absence is spelled with optional values or a default you pass in.

The functions that come with the CEL libraries (strings, math, lists, sets, base64, regular expressions, optional values and two-variable loops) keep the names they have there.

## The limits, and why

Every limit is checked when you save, when it runs, or both, and every one has a test that proves it stops what it should. Surfaces may set tighter or looser values than these defaults, but never past the highest value in the last column: asking for more is a fault in the surface's declaration, found when the surface is made.

| Limit | Default | Highest | What it protects |
|---|---|---|---|
| Length of the expression | 4096 bytes | 65536 | A runaway paste cannot reach the parser. Long text belongs in a value, not in the expression. |
| Nesting depth | 40 levels | 100 | A deeply nested expression cannot overflow the parser's stack. |
| Cost estimate at save time | 5000000 steps | 20000000 | The checker works out the worst case from the declared sizes of the values (1000 entries, and texts of the surface's one-text limit, unless the surface says otherwise) and from the most each function can make. A loop inside a loop over a big list, or text padded to a megabyte a thousand times, is refused when saved, not found when it runs. |
| Cost at run time | 5000000 steps | 20000000 | The run is counted step by step and stopped when it passes the limit. Every function charges about one step for each byte it reads and each byte it makes. |
| Memory of one run | 16777216 bytes | 67108864 | The bytes of text, bytes, lists and maps that all the calls of one run (or of one template, with all its parts) make, counted as they are made. The run stops with `ErrMemory` (which also wraps `ErrLimit`) when it passes the limit. |
| Time | 1 second, and the caller's own deadline | 5 seconds | A loop looks for cancellation and the deadline at every step, so a stopped pipeline stops its expressions too. One call of a function is never longer than about 100 milliseconds on the biggest input, because the text it works on is bounded as below. |
| Regular expression length | 256 bytes | 1024 | Patterns are RE2, which cannot take exponential time and has no look-ahead or back-references. A pattern must be written out in the expression, never taken from data, so no payload can bring its own slow pattern. The same length limit holds for glob patterns and version ranges. |
| Text, bytes and lists made by one function | 262144 bytes | 1048576 | One call cannot build something huge. Each function works out how large its result will be and refuses before building any of it. Lists count 16 bytes for each item and 64 for each list or map made. Padding, chunking, zipping, grouping, parsing JSON, encoding JSON and base64 all stay under this. JSON may nest 64 levels, and a path may have 32 steps. |
| One text handed in | 65536 bytes | 1048576 | The longest single text or bytes among the values the caller hands in, at every depth, unless the value declares less (`Var.MaxText`). The save-time estimate prices a text of a value at this length, and the items of a list or map at their share of the whole value (the size of a value handed in, shared among the entries), so a list of a thousand texts is not priced as a thousand times the longest. |
| Size of the answer | 262144 bytes | 4194304 | An answer that gets kept (in a log, a database, a message) has a bound. Counted in the bytes of text and the entries of lists and maps. |
| Size of a value handed in | 1048576 bytes | 8388608 | The program that runs the expression hands it values. Each is checked against its declaration, at every depth, before anything runs: its kind, the kind of what it holds, its sizes and its total. |
| Entries of a value | 1000 | 5000 | The most entries a list or map in a value may have, at every depth, when the surface does not say (`Var.MaxEntries`). The save-time estimate and the run-time check use the same number. It is a separate declaration from the length of a text: a payload of two thousand paths may hold a text of six kilobytes. |

Two more rules are about trust rather than size. A function never reads the clock or anything outside its arguments. And maps carry no order, so every walk over a map is in sorted key order and `json.encode` writes sorted keys: the same values always give the same text, which matters when the text is a cache key or a signature.

### How the limits keep one call short, and the memory of a run

The time limit is checked between the steps of an expression and at every step of a loop, never in the middle of one
call of a function. So each call has to be short by itself, and it is: every function works out the size of what it will
make before making it, reads its input once, and is limited by the sizes above, so that on the biggest input the highest
limits allow no call takes more than about 100 milliseconds (a test runs every function on such an input and checks this on a build without the race detector, which slows tight loops far more than it can be scaled for).
The one kind of call whose time depends on more than the size of the text is a regular expression, whose time grows with
the text and with the size of the compiled pattern. So before it starts, the bytes of the text times the steps of the
compiled pattern must be at most 8,000,000, or the call is refused; for fixed text use `contains`, `startsWith` or
`endsWith`, which have no such limit. A loop costs one check for each of its steps, and a loop that builds a list is
slower than its step count suggests only by the size of the list.

Memory has a counter of its own. Every function, operator and macro an expression can call is one overload on a closed
table (see "The table of functions" below), and the table says what each overload makes: a value of fixed size, a value
that already existed, or new text, bytes, a list or a map. The run keeps one account for the whole evaluation, a template
with all its parts included, and charges every call that makes new data the bytes of its answer as it returns, counting
16 bytes for each entry of a list or map and each text. A list or map written in the expression is charged too, each
time it is made. When the account passes the memory limit the call that did it is replaced by an error that wraps
`ErrMemory`, so a run goes over by at most the one call that is running. Comparing two values with `==` is charged by the
smaller of the two. The functions that compare each item with other items (`sets.contains`, `sets.equivalent`,
`sets.intersects`, `distinct`, `hasAll`, `hasAny`, `hasOnly`, `hasExactly`, `in`, and sorting) are charged before they
run, by the bytes they would go through, so a list of long lists cannot make one of them run long; counting the
characters of a text (`size`) is charged by the length of the text. These charges count against the run cost, and the one
call that goes over is refused without running. A value handed in is checked against its declaration and the size
limits before the run starts.

What one evaluation can use at most is `Surface.MemoryCeiling()`: the memory limit, plus the largest values handed in,
plus the answer, plus the working space of the one call that is running. `Checked.EvalMeasured` says what a run used
(`Usage.MemoryBytes` and `Usage.Steps`), failed runs included. The package does not cap how many evaluations run at once;
the program that calls it must, and can admit each evaluation by that ceiling.

At the default limits the ceiling is 18,612,224 bytes (about 17.75 MiB: 16 MiB the calls may make, 1 MiB of values, a 256 KiB answer and 512 KiB of working space), and at the highest limits 81,788,928 bytes (78 MiB). That is the most one evaluation holds live, and a test enforces it: it watches the heap in use, with the collector set to be eager, while the worst runs that were reported go on (loops that split, reverse, flatten, sort, match and join, written typed and through `dyn`). At the default collector setting garbage is left until the heap has doubled, so a server that runs evaluations at the same time reserves `HeapFactor` (2) times the ceiling for each, and the same test holds the heap to that at the default setting. A call that goes through `dyn` is charged exactly as the same call with its kinds known, which a test proves for every overload on the table, and lists each of the few it cannot write a call for, with the reason. A call may also not allocate more than it is charged: a test runs every overload on the table with the largest values a surface allows, and again with the largest whole number a limit allows for each that takes one, and holds what it allocates to three times the bytes counted for it, plus what it reads (four bytes for each byte handed in, a hundred for each item of a list) and, for the runs on large values, thirty-two bytes for each step. That test is part of `make check`. The time a call takes is held to its steps (250 nanoseconds a step, three times over) by a periodic check that is not a gate, `make timing`, because time on a loaded machine is not a number a gate can be built on.

A run stopped by a limit fails with an error that you can recognize in code (it wraps `ErrLimit`) and that says in words what was exceeded and what to try.

### Values handed in are checked

`Eval` refuses a value that does not match what the surface declared, before running anything, with a `ValueError` (a different type from `EvalError`, because the fault is the caller's and not the author's). A whole number where a decimal number was declared (or the other way round), `nil` where nothing was declared to allow it, text where a list was declared, an item of the wrong kind inside a list or map, a list, map or text longer than the declared size, and a value that nests more than 64 levels (a map that holds itself, for example) are all refused. A value declared with `OptionalOf` may be `nil`, and the expression reads it with `orValue`.

A surface hands in parsed payloads: a pull request, a webhook or an event arrives as lists, maps and texts with declared
sizes, parsed by the program that runs the expression (which can refuse a payload that is too big or too deep before it
makes a value of it). It does not hand in raw JSON text for expressions to parse, because the declared size of a text says
nothing about what is in it; `json.parse` is there for the odd value that is itself JSON. To test many branch names or
paths against one pattern use `anyMatch`, `allMatch` or `countMatch` on the list, which make one pass, not a loop.

The package does not limit how many evaluations run at the same time, and does not need to be asked to: whatever
runs them caps the number in flight (a server admits an evaluation by `Surface.MemoryCeiling()`), since each can use up to
that much memory and up to the time limit.

## For module authors: what a template gives is data

A template or expression result is text that someone outside the module may control: a branch name, a commit message,
a tag, a value from a pull request. Treat it as data, never as program text.

- Pass it as an argument, or as the value of an environment variable, to the program a step runs. The program receives
  exactly the text, and nothing in it can change what the command is.
- Never splice it into a script, a command line, a SQL statement, a URL or a YAML file by writing it in with `${{ }}`
  inside the script text. A branch called `x; rm -rf ~` becomes a command that way.
- Where text has to go inside one of those anyway, use the function made for the place: `shell.quote(text)` for one word
  of a POSIX shell command (not for PowerShell or cmd.exe, and not for text already inside quotes), `url.encode(text)` or
  `url.encodePath(text)` for a part of a URL (a `.` or `..` folder in a path is an error, and an empty folder is kept as
  written), `path.join`, `path.base`, `path.dir` and `path.ext` for file paths (they work on the text only and never look
  at a file; `path.join` refuses a part that goes up a folder or starts again at the root, and `path.inside(folder, p)`
  says whether a path stays inside a folder, which a link in the real folders can still defeat), and
  `json.encode(value)` for JSON and for YAML. JSON text is also valid YAML,
  so build the value as a map and encode it rather than writing YAML by hand; `json.encode('a: b')` is `"a: b"`, which
  YAML reads as the text `a: b`.

Step results and file fingerprints reach an expression the same way as everything else: the host puts them in the values
of the surface (the `Vars` given to `NewSurface`) before the expression runs, and the expression only reads them. A
surface for the conditions of later steps might declare a map `steps` from a step name to a map holding its `status`,
and a map `files` from a path to the SHA-256 fingerprint of that file, which the host computed (the language does not
read files; `sha256()` is for text and bytes the host passes in). Then the conditions read like this:

```text
steps.build.status == 'succeeded'
steps.test.status in ['succeeded', 'skipped'] && files['dist/app'] != previous['dist/app']
```

and a template can pass a value on without any quoting by making it an environment value of the step, for example the
setting `RELEASE_TAG: ${{ tag }}`, never the script line `echo ${{ tag }}`.

## Common mistakes

These are the mistakes people make most, with exactly what the checker says about each and what to write instead. This
list is produced from the same table the checker uses, and a test runs every row.

<!-- mistakes:begin -->

- Written: `branch = 'main'`
  - Says: a single = does not compare. To ask whether two things are equal, write two: ==.
  - Write instead: `branch == 'main'`

- Written: `branch === 'main'`
  - Says: === and !== do not exist here. == and != already compare the kind as well as the value.
  - Write instead: `branch == 'main'`

- Written: `count <> 3`
  - Says: <> does not exist here. To ask whether two things differ, write !=.
  - Write instead: `count != 3`

- Written: `count > 1 & count < 5`
  - Says: a single & is not "and". To require both, write two: &&.
  - Write instead: `count > 1 && count < 5`

- Written: `count < 1 | count > 5`
  - Says: a single | is not "or". To accept either, write two: ||.
  - Write instead: `count < 1 || count > 5`

- Written: `count > 1 and count < 5`
  - Says: the word "and" does not join conditions. Write && between them.
  - Write instead: `count > 1 && count < 5`

- Written: `count < 1 or count > 5`
  - Says: the word "or" does not join conditions. Write || between them.
  - Write instead: `count < 1 || count > 5`

- Written: `not count > 1`
  - Says: the word "not" does not turn a condition around. Write ! in front of it, with the condition in brackets: !(count > 1).
  - Write instead: `!(count > 1)`

- Written: `if count > 1 then true else false`
  - Says: there is no if ... then ... else. Write condition ? value-if-true : value-if-false.
  - Write instead: `count > 1 ? true : false`

- Written: `count > 1;`
  - Says: a ; does not belong here. An expression is a single line of calculation with no ; at the end.
  - Write instead: `count > 1`

- Written: `branch == 'it's'`
  - Says: a quote inside text ends the text. Write \' for a quote inside, or put the text in double quotes: "it's".
  - Write instead: `branch == 'it\'s'`

- Written: `branch == 'main`
  - Says: the text that starts here is never closed. End it with the same quote it began with.
  - Write instead: `branch == 'main'`

- Written: `count > (1 + 2`
  - Says: a bracket is opened here and never closed. Add the matching closing bracket.
  - Write instead: `count > (1 + 2)`

- Written: `count > 1)`
  - Says: this closing bracket has no opening bracket. Remove it, or add the opening bracket it belongs to.
  - Write instead: `count > 1`

- Written: `branch ==`
  - Says: the expression stops where a value is needed. Write what the operator should work on.
  - Write instead: `branch == 'main'`

- Written: `${{ count > 1 }}`
  - Says: ${{ and }} are not written inside an expression. They mark an expression inside text; here write the expression alone.
  - Write instead: `count > 1`

- Written: `branch == ‘main’`
  - Says: these are typographic quotes, which are not quotes here. Use plain ' or " (word processors and chat tools swap them in).
  - Write instead: `branch == 'main'`

- Written: `` branch == `main` ``
  - Says: backticks do not quote text here. Use ' or " around text.
  - Write instead: `branch == 'main'`

- Written: `count > 1 # many`
  - Says: # does not start a comment. A comment starts with //.
  - Write instead: `count > 1 // many`

- Written: `branch =~ 'rel.*'`
  - Says: =~ and !~ do not exist here. To match text against a pattern, write text.matches('pattern').
  - Write instead: `branch.matches('rel.*')`

- Written: `branch.matches(/rel.*/)`
  - Says: a pattern is not written between slashes. Write the pattern as text in quotes: text.matches('rel.*').
  - Write instead: `branch.matches('rel.*')`

- Written: `build.in == 1`
  - Says: in is a word of the language, so it cannot be written after a dot as the name of a field. Read the field with brackets and quotes: build['in'].
  - Write instead: `build['in'] == 1`

- Written: `branch == main`
  - Says: there is no value or function called main here. The values here are: branch, build, count, nums, payload, tags; if you meant the text main, write it in quotes: 'main'.
  - Write instead: `branch == 'main'`

- Written: `branch.startWith('a')`
  - Says: there is no value or function called branch.startWith here. Did you mean startsWith?.
  - Write instead: `branch.startsWith('a')`

- Written: `True`
  - Says: True is not a value here. True, false and null are written in lower case.
  - Write instead: `true`

- Written: `build.id == None`
  - Says: None is not a value here. Write null, in lower case, for no value.
  - Write instead: `build.id == null`

- Written: `len(tags) > 1`
  - Says: there is no function called len. To count characters or items write size(x) or x.size().
  - Write instead: `size(tags) > 1`

- Written: `tags.length() > 1`
  - Says: there is no function called length. To count characters or items write size(x) or x.size().
  - Write instead: `tags.size() > 1`

- Written: `branch.toUpperCase() == 'MAIN'`
  - Says: there is no function called toUpperCase. Write upper() for capital letters.
  - Write instead: `branch.upper() == 'MAIN'`

- Written: `branch.toLowerCase() == 'main'`
  - Says: there is no function called toLowerCase. Write lower() for small letters.
  - Write instead: `branch.lower() == 'main'`

- Written: `branch == count.toString()`
  - Says: there is no function called toString. Write string(x) to turn a value into text.
  - Write instead: `branch == string(count)`

- Written: `branch.includes('a')`
  - Says: there is no function called includes. Write contains() to look for text inside text.
  - Write instead: `branch.contains('a')`

- Written: `branch.length > 1`
  - Says: length is not a field of text or a list. Write size(x) or x.size() to count the characters or items.
  - Write instead: `branch.size() > 1`

- Written: `tags.contains('a')`
  - Says: contains looks for text inside text, not an item in a list. To ask whether a list has an item, write item in list: 'a' in tags.
  - Write instead: `'a' in tags`

- Written: `'a' in branch`
  - Says: in looks inside a list or a map, not inside text. To look for text inside text, write text.contains('a').
  - Write instead: `branch.contains('a')`

- Written: `branch + count == 'a'`
  - Says: text and a number cannot be added together. Turn the number into text first: string(count).
  - Write instead: `branch + string(count) == 'a'`

- Written: `count == 2.5`
  - Says: a whole number and a decimal number cannot be compared as they are. Turn one into the other first: double(count) or int(x).
  - Write instead: `double(count) == 2.5`

- Written: `!count`
  - Says: ! needs true or false, and this is a whole number. Compare it first, for example count == 0 or count > 0.
  - Write instead: `count == 0`

- Written: `count && true`
  - Says: && and || join true-or-false values, and this is a whole number. Compare it first, for example count > 0.
  - Write instead: `count > 0 && true`

- Written: `count ? true : false`
  - Says: the part before ? must be true or false, and this is a whole number. Compare it first, for example count > 0 ? a : b.
  - Write instead: `count > 0 ? true : false`

- Written: `count / 2 == 1.5`
  - Says: a whole number divided by a whole number gives a whole number (the fraction is dropped), and this is compared with a decimal number. Turn the number into a decimal first: double(count) / 2.0.
  - Write instead: `double(count) / 2.0 == 1.5`

- Written: `count * 1.5 > 2`
  - Says: a whole number and a decimal number cannot be calculated with as they are. Turn the whole number into a decimal first: double(count).
  - Write instead: `double(count) * 1.5 > 2.0`

- Written: `tags[?0] == 'a'`
  - Says: a value read with ? may be missing, so it is an optional value, which cannot be compared as it is. Say what to use when it is missing: x[?0].orValue('') or x.?key.orValue('').
  - Write instead: `tags[?0].orValue('') == 'a'`

- Written: `tags[?0].size() > 1`
  - Says: a value read with ? may be missing, so it is an optional value, and text and list functions cannot be called on it. Say what to use when it is missing first: x[?0].orValue('') or x.?key.orValue('').
  - Write instead: `tags[?0].orValue('').size() > 1`

- Written: `count`
  - Says: this gives a number, but true or false is needed here. Make it a comparison, for example count > 0, or branch == 'main'.
  - Write instead: `count > 0`

- Written: `branch == '${{ branch }}'`
  - Says: this text contains ${{ }}, which means nothing inside the quotes of an expression. ${{ }} marks an expression inside text that is outside the expression; here write the expression itself, or the text without it.
  - Write instead: `branch == 'main'`

- Written: `timestamp('yesterday') < timestamp('2024-03-01T10:00:00Z')`
  - Says: this is not a time that can be read. Write year-month-day, a T, hour:minute:second and a Z, for example 2024-03-01T10:00:00Z (or an offset such as +02:00 in place of the Z).
  - Write instead: `timestamp('2024-03-01T09:00:00Z') < timestamp('2024-03-01T10:00:00Z')`

- Written: `duration('2 days') > duration('1h')`
  - Says: this is not a length of time that can be read. Write numbers with units run together: 90s, 15m, 36h or 1h30m (days are written in hours: 48h).
  - Write instead: `duration('48h') > duration('1h')`
<!-- mistakes:end -->

## The table of functions

Every function, operator and macro that an expression can call, from cel-go or from this package, is one overload with
an id, and `kernel/expression/table.go` names each id under the version of the language it belongs to (354 for
version 1). An overload that is not on the table of a version does not run in that version: building a surface
refuses an environment that has one, and a test lists every overload of the environment and fails if one is not on the
table, or if the table names one that is gone. So a function cannot reach an expression by being added to a library
the language is built on; upgrading cel-go cannot add one unseen (the pins in the next section say the same of the
libraries). For each overload the table says what a call makes, which is what the memory account of a run charges:
nothing but a small header (numbers, flags, times, and values that already existed), the entries of a new list or map
that holds values that already existed (sorting, reversing, slicing, zipping), or new text, bytes, lists or maps counted
in full. The functions that go through every item of a list against others, or compare deep values, are charged by
the bytes they go through, before they run (see the memory paragraph above).

## Versions of the language, and the rule that keeps them still

The language and its function library have a version number, `LibraryVersion` (now 1). Every checked expression and
template reports the version it was checked under (`LibraryVersion()`), and whatever stores an expression should store
that number with its text. `CheckVersion` checks text that was saved under a version and refuses, with a suggestion, one
this release does not support (`SupportedLibraryVersions` lists them).
An expression is run by the version it was checked under, not by the newest: each surface keeps the environment and the
table of functions of every version it supports (`Surface.LibraryVersions`), and a checked expression carries its own. A test
adds a version 2 that changes one function and shows the same text, checked under each, giving the two answers side by side.

The rule: nothing that an expression written under an existing version means or gives may change under that version.
A release that changes what any function gives, what any expression is refused for, or what any limit costs raises the
version, and either keeps the old rules working or lists the saved expressions it affects. A new function that makes no
existing expression mean something else does not raise it.

Two things hold the rule in place. Every library the language is built on is pinned to an explicit version, so upgrading
a dependency cannot add or change a function unseen (a test compares each pin with the newest and fails until the new
functions are looked at). And a golden corpus, `kernel/expression/testdata/corpus_v1.txt`, lists more than 450
expressions with their exact results and the estimate the save-time check gives them, one `expression => result @est=N` per line (`-` when the text is refused when saved), covering every function and the edge cases
(errors are written as `!` and the message). A test fails if any result or any estimate differs: a changed estimate changes which expressions may be saved, so it is as much a change of the language as a changed result. The corpus has lines that hold the rounding of the median, the case of Unicode letters (Turkish dotted and dotless i, the German sharp s), the parts of a URL that are missing (empty text, not null), the text of decimal numbers, the order of equal items in a sort, and which functions give an error and which give an empty or optional answer, the order of pre-release versions (numbers by value and below text), the width of a `^0.x` range and the nanoseconds that `addMonths` keeps. A line that has a result is never
edited under version 1, with one exception: the words of an error message that was wrong (it said "too large for a number" for a division by zero, for example) may be corrected, and so may a time or a length of time written as text that cannot be read, which failed at every run and is now refused when saved, and `path.join` of a part that leaves its folder, which was a way to escape one and is now an error, with the line changed to match and the change named in the commit; lines may be added at the end, and new lines get their result with
`go test ./kernel/expression -run TestGoldenCorpus -update`, which fills in only lines that have none.

### What version 2 will be

Nothing here is in force. It is the plan for the first release that has to change what an existing expression gives, so
that the change is made in one way. A version is a table (see the table of functions), and version 2 is
built from version 1 by `extendTable`: every overload of version 1 stays, with the same implementation, and the changed
ones get a new id (a `string_upper_v2`, say) that only the version 2 table names. An expression saved under version 1
is checked and run with the version 1 table for as long as it is kept, and a new expression gets the newest version
unless it asks for another. The package keeps both implementations side by side, which is why a changed function
is a new overload and not an edit.

What a release that raises the version must bring: `testdata/corpus_v2.txt`, which holds every line of the version 1
corpus (with the lines whose result changes marked) and the new lines; a test that runs the version 1 file under the
version 1 table and the version 2 file under the version 2 table, so that neither moves; and a list of which saved
expressions change, which is the lines of the version 1 corpus that differ plus a run of every stored expression under
both tables, so the people who own them can be told before they upgrade. Candidates, none decided: full case mapping
for text (`'ß'.upper()` is now `ß`, where the full mapping gives `SS`, and the dotted capital I), the text of a decimal
number that is minus zero (`-0`), and the error messages that name a function by its old form.

## For editors and the API

`Surface.Describe()` returns everything an editor needs to offer completion and help for a surface: the values with types and one-line descriptions, the limits, and every function with its signatures, a one-line summary and examples. It is built from the same declarations the checker uses, and a test refuses a function that has no summary or no example, so it cannot fall behind. This page's reference is generated from the same table.

## Reference

The functions below are the same on every surface. Types are written as in the signatures: `list(T)` is a list of anything, `map(K, V)` is a map, `optional(T)` is an optional value, `dyn` is any value. `x.name(...)` is a function written on a value.

<!-- reference:begin -->

### Language basics

#### `dyn`

`dyn(A) -> dyn`

Marks a value as of unknown type, so the checker does not object to how it is used.

```cel
dyn(1) == 1 => true
```

#### `has`

`has(x.field)`

True when a field or key is present. Use it before reading what may be missing.

```cel
has({'a': 1}.a) => true
has({'a': 1}.b) => false
```

#### `size`

`bytes.size() -> int`

`list(A).size() -> int`

`map(A, B).size() -> int`

`size(bytes) -> int`

`size(list(A)) -> int`

`size(map(A, B)) -> int`

`size(string) -> int`

`string.size() -> int`

The number of code points (Unicode characters) in text, bytes in bytes, or entries in a list or map. Positions and lengths in text functions are in code points too.

```cel
size('héllo') => 5
[1, 2, 3].size() => 3
{'a': 1}.size() => 1
```

#### `type`

`type(A) -> type(A)`

The type of a value, to compare with int, string, bool, double, list, map and so on.

```cel
type(1) == int => true
type('a') == string => true
```

### Conversions

#### `bool`

`bool(bool) -> bool`

`bool(string) -> bool`

True or false from the text "true" or "false" (any other text is an error).

```cel
bool('true') => true
bool('yes') => error: conversion
```

#### `bytes`

`bytes(bytes) -> bytes`

`bytes(string) -> bytes`

Bytes from text.

```cel
bytes('abc').size() => 3
```

#### `double`

`double(double) -> double`

`double(int) -> double`

`double(string) -> double`

`double(uint) -> double`

Decimal number from text or a whole number. Text that is not a number is an error.

```cel
double('1.5') => 1.5
double(2) => 2.0
double('x') => error: conversion
```

#### `int`

`int(double) -> int`

`int(duration) -> int`

`int(int) -> int`

`int(string) -> int`

`int(timestamp) -> int`

`int(uint) -> int`

Whole number from text, a decimal (cut towards zero), an unsigned number, a duration (in nanoseconds) or a timestamp (seconds since 1970). Text that is not a number is an error.

```cel
int('42') => 42
int(3.9) => 3
int(duration('2s')) => 2000000000
int('x') => error: conversion
```

#### `string`

`string(bool) -> string`

`string(bytes) -> string`

`string(double) -> string`

`string(duration) -> string`

`string(int) -> string`

`string(string) -> string`

`string(timestamp) -> string`

`string(uint) -> string`

Text from a number, true or false, bytes, a timestamp or a duration. A decimal number is written in the fewest digits that read back as the same number, and never with an exponent, the same as in a ${{ }} segment of a template. A number that is not finite is an error.

```cel
string(12) => '12'
string(true) => 'true'
string(1.5) => '1.5'
string(100000000.0) => '100000000'
string(0.000001) => '0.000001'
string(2.0) => '2'
string(duration('90s')) => '90s'
string(1.0 / 0.0) => error: not a finite number
```

#### `uint`

`uint(double) -> uint`

`uint(int) -> uint`

`uint(string) -> uint`

`uint(uint) -> uint`

Unsigned whole number from text, a number or a decimal. A negative number is an error.

```cel
uint('7') => 7u
uint(-1) => error: overflow
```

### Text

#### `camelCase`

`string.camelCase() -> string`

Words joined with each one after the first starting in upper case.

```cel
'foo-bar baz'.camelCase() => 'fooBarBaz'
```

#### `charAt`

`string.charAt(int) -> string`

The character at a position, counted from 0. Out of range is an error.

```cel
'hello'.charAt(1) => 'e'
'hello'.charAt(9) => error: index
```

#### `contains`

`string.contains(string) -> bool`

True when the text holds the other text.

```cel
'hello'.contains('ell') => true
```

#### `endsWith`

`string.endsWith(string) -> bool`

True when the text ends with the other text.

```cel
'a.tar.gz'.endsWith('.gz') => true
```

#### `format`

`string.format(list(dyn)) -> string`

Fills %s, %d, %f, %x, %o, %b, %e and %% in the text from a list of values.

```cel
'%s is %d'.format(['x', 3]) => 'x is 3'
'%.2f'.format([1.0]) => '1.00'
```

#### `indexOf`

`string.indexOf(string) -> int`

`string.indexOf(string, int) -> int`

The position of the first occurrence, or -1.

```cel
'hello'.indexOf('l') => 2
'hello'.indexOf('z') => -1
```

#### `join`

`list(string).join() -> string`

`list(string).join(string) -> string`

Joins a list of text with a separator (none by default).

```cel
['a', 'b'].join('-') => 'a-b'
['a', 'b'].join() => 'ab'
```

#### `kebabCase`

`string.kebabCase() -> string`

Words in lower case joined with dashes; useful for names and image tags.

```cel
'Release Candidate_2'.kebabCase() => 'release-candidate-2'
'HTTPServerName'.kebabCase() => 'http-server-name'
```

#### `lastIndexOf`

`string.lastIndexOf(string) -> int`

`string.lastIndexOf(string, int) -> int`

The position of the last occurrence, or -1.

```cel
'hello'.lastIndexOf('l') => 3
```

#### `lower`

`string.lower() -> string`

All letters in lower case, for every alphabet, the same on every machine (not just A-Z).

```cel
'Hello Ärger'.lower() => 'hello ärger'
```

#### `matches`

`matches(string, string) -> bool`

`string.matches(string) -> bool`

True when the text matches a regular expression (RE2). The pattern must be written out between quotes.

```cel
'release/1.2'.matches('^release/[0-9.]+$') => true
matches('abc', 'b') => true
```

#### `padEnd`

`string.padEnd(int, string) -> string`

Pads the end with a character (or text) until the text is the given length.

```cel
'ab'.padEnd(5, '.') => 'ab...'
```

#### `padStart`

`string.padStart(int, string) -> string`

Pads the beginning with a character (or text) until the text is the given length. Longer text is left as it is.

```cel
'7'.padStart(3, '0') => '007'
'abcd'.padStart(2, '0') => 'abcd'
'7'.padStart(3, '') => error: padding
```

#### `regex.extract`

`regex.extract(string, string) -> optional(string)`

The first match as an optional value (empty when nothing matches); with one group, that group.

```cel
regex.extract('v1.2', '[0-9]+').value() => '1'
regex.extract('abc', '[0-9]+').hasValue() => false
```

#### `regex.extractAll`

`regex.extractAll(string, string) -> list(string)`

Every match, in order.

```cel
regex.extractAll('a1b22', '[0-9]+') => ['1', '22']
```

#### `regex.replace`

`regex.replace(string, string, string) -> string`

`regex.replace(string, string, string, int) -> string`

Replaces matches of a regular expression; \1 in the replacement is the first group. The pattern must be written out.

```cel
regex.replace('a1b22', '[0-9]+', '#') => 'a#b#'
regex.replace('2024-03', '([0-9]+)-([0-9]+)', '\\2/\\1') => '03/2024'
```

#### `replace`

`string.replace(string, string) -> string`

`string.replace(string, string, int) -> string`

Replaces every occurrence of a text, or only the first n when a count is given.

```cel
'a-b-c'.replace('-', '+') => 'a+b+c'
'a-b-c'.replace('-', '+', 1) => 'a+b-c'
```

#### `reverse`

`list(T).reverse() -> list(T)`

`string.reverse() -> string`

Text or a list in the opposite order.

```cel
'abc'.reverse() => 'cba'
[1, 2, 3].reverse() => [3, 2, 1]
```

#### `snakeCase`

`string.snakeCase() -> string`

Words in lower case joined with underscores.

```cel
'fooBar baz'.snakeCase() => 'foo_bar_baz'
```

#### `split`

`string.split(string) -> list(string)`

`string.split(string, int) -> list(string)`

Splits text at a separator, into at most n parts when a limit is given.

```cel
'a,b,c'.split(',') => ['a', 'b', 'c']
'a,b,c'.split(',', 2) => ['a', 'b,c']
```

#### `startsWith`

`string.startsWith(string) -> bool`

True when the text begins with the other text.

```cel
'release/1.2'.startsWith('release/') => true
```

#### `strings.quote`

`strings.quote(string) -> string`

The text in double quotes, with special characters escaped.

```cel
strings.quote('hi') => '"hi"'
```

#### `substring`

`string.substring(int) -> string`

`string.substring(int, int) -> string`

The text from a start position, up to an end position when given. Positions count from 0.

```cel
'hello'.substring(1, 3) => 'el'
'hello'.substring(3) => 'lo'
'hello'.substring(9) => error: index
```

#### `trim`

`string.trim() -> string`

Removes white space from both ends.

```cel
'  hi  '.trim() => 'hi'
```

#### `trimPrefix`

`string.trimPrefix(string) -> string`

The text without the given beginning, if it has it.

```cel
'release/1.2'.trimPrefix('release/') => '1.2'
'abc'.trimPrefix('x') => 'abc'
```

#### `trimSuffix`

`string.trimSuffix(string) -> string`

The text without the given ending, if it has it.

```cel
'a.tar.gz'.trimSuffix('.gz') => 'a.tar'
```

#### `upper`

`string.upper() -> string`

All letters in upper case, for every alphabet, the same on every machine.

```cel
'Hello ärger'.upper() => 'HELLO ÄRGER'
```

### Lists

#### `chunk`

`list(T).chunk(int) -> list(list(T))`

Splits a list into lists of at most n items.

```cel
[1, 2, 3, 4, 5].chunk(2) => [[1, 2], [3, 4], [5]]
[1].chunk(0) => error: at least 1
```

#### `distinct`

`list(T).distinct() -> list(T)`

The list without repeated values, in order of first appearance.

```cel
[1, 2, 1, 3, 2].distinct() => [1, 2, 3]
```

#### `first`

`list(V).first() -> optional(V)`

The first item as an optional value (empty for an empty list).

```cel
[7, 8].first().value() => 7
[].first().hasValue() => false
```

#### `flatten`

`list(dyn).flatten(int) -> list(dyn)`

`list(list(T)).flatten() -> list(T)`

One level of nesting removed, or the given number of levels.

```cel
[[1], [2, 3]].flatten() => [1, 2, 3]
```

#### `groupBy`

`list.groupBy(item, key)`

A map from each key (which must be text) to the list of items that have it, in their original order.

```cel
['apple', 'avocado', 'banana'].groupBy(s, s.substring(0, 1)) => {'a': ['apple', 'avocado'], 'b': ['banana']}
[1, 2].groupBy(n, n) => error: must be text
```

#### `hasAll`

`list(T).hasAll(list(T)) -> bool`

True when the list holds every value of the other list.

```cel
[1, 2, 3].hasAll([1, 2]) => true
```

#### `hasAny`

`list(T).hasAny(list(T)) -> bool`

True when the list holds at least one value of the other list.

```cel
[1, 2, 3].hasAny([3, 9]) => true
```

#### `hasExactly`

`list(T).hasExactly(list(T)) -> bool`

True when the two lists hold the same values, whatever the order and repeats.

```cel
[1, 2].hasExactly([2, 1]) => true
```

#### `hasOnly`

`list(T).hasOnly(list(T)) -> bool`

True when every value of the list is in the other list.

```cel
[1, 1].hasOnly([1, 2]) => true
```

#### `last`

`list(V).last() -> optional(V)`

The last item as an optional value (empty for an empty list).

```cel
[7, 8].last().value() => 8
```

#### `lists.range`

`lists.range(int) -> list(int)`

The whole numbers from 0 up to n (not included).

```cel
lists.range(3) => [0, 1, 2]
```

#### `mean`

`list(double).mean() -> double`

`list(int).mean() -> double`

`list(uint).mean() -> double`

The average of a list of numbers, as a decimal number. An empty list is an error (there is no average of nothing), and so is a list with a number that is not finite.

```cel
[1, 2, 6].mean() => 3.0
[0.5, 1.5].mean() => 1.0
[].mean() => error: empty list
```

#### `median`

`list(double).median() -> double`

`list(int).median() -> double`

`list(uint).median() -> double`

The middle value of a list of numbers, as a decimal number: the middle one of the sorted values, or the average of the two middle ones when there is an even number of them. An empty list is an error.

```cel
[5, 1, 3].median() => 3.0
[1, 2, 3, 10].median() => 2.5
[].median() => error: empty list
```

#### `slice`

`list(T).slice(int, int) -> list(T)`

The items from a start position up to an end position (not included).

```cel
[1, 2, 3, 4].slice(1, 3) => [2, 3]
```

#### `sort`

`list(bool).sort() -> list(bool)`

`list(bytes).sort() -> list(bytes)`

`list(double).sort() -> list(double)`

`list(duration).sort() -> list(duration)`

`list(int).sort() -> list(int)`

`list(string).sort() -> list(string)`

`list(timestamp).sort() -> list(timestamp)`

`list(uint).sort() -> list(uint)`

A list of numbers, text, true/false, times or durations in ascending order.

```cel
[3, 1, 2].sort() => [1, 2, 3]
['b', 'a'].sort() => ['a', 'b']
```

#### `sortBy`

`list.sortBy(item, key)`

Sorts a list by a key worked out for each item. The sort is stable: items with equal keys stay in the order they had.

```cel
['bb', 'a', 'ccc'].sortBy(s, s.size()) => ['a', 'bb', 'ccc']
['bb', 'cc', 'a', 'dd'].sortBy(s, s.size()) => ['a', 'bb', 'cc', 'dd']
```

#### `sum`

`list(double).sum() -> double`

`list(int).sum() -> int`

`list(uint).sum() -> uint`

The total of a list of numbers; an empty list gives 0. A whole-number total that does not fit is an error, not a wrong number.

```cel
[1, 2, 3].sum() => 6
[1.5, 2.5].sum() => 4.0
[].sum() == 0 => true
[9223372036854775807, 1].sum() => error: overflow
```

#### `zip`

`list(T).zip(list(U)) -> list(list(dyn))`

Pairs the items of two lists of the same length.

```cel
[1, 2].zip(['a', 'b']) => [[1, 'a'], [2, 'b']]
[1].zip([1, 2]) => error: same length
```

### Maps

#### `keys`

`map(K, V).keys() -> list(K)`

The keys of a map, in sorted order.

```cel
{'b': 1, 'a': 2}.keys() => ['a', 'b']
```

#### `merge`

`map(K, V).merge(map(K, V)) -> map(K, V)`

A map with the entries of both; where both have a key, the second one wins.

```cel
{'a': 1, 'b': 2}.merge({'b': 3}) => {'a': 1, 'b': 3}
```

#### `values`

`map(K, V).values() -> list(V)`

The values of a map, in the sorted order of their keys.

```cel
{'b': 1, 'a': 2}.values() => [2, 1]
```

### Numbers

#### `math.abs`

`math.abs(double) -> double`

`math.abs(int) -> int`

`math.abs(uint) -> uint`

The size of a number without its sign.

```cel
math.abs(-3) => 3
math.abs(-1.5) => 1.5
```

#### `math.bitAnd`

`math.bitAnd(int, int) -> int`

`math.bitAnd(uint, uint) -> uint`

Bitwise and of two whole numbers.

```cel
math.bitAnd(6, 3) => 2
```

#### `math.bitNot`

`math.bitNot(int) -> int`

`math.bitNot(uint) -> uint`

Bitwise not of a whole number.

```cel
math.bitNot(0) => -1
```

#### `math.bitOr`

`math.bitOr(int, int) -> int`

`math.bitOr(uint, uint) -> uint`

Bitwise or of two whole numbers.

```cel
math.bitOr(4, 1) => 5
```

#### `math.bitShiftLeft`

`math.bitShiftLeft(int, int) -> int`

`math.bitShiftLeft(uint, int) -> uint`

Moves the bits of a whole number left.

```cel
math.bitShiftLeft(1, 3) => 8
```

#### `math.bitShiftRight`

`math.bitShiftRight(int, int) -> int`

`math.bitShiftRight(uint, int) -> uint`

Moves the bits of a whole number right.

```cel
math.bitShiftRight(8, 2) => 2
```

#### `math.bitXor`

`math.bitXor(int, int) -> int`

`math.bitXor(uint, uint) -> uint`

Bitwise exclusive or of two whole numbers.

```cel
math.bitXor(5, 1) => 4
```

#### `math.ceil`

`math.ceil(double) -> double`

The next whole number up.

```cel
math.ceil(1.2) => 2.0
```

#### `math.floor`

`math.floor(double) -> double`

The next whole number down.

```cel
math.floor(1.8) => 1.0
```

#### `math.greatest`

`math.greatest(a, b, ...) or math.greatest(list)`

The largest of the numbers given, or of a list of numbers. An empty list is an error.

```cel
math.greatest(1, 5, 3) => 5
math.greatest([4, 9, 2]) => 9
```

#### `math.isFinite`

`math.isFinite(double) -> bool`

True when the decimal is neither infinite nor NaN.

```cel
math.isFinite(1.0) => true
```

#### `math.isInf`

`math.isInf(double) -> bool`

True when the decimal is infinite.

```cel
math.isInf(1.0 / 0.0) => true
```

#### `math.isNaN`

`math.isNaN(double) -> bool`

True when the decimal is not a number.

```cel
math.isNaN(0.0 / 0.0) => true
```

#### `math.least`

`math.least(a, b, ...) or math.least(list)`

The smallest of the numbers given, or of a list of numbers. An empty list is an error.

```cel
math.least(4, 2, 8) => 2
math.least([4, 9, 2]) => 2
```

#### `math.round`

`math.round(double) -> double`

The nearest whole number; halves round away from zero.

```cel
math.round(1.5) => 2.0
math.round(-1.5) => -2.0
```

#### `math.sign`

`math.sign(double) -> double`

`math.sign(int) -> int`

`math.sign(uint) -> uint`

-1, 0 or 1 by the sign of a number.

```cel
math.sign(-5) => -1
math.sign(0) => 0
```

#### `math.sqrt`

`math.sqrt(double) -> double`

`math.sqrt(int) -> double`

`math.sqrt(uint) -> double`

The square root, as a decimal. The root of a negative number is NaN.

```cel
math.sqrt(16) => 4.0
```

#### `math.trunc`

`math.trunc(double) -> double`

The decimal with its fraction cut off.

```cel
math.trunc(-1.7) => -1.0
```

### Sets

#### `sets.contains`

`sets.contains(list(T), list(T)) -> bool`

True when the first list holds every value of the second.

```cel
sets.contains([1, 2, 3], [1, 2]) => true
```

#### `sets.equivalent`

`sets.equivalent(list(T), list(T)) -> bool`

True when both lists hold the same values, whatever the order and repeats.

```cel
sets.equivalent([1, 2, 2], [2, 1]) => true
```

#### `sets.intersects`

`sets.intersects(list(T), list(T)) -> bool`

True when the lists share at least one value.

```cel
sets.intersects([1, 2], [2, 3]) => true
```

### Base64

#### `base64.decode`

`base64.decode(string) -> bytes`

Bytes from base64 text. Text that is not base64 is an error.

```cel
base64.decode('aGk=') == b'hi' => true
base64.decode('!!') => error: illegal
```

#### `base64.decodeUrl`

`base64.decodeUrl(string) -> bytes`

Bytes from URL-safe base64 text, with or without padding. Anything else is an error.

```cel
base64.decodeUrl('__4') == b'\xff\xfe' => true
base64.decodeUrl('a b') => error: base64.decodeUrl
```

#### `base64.encode`

`base64.encode(bytes) -> string`

Bytes as base64 text.

```cel
base64.encode(b'hi') => 'aGk='
```

#### `base64.encodeUrl`

`base64.encodeUrl(bytes) -> string`

Bytes as URL-safe base64 text (- and _ instead of + and /), without the = padding.

```cel
base64.encodeUrl(b'\xff\xfe') => '__4'
```

### JSON and paths

#### `getPath`

`value.getPath(path) or value.getPath(path, default)`

Looks up a value inside nested maps and lists by a path such as "a.b.0.c" (numbers are list positions), or by a list of steps when a key contains a dot. With a default, a path that leads nowhere gives the default; without one it is an error that says where the path stopped. A key that is present with the value null is not missing.

```cel
{'a': {'b': [10, 20]}}.getPath('a.b.1') => 20
{'a': 1}.getPath('a.x.y', 'none') => 'none'
{'a.b': 5}.getPath(['a.b']) => 5
{'a': {}}.getPath('a.b') => error: stopped at "b"
```

#### `json.encode`

`json.encode(dyn) -> string`

Writes a value as compact JSON text with the keys in sorted order, so the same value always gives the same text. The text is also valid YAML (YAML contains JSON), so this is how to write YAML safely: build the value as a map and encode it, and never splice text into YAML by hand.

```cel
json.encode({'b': [1, 'x'], 'a': null}) => '{"a":null,"b":[1,"x"]}'
json.encode(1.5) => '1.5'
json.encode('a: b') => '"a: b"'
json.encode(0.0 / 0.0) => error: json.encode
```

#### `json.parse`

`json.parse(string) -> dyn`

Reads JSON text into values: maps, lists, text, numbers, true/false and null. A number written without a point or exponent is a whole number and must fit in 64 bits (a larger one is an error, never a rounded decimal); one written with a point or exponent is a decimal number, so 1.0 stays a decimal. An object that has the same key twice is an error, because readers disagree about which one wins. Anything that is not JSON is an error, as is text longer than the limit (and never more than 512 KiB) or nested deeper than 64 levels.

```cel
json.parse('{"a": [1, 2.5, null]}') == {'a': [1, 2.5, null]} => true
json.parse('"x"') => 'x'
type(json.parse('1.0')) == double => true
type(json.parse('10')) == int => true
json.parse('{oops') => error: not valid JSON
json.parse('1 2') => error: more than one
json.parse('{"a": 1, "a": 2}') => error: written twice
json.parse('9223372036854775808') => error: 64 bits
```

### Hashing

#### `sha256`

`bytes.sha256() -> string`

`string.sha256() -> string`

The SHA-256 fingerprint of text or bytes, as 64 lower-case hexadecimal characters.

```cel
'abc'.sha256() => 'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad'
b'abc'.sha256() == 'abc'.sha256() => true
```

### Quoting for a shell

#### `shell.quote`

`shell.quote(string) -> string`

Text made safe to be one word of a command for a POSIX shell (sh, bash, dash, zsh): wrapped in single quotes, with each single quote inside written as '\''. The shell reads it back as exactly the same text, whatever it holds (spaces, $, quotes, new lines). It is for a word on its own, not for text that is already inside quotes of any kind, a here-document or a backquote, and not for PowerShell or cmd.exe, which quote differently. A word that begins with - can still be taken as an option by the program that gets it: put -- before it. Text with a zero byte in it is an error, since a shell cannot hold one. Prefer passing data as an argument or an environment value; use this only where a command line has to be built as text.

```cel
shell.quote('a b') => "'a b'"
shell.quote("it's") => "'it'\\''s'"
shell.quote('$(rm -rf /)') => "'$(rm -rf /)'"
shell.quote('') => "''"
shell.quote('a\x00b') => error: zero byte
```

### URLs

#### `url.encode`

`url.encode(string) -> string`

Text made safe to be one part of a URL, such as a query value: every character except letters, digits, - . _ ~ becomes %XX (a space is %20), so / ? & = # and the like cannot change the shape of the URL.

```cel
url.encode('a b&c=d/é') => 'a%20b%26c%3Dd%2F%C3%A9'
url.encode('') => ''
```

#### `url.encodePath`

`url.encodePath(string) -> string`

Text made safe to be a path in a URL: like url.encode, but each / stays, so the folders stay folders. A folder written . or .. is an error, since the server that reads the URL would change folder at it, and an empty folder (a // or a / at the start or the end) is kept as written, not tidied: some servers read // as /, so tidy the path with path.join first when that matters.

```cel
url.encodePath('a b/c?d') => 'a%20b/c%3Fd'
url.encodePath('a//b/') => 'a//b/'
url.encodePath('a/../b') => error: folder
```

#### `url.parse`

`url.parse(string) -> dyn`

Splits a URL into a map with scheme, host, port, path, query (a map from each name to the list of its values) and fragment, each written out the way it was sent, decoded. The URL must be absolute (have a scheme). A URL with a user name or password in it is an error, because it would be copied into logs.

```cel
url.parse('https://example.com:8443/a%20b?x=1&x=2#top').host => 'example.com'
url.parse('https://example.com:8443/a%20b?x=1&x=2#top').port => '8443'
url.parse('https://example.com/a%20b').path => '/a b'
url.parse('https://e.com/?x=1&x=2').query.x => ['1', '2']
url.parse('https://user:pw@example.com/') => error: user name or password
url.parse('/just/a/path') => error: scheme
```

### File paths

#### `path.base`

`path.base(string) -> string`

The last part of a path (the file name). A path that ends in / loses the slash first; an empty path gives ".".

```cel
path.base('a/b/c.txt') => 'c.txt'
path.base('a/b/') => 'b'
path.base('') => '.'
```

#### `path.dir`

`path.dir(string) -> string`

A path without its last part (the folder it is in), tidied. A path with no folder gives ".".

```cel
path.dir('a/b/c.txt') => 'a/b'
path.dir('c.txt') => '.'
path.dir('/c') => '/'
```

#### `path.ext`

`path.ext(string) -> string`

The ending of the file name from its last dot, dot included, or empty text if it has none.

```cel
path.ext('a/b.tar.gz') => '.gz'
path.ext('a/b') => ''
```

#### `path.inside`

`path.inside(string, string) -> bool`

True when the path is the folder or is inside it, once both are tidied (a path that is not absolute is taken as being in the folder). It works on the text only: no file is looked at, so a link in the real folders can still lead out of the folder. Use it on the result of path.join, or on a path that came from outside, before using the path.

```cel
path.inside('/work', 'a/b') => true
path.inside('/work', '/work/a') => true
path.inside('/work', '../etc') => false
path.inside('/work', '/work2/a') => false
path.inside('/work', '/work') => true
```

#### `path.join`

`path.join(list(string)) -> string`

Joins the parts of a path with /, then tidies the result: a // or a . goes. It works on the text only and never looks at any file. A part that goes up a folder (a .. anywhere in it) is an error, and so is a part after the first that starts with /, since either can take the path out of the folder it is meant to stay in (use path.dir to go up on purpose, and path.inside to check a path stays in a folder).

```cel
path.join(['a', 'b/', 'c']) => 'a/b/c'
path.join(['/a', 'b']) => '/a/b'
path.join([]) => ''
path.join(['a', '../c']) => error: goes up a folder
path.join(['a', '/etc']) => error: starts with /
```

### Versions

#### `semver.compare`

`semver.compare(string, string) -> int`

-1, 0 or 1 as the first version is lower than, equal to or higher than the second, by the semver rules: a prerelease is lower than its release, and build text is ignored.

```cel
semver.compare('1.2.10', '1.2.9') => 1
semver.compare('1.0.0-rc.1', '1.0.0') => -1
semver.compare('1.0.0+a', '1.0.0+b') => 0
semver.compare('1.0', '1.0.0') => error: not a version
```

#### `semver.parse`

`semver.parse(string) -> map(string, dyn)`

Reads a version such as "1.2.3", "v1.2.3-rc.1+build5" into a map of major, minor, patch, prerelease and build. A leading v is allowed. Anything that is not a full version is an error.

```cel
semver.parse('v1.2.3-rc.1+b5').minor => 2
semver.parse('1.2.3').prerelease => ''
semver.parse('1.2.3-rc.1').prerelease => 'rc.1'
semver.parse('1.2') => error: not a version
semver.parse('01.2.3') => error: not a version
```

#### `semver.satisfies`

`semver.satisfies(string, string) -> bool`

True when the version is inside the range. A range is comparators joined by spaces (all must hold) or by || (any set may hold): >=1.2.3 (a space may follow the operator), <2, =1.0.0, 1.2.x, *, ^1.2.3 (same major), ~1.2.3 (same minor), and 1.2.3 - 2.0.0. Numbers have no leading zero, a * or x may only end a version, a prerelease follows three numbers, build text is not allowed, and an empty range is an error: nothing is guessed. A prerelease version satisfies only a range that names a prerelease of the same x.y.z.

```cel
semver.satisfies('1.4.2', '^1.2.0') => true
semver.satisfies('2.0.0', '>=1.2.3 <2.0.0') => false
semver.satisfies('1.2.9', '~1.2.3 || >=3') => true
semver.satisfies('1.5.0-rc.1', '^1.2.0') => false
semver.satisfies('1.4.0', '>= 1.2.0 < 2.0.0') => true
semver.satisfies('1.0.0', '1.x.3') => error: not a version or a range
semver.satisfies('1.0.0', '^1.2.3-') => error: not a version or a range
semver.satisfies('1.0.0', '') => error: empty
semver.satisfies('3.1.0', '1.x') => false
semver.satisfies('1.0.0', '>>1') => error: range
```

### Glob patterns

#### `allMatch`

`list(string).allMatch(string) -> bool`

True when every text of the list matches the glob pattern, and true for an empty list.

```cel
['release/1', 'release/2'].allMatch('release/*') => true
['release/1', 'main'].allMatch('release/*') => false
[].allMatch('*') => true
```

#### `anyMatch`

`list(string).anyMatch(string) -> bool`

True when at least one text of the list matches the glob pattern (the dialect of globMatch). One pass over the list, so a long list of branch names is checked with one call, not a loop. The total of the lengths of the texts, times the length of the pattern, is limited.

```cel
['main', 'release/1.2'].anyMatch('release/*') => true
['main', 'dev'].anyMatch('release/*') => false
[].anyMatch('*') => false
```

#### `countMatch`

`list(string).countMatch(string) -> int`

How many texts of the list match the glob pattern.

```cel
['release/1', 'main', 'release/2'].countMatch('release/*') => 2
[].countMatch('*') => 0
```

#### `globMatch`

`string.globMatch(string) -> bool`

True when the whole text matches the pattern. * matches any run of characters except /, ** matches any run including /, **/ matches nothing or any folders (a run ending in /), ? matches one character other than /, [abc] and [a-z] match one of the characters (a leading ! or ^ means any other), and \ takes the next character literally. The dialect is exactly this, and nothing else: there are no {a,b} alternatives, no (a|b) groups and no ?(...), +(...) or !(...) forms, and the characters { } ( ) | in a pattern are an error rather than plain characters (write \{ to mean the character itself; to accept several patterns write one globMatch for each and join them with ||). A pattern that is not valid is an error.

```cel
'release/1.2'.globMatch('release/*') => true
'release/1/2'.globMatch('release/*') => false
'release/1/2'.globMatch('release/**') => true
'v7'.globMatch('v[0-9]') => true
'a.go'.globMatch('?.go') => true
'a*b'.globMatch('a\\*b') => true
'a'.globMatch('[a') => error: pattern
'a'.globMatch('{a,b}') => error: not supported
'a{b'.globMatch('a\\{b') => true
```

### Times and durations

#### `addMonths`

`timestamp.addMonths(int) -> timestamp`

Adds calendar months (negative to subtract), keeping the day of the month and the time; when the new month is shorter, the day becomes its last one.

```cel
timestamp('2024-01-31T10:00:00Z').addMonths(1) == timestamp('2024-02-29T10:00:00Z') => true
timestamp('2024-03-15T00:00:00Z').addMonths(-3) == timestamp('2023-12-15T00:00:00Z') => true
timestamp('9999-12-01T00:00:00Z').addMonths(1) => error: outside
```

#### `daysBetween`

`timestamp.daysBetween(timestamp) -> int`

The whole days (24 hours each) from one timestamp to another (negative when the second is earlier), cutting off the part of a day that is left.

```cel
timestamp('2024-03-01T00:00:00Z').daysBetween(timestamp('2024-03-11T23:00:00Z')) => 10
timestamp('2024-03-11T00:00:00Z').daysBetween(timestamp('2024-03-01T00:00:00Z')) => -10
```

#### `duration`

`duration(duration) -> duration`

`duration(string) -> duration`

A length of time from text such as "90s", "1h30m" or "250ms". Anything else is an error.

```cel
duration('1h30m') == duration('5400s') => true
duration('soon') => error: not a length of time
```

#### `formatTime`

`timestamp.formatTime(string) -> string`

Writes a timestamp as text in UTC using % codes: %Y year, %y two-digit year, %m month, %d day, %H hour, %M minute, %S second, %L milliseconds, %j day of year, %a and %A weekday, %b and %B month name, %p AM/PM, %I hour 1-12, %s seconds since 1970, %z and %Z the zone (always +0000 and UTC), %F date, %T time, %% a percent sign. Any other code is an error.

```cel
timestamp('2024-03-01T09:05:07Z').formatTime('%Y-%m-%d %H:%M') => '2024-03-01 09:05'
timestamp('2024-03-01T09:05:07Z').formatTime('%a %b %e') => 'Fri Mar 1'
timestamp('2024-03-01T09:05:07Z').formatTime('%F %T') => '2024-03-01 09:05:07'
timestamp(0).formatTime('%Q') => error: unknown code
```

#### `getDate`

`timestamp.getDate() -> int`

`timestamp.getDate(string) -> int`

The day of the month of a timestamp, counted from 1.

```cel
timestamp('2024-03-01T10:20:30Z').getDate() => 1
```

#### `getDayOfMonth`

`timestamp.getDayOfMonth() -> int`

`timestamp.getDayOfMonth(string) -> int`

The day of the month of a timestamp, counted from 0.

```cel
timestamp('2024-03-01T10:20:30Z').getDayOfMonth() => 0
```

#### `getDayOfWeek`

`timestamp.getDayOfWeek() -> int`

`timestamp.getDayOfWeek(string) -> int`

The day of the week of a timestamp, Sunday is 0.

```cel
timestamp('2024-03-01T10:20:30Z').getDayOfWeek() => 5
```

#### `getDayOfYear`

`timestamp.getDayOfYear() -> int`

`timestamp.getDayOfYear(string) -> int`

The day of the year of a timestamp, counted from 0.

```cel
timestamp('2024-03-01T10:20:30Z').getDayOfYear() => 60
```

#### `getFullYear`

`timestamp.getFullYear() -> int`

`timestamp.getFullYear(string) -> int`

The year of a timestamp (UTC, or in the time zone named in the argument).

```cel
timestamp('2024-03-01T10:20:30Z').getFullYear() => 2024
```

#### `getHours`

`duration.getHours() -> int`

`timestamp.getHours() -> int`

`timestamp.getHours(string) -> int`

The hour of a timestamp (0 to 23), or the whole hours of a duration.

```cel
timestamp('2024-03-01T10:20:30Z').getHours() => 10
duration('150m').getHours() => 2
```

#### `getMilliseconds`

`duration.getMilliseconds() -> int`

`timestamp.getMilliseconds() -> int`

`timestamp.getMilliseconds(string) -> int`

The milliseconds part of a timestamp, or the whole milliseconds of a duration.

```cel
timestamp('2024-03-01T10:20:30.250Z').getMilliseconds() => 250
duration('1500ms').getMilliseconds() => 1500
```

#### `getMinutes`

`duration.getMinutes() -> int`

`timestamp.getMinutes() -> int`

`timestamp.getMinutes(string) -> int`

The minute of a timestamp (0 to 59), or the whole minutes of a duration.

```cel
timestamp('2024-03-01T10:20:30Z').getMinutes() => 20
duration('150m').getMinutes() => 150
```

#### `getMonth`

`timestamp.getMonth() -> int`

`timestamp.getMonth(string) -> int`

The month of a timestamp, counted from 0 (January is 0).

```cel
timestamp('2024-03-01T10:20:30Z').getMonth() => 2
```

#### `getSeconds`

`duration.getSeconds() -> int`

`timestamp.getSeconds() -> int`

`timestamp.getSeconds(string) -> int`

The second of a timestamp (0 to 59), or the whole seconds of a duration.

```cel
timestamp('2024-03-01T10:20:30Z').getSeconds() => 30
duration('2m').getSeconds() => 120
```

#### `hoursBetween`

`timestamp.hoursBetween(timestamp) -> int`

The whole hours from one timestamp to another (negative when the second is earlier), cutting off the part of an hour that is left.

```cel
timestamp('2024-03-01T00:00:00Z').hoursBetween(timestamp('2024-03-02T06:30:00Z')) => 30
timestamp('2024-03-02T00:00:00Z').hoursBetween(timestamp('2024-03-01T22:30:00Z')) => -1
```

#### `parseTime`

`string.parseTime(string) -> timestamp`

Reads text written in a layout into a timestamp in UTC. The layout uses the codes of formatTime that can be read back: %Y (4 digits), %m, %d, %H, %M, %S (2 digits each), %L (3 digits, milliseconds), %b and %B (English month name), %z (Z, +hh:mm or +hhmm), %F, %T and %%. The year, month and day are required; the time of day defaults to midnight. Every character must match, the whole text must be used, and a day that does not exist (30 February) is an error.

```cel
'2024-03-01 09:05'.parseTime('%Y-%m-%d %H:%M') == timestamp('2024-03-01T09:05:00Z') => true
'01 Mar 2024'.parseTime('%d %b %Y') == timestamp('2024-03-01T00:00:00Z') => true
'2024-03-01T09:05:00+02:00'.parseTime('%FT%T%z') == timestamp('2024-03-01T07:05:00Z') => true
'2024-02-30'.parseTime('%F') => error: no 30th
'2024-03-01 x'.parseTime('%F') => error: more after
'2024/03/01'.parseTime('%F') => error: does not match
```

#### `timestamp`

`timestamp(int) -> timestamp`

`timestamp(string) -> timestamp`

`timestamp(timestamp) -> timestamp`

A moment from RFC 3339 text such as "2024-03-01T10:00:00Z", or from seconds since 1970. Any other text is an error.

```cel
timestamp('2024-03-01T10:00:00Z').getFullYear() => 2024
timestamp(0) == timestamp('1970-01-01T00:00:00Z') => true
timestamp('2024-03-01') => error: not a time
```

#### `truncate`

`timestamp.truncate(duration) -> timestamp`

Rounds a timestamp down to a whole multiple of a duration, counted from midnight UTC on 1 January of year 1 (so 1h, 24h and 1m give the hour, day and minute starts). The duration must be above zero.

```cel
timestamp('2024-03-01T09:05:07Z').truncate(duration('1h')) == timestamp('2024-03-01T09:00:00Z') => true
timestamp('2024-03-01T09:05:07Z').truncate(duration('24h')) == timestamp('2024-03-01T00:00:00Z') => true
timestamp(0).truncate(duration('0s')) => error: above zero
```

### Optional values

#### `hasValue`

`optional(V).hasValue() -> bool`

`optional(V).hasValue(V) -> bool`

True when the optional value holds something.

```cel
optional.of(1).hasValue() => true
```

#### `optFlatMap`

`optional.optFlatMap(x, calculation)`

Like optMap, for a calculation that itself gives an optional value.

```cel
optional.of({'a': 1}).optFlatMap(m, m.?a).value() => 1
```

#### `optMap`

`optional.optMap(x, calculation)`

Applies a calculation to what an optional value holds; an empty one stays empty.

```cel
optional.of(2).optMap(x, x * 10).value() => 20
```

#### `optional.none`

`optional.none() -> optional(V)`

An optional value that holds nothing.

```cel
optional.none().hasValue() => false
```

#### `optional.of`

`optional.of(V) -> optional(V)`

An optional value that holds the value.

```cel
optional.of(1).value() => 1
```

#### `optional.ofNonZeroValue`

`optional.ofNonZeroValue(V) -> optional(V)`

Holds the value unless it is empty, zero or false.

```cel
optional.ofNonZeroValue('').hasValue() => false
optional.ofNonZeroValue('a').value() => 'a'
```

#### `optional.unwrap`

`optional.unwrap(list(optional(V))) -> list(V)`

The values held in a list of optional values, leaving out the empty ones.

```cel
optional.unwrap([optional.of(1), optional.none()]) => [1]
```

#### `or`

`optional(V).or(optional(V)) -> optional(V)`

This optional value if it holds something, otherwise the other one.

```cel
optional.none().or(optional.of(2)).value() => 2
```

#### `orValue`

`optional(V).orValue(V) -> V`

What the optional value holds, or the default when it holds nothing.

```cel
optional.none().orValue(5) => 5
{'a': 1}.?b.orValue(0) => 0
```

#### `unwrapOpt`

`list(optional(V)).unwrapOpt() -> list(V)`

The same as optional.unwrap, written on the list.

```cel
[optional.of(1), optional.none()].unwrapOpt() => [1]
```

#### `value`

`optional(V).value() -> V`

What the optional value holds. An empty optional value is an error.

```cel
optional.of(1).value() => 1
optional.none().value() => error: optional
```

### Loops and names

#### `all`

`list.all(item, condition)  map.all(key, condition)  all(i, v, condition)`

True when the condition holds for every item of a list (or key of a map). With two names: index and item, or key and value.

```cel
[1, 2, 3].all(n, n > 0) => true
{'a': 1}.all(k, v, v > 0) => true
```

#### `cel.bind`

`cel.bind(name, value, expression)`

Names a calculated value so it can be used more than once.

```cel
cel.bind(n, 3 * 4, n + n) => 24
```

#### `exists`

`list.exists(item, condition)`

True when the condition holds for at least one item.

```cel
[1, 2, 3].exists(n, n > 2) => true
[5, 6].exists(i, v, i == 1 && v == 6) => true
```

#### `existsOne`

`x.existsOne(i, v, condition)`

The same as exists_one, written with two names (index and item, or key and value).

```cel
[1, 2, 3].existsOne(i, v, v > 2) => true
```

#### `exists_one`

`list.exists_one(item, condition)`

True when the condition holds for exactly one item.

```cel
[1, 2, 3].exists_one(n, n > 2) => true
```

#### `filter`

`list.filter(item, condition)`

The items for which the condition holds.

```cel
[1, 2, 3, 4].filter(n, n % 2 == 0) => [2, 4]
```

#### `fold`

`list.fold(total, start, item, next)`

Carries a value along a list or map: the name given first holds the value so far, starting at the second argument; for each item (named by the third argument) the last argument gives the next value; the answer is the value at the end. It visits each item once, in order (a map in key order), so its cost is bounded by the size of the list and the limits apply to the value it builds.

```cel
[1, 2, 3].fold(total, 0, n, total + n) => 6
['a', 'b'].fold(s, '', x, s + x) => 'ab'
[3, 1, 2].fold(best, 0, n, n > best ? n : best) => 3
```

#### `map`

`list.map(item, calculation)  list.map(item, condition, calculation)`

A list of what a calculation gives for each item; a second form keeps only the items that pass a condition.

```cel
[1, 2, 3].map(n, n * n) => [1, 4, 9]
[1, 2, 3, 4].map(n, n % 2 == 0, n * 10) => [20, 40]
```

#### `transformList`

`x.transformList(i, v, calculation)`

Like map, with two names (index and item, or key and value), and an optional condition before the calculation.

```cel
['a', 'b'].transformList(i, v, v + string(i)) => ['a0', 'b1']
{'a': 1, 'b': 2}.transformList(k, v, v > 1, k) => ['b']
```

#### `transformMap`

`x.transformMap(k, v, calculation)`

A map with the same keys and a calculated value for each.

```cel
{'a': 1, 'b': 2}.transformMap(k, v, v * 10) => {'a': 10, 'b': 20}
```

#### `transformMapEntry`

`x.transformMapEntry(k, v, {newKey: newValue})`

A map built from one single-entry map per item, for changing keys as well as values.

```cel
{'a': 1}.transformMapEntry(k, v, {k + '!': v + 1}) => {'a!': 2}
```
<!-- reference:end -->

:::
