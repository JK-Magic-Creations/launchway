# 9. How we build

<Status s="built" />

<p class="reading-time">About 3 minutes</p>

The previous pages describe what is built. This page describes **how** it is built, because that is why you can trust it.

## The idea

A good bakery does not make one giant cake and hope. It makes small batches. Each is tasted. A second baker tries to find a fault. Only then is it put in the shop window.

Launchway is built the same way.

```mermaid
%% alt: A loop. A small piece of work is written. A test is written that fails without the fix. The gates inspect it. Another person tries to break it. If anything is found, it goes back to be fixed. If not, it is merged.
flowchart LR
  A["A small piece<br/>of work"] --> B["A test that fails<br/>without the fix"]
  B --> C["The gates<br/>inspect it"]
  C --> D["A second reviewer<br/>tries to break it"]
  D -->|"a fault found"| A
  D -->|"nothing found"| E["Added to the official<br/>copy"]
```

## Small pieces

Each change does one thing, and says in plain words what changed and why. Small pieces are easy to read, and easy to take out if they turn out wrong.

## Tests that must fail

When something is fixed, a test is written that **fails without the fix** and passes with it. If it passed anyway, it would prove nothing. A gate also refuses a test that cannot fail.

## Review by someone who tries to break it

Someone other than the author reads every change. Their job is to attack it. Is there a second way to do the same thing? Is there a path around a rule? Does a test pass by not running? Any fault found is fixed. It is not written on a list to fix later.

## Nothing merged that the gates refuse

The [gates and the judge](gates-and-the-judge.md) decide, not people in a hurry. There is no list of known problems that are allowed to stay. A change that the gates refuse waits until it is fixed.

## Honest status

Because the work is done in small, reviewed pieces, the badges on this site can be exact. A part is **Built** only when it is merged and passing every gate.

## For engineers

- [Build and check](../development/index.md)
- [The review standard](../development/review-standard.md)
- [Commit conventions](../development/commits.md)
- [How to contribute](../contributing/index.md)

::: tip Words we use
- **Merge**: adding a finished change to the main version.
- **Gate**: an automatic check that every change must pass.
- **Review**: someone else reading a change to look for faults.
- **Main version**: the official, accepted copy of the code. Changes are added to it only when they are finished.
:::

Back to [the start](index.md), or see the [glossary](../glossary.md).
