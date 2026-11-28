# Expressions

Wherever Launchway works something out from an event, it uses an expression. There are exactly two expression
languages, and each field takes one of them. The schema of the field decides which, never the person who writes it.

| Language | Used where the expression | Fields today |
|---|---|---|
| [CEL](https://cel.dev) | **decides** (the answer is yes or no) | the filter of an event source, the filter of a result trigger |
| [expr](https://expr-lang.org) | **produces a value** | the mapping of an input, the dedupe key |

Why two: a decision should be checked before it runs and always come out as true or false, and CEL is built for that.
A value is often text put together from pieces of a body, and expr reads more like writing that out. Both are
embedded in Launchway, run nowhere else, and have no way to change anything.

If you put the wrong language in a field, it is refused when you save, and the message says which language the
field takes and why: `the filter takes CEL, because it decides yes or no`.

## What an expression can see

Both languages see the same names, with the same values.

| Where | Names |
|---|---|
| an [event source](../guide/event-sources.md) | `body` (the JSON), `headers` (the call's headers, without any that carry a credential), `source` (its name) |
| a [result trigger](../guide/result-triggers.md) | `run` (the finished Flight (run)), `outputs` (what its steps shared, if the Repository allows it), `launch` (the launch, for a trigger on a launch) |
| a [run form](../guide/run-forms.md) (an input's `when`, `default_expr` and `options_from` parameters) | `inputs` (each declared input by name, `null` while unanswered; write a name with a hyphen as `inputs["my-input"]`), `me` (`me.user` and `me.groups`, `null` when nobody is asking), `run` (`run.event`) |

A name that has nothing to give is `null`. A field that is missing is `null` too, never an error, so a filter on a
field that some senders leave out simply does not match.

## Helpers, the same in both

The same helper functions exist in both languages, under the same names.

| Helper | Gives |
|---|---|
| `at(value, "release.assets.0.name")` | the value at a path, or `null` where the path ends (a field of something that is not there is not there). A name with a dot or a bracket in it, or a position in a list, is written as a list: `at(value, ["a.b", "items", 0])`, which is what the converter writes for `items[0]` |
| `eq(a, b)`, `lt`, `le`, `gt`, `ge` | comparison as events have always compared: numbers as numbers (also a number written as text), anything else as text, `null` only equal to `null` |
| `oneOf(x, list)` | `x` is one of the list |
| `includes(a, b)` | text contains text, or a list holds a value |
| `begins(a, b)`, `ends(a, b)` | text starts or ends with text |
| `glob(a, "release/*")` | the same patterns as branches |
| `lower`, `upper`, `trim`, `len`, `text` | what they say; `text(x)` is the text a value becomes as an input |
| `default(x, y)` | `y` when `x` is `null` or empty |
| `join(list, ",")` | the list as one text |
| `yesno(x)` | `x`, which must be true or false |

CEL's own forms work as well (`body.release.tag.startsWith("v1.")`, `has(body.release)`, `body.?release.?tag`), and so
do expr's (`body?.release?.tag ?? "none"`, `upper(body.env) + "-" + body.n`). They are strict about missing
fields in the ways those languages are: `body.release.tag` fails when `release` is missing, in both. When a field
may be missing, use `at` (or CEL's `body.?release.?tag`, or expr's `body?.release?.tag`).

For a body that is not an object (a JSON list, for instance), use `at(body, "0")`: expr checks `body.name` as a
field lookup in an object.

## The same task, in each

*Start for a release whose tag begins with `v1.` and that is not a draft; give the run the version, and use the
version and the environment as the dedupe key.*

The filter decides, so it is CEL:

```
begins(at(body, "release.tag"), "v1.") && at(body, "release.draft") == false
```

The mapping and the dedupe key produce values, so they are expr:

```
version:      at(body, "release.tag")
dedupe key:   at(body, "release.tag") + "@" + default(at(body, "env"), "dev")
```

## Limits

An expression is evaluated with no side effects and no input or output.

| Limit | Value |
|---|---|
| the text of an expression | 1000 characters (300 in a form field: an input's `when`, `default_expr` and an option source's `expr` values), nested at most 24 deep (an expr program of at most 400 parts) |
| the work of a CEL evaluation | a cost of 20000, about one for each step; the helpers cost more on long text |
| the memory of an expr evaluation | 100000 values |
| the time of one evaluation | 500 milliseconds; every helper checks the clock |
| the work inside helpers | 8 MiB of values looked at by all the helper calls of one evaluation together: each call is charged for the size of what it is given, so calling a helper again and again on a large body stops |
| a text a helper makes | 64 KiB (`lower`, `upper`, `trim`, `text`, `join`) |
| loops in expr | a loop (`all`, `map`, `filter`, `count`...) may not contain another loop |
| the answer of an expr expression | 1 MiB, checked before it becomes text |
| patterns | `matches` takes a pattern written in the expression, of at most 1 KiB, in both languages; a pattern taken from the body is refused when the expression is saved |
| expensive evaluations at once | an ordinary expression takes no place and waits for nothing. One that has looked at more than 256 KiB of values or run for more than 5 ms takes a place: a few for each processor of the server, and at most 2 for each customer (each Repository, until Organizations own them), so that one customer cannot take every place; if none is free within the time limit it fails as busy |
| the body of an event | the source's limit: 64 KiB by default, at most 1 MiB |

expr's builtin functions are limited to those that are deterministic and bounded: the clock (`now`, `date`, `duration`,
`timezone`) is off, so a dedupe key is the same on every server at every moment, and so are `toJSON`, `fromJSON`,
`toBase64`, `fromBase64` and `repeat`, and so are `keys` and `values` (their order is not fixed, so a key made from them would differ) and `uniq` (it compares every pair). expr's own operators (`matches`, `in`, `==`, `+`) and builtins are charged for the size of what they work on like the helpers, and each turn of a loop looks at the clock. The names `ctx` and `$env` belong to the evaluation and may not be used.

An evaluation that goes over a limit stops with an error that says so, and the event's decision records it. Each
expression is compiled once and kept (the last 2048 are kept), so a server with many pipelines compiles each text a
single time.

## The old syntax

Before this, filters, mappings and dedupe keys were written in a small language of Launchway's own. It is gone.
Definitions saved in it are converted automatically, once, when the server starts after the upgrade:

- the filter becomes CEL, and the mapping and dedupe key become expr, using the helpers above so that each gives the
  same answer on the same event (a test checks every form of the old language on recorded events);
- the old text is kept with the definition (the `expr_original` column of the event source or trigger);
- a fingerprint of the converted text is written with it. A server of an older version that edits the definition
  does not write the fingerprint, so the edit is seen as old text, refused with an error, and converted again when a
  newer server next converts (at start and every few minutes); it is never read as the wrong language, and until
  then its events record that it is waiting to be converted;
- a definition that cannot be converted keeps its old text. It is named in the server log, shows `legacy_expressions`
  in the API, and records an error for each event until it is saved again with expressions in the new languages.

To go back to an older version, put the old text back from `expr_original` first.

The conversion keeps the old meaning in the error cases too: a filter such as `body.draft || body.action == "opened"`
fails, as it did, when `draft` is missing, because the converter writes `a || b` as `(a ? true : b)` unless both sides
are comparisons that cannot fail. A hand-written dotted path differs from the old syntax in one place: the old language read a position such as `items[0]` on
an object as a missing field, and `at(body, "items.0")` reads it as the field named `0`. The converter writes the list
form for a position, so converted text keeps the old meaning exactly.
