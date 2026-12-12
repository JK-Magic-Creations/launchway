# 6. The expression language

<Status s="review" />

<p class="reading-time">About 4 minutes</p>

## The idea

Sometimes a customer needs to say something like: "run this step only when the change is on a release branch (a separate line of work, explained on page 8)," or "stop unless the score is above 80." These are small rules. We call each one an **expression**.

An expression is like a sum on a calculator. A calculator is safe because its keypad only has a few keys. You cannot make it send an email, read your files or run for ever. Launchway's expression language is a calculator that only has safe keys. It also has a **meter**. Each sum is priced before it is run. A sum that costs too much is refused.

```mermaid
%% alt: When a rule is saved, it is checked: is it well formed, does it give the right kind of answer, and is it cheap enough, as measured by a meter. Problems are shown in plain words. A rule that passes is saved. Later, when it runs with real values, it gives an answer or a clear error.
flowchart LR
  T["A rule written<br/>by a person"] --> C{"Checked<br/>when saved"}
  C -->|"a problem"| P["Told in plain words:<br/>where, what, and<br/>often what to try"]
  C -->|"passes:<br/>well formed,<br/>right kind of answer,<br/>within the meter"| S["Saved"]
  S --> R["Later: run<br/>with real values"]
  R --> A["An answer"]
  R --> E["Or a clear error"]
```

## Why it matters

Imagine letting customers type rules into a system without limits. One customer writes a rule that never finishes. It uses all the computer's attention. Every other customer slows down or stops. Or a rule sneaks a peek at private files. Or a rule gives a different answer each time, and nobody can work out why.

Another common problem: a typo in a rule is only found at two in the morning, when the rule first runs and breaks a release. Checking rules when they are saved moves the discovery to the moment the person is still looking at them.

## How it works

**One language.** Launchway uses a single expression language, called CEL (the Common Expression Language). Other rule or template languages are not allowed, and a gate refuses them. One language means one thing to learn, one set of safety limits, and one place to look when something goes wrong.

**Two phases.**

1. **When saved.** The rule is checked. Is it written correctly? Does it give the right kind of answer, such as yes or no? Is it cheap enough? Mistakes are shown with the place, a message in plain words, and often a suggestion, such as "did you mean *branch*?"
2. **When run.** The rule runs with real values. A few things can still go wrong, such as a missing value. These give clear errors that say what to do.

**Safe by design.** A rule cannot read files, use the network, or ask what time it is. It has no loops that run for ever. The same values always give the same answer. Where a rule needs the time, the time is handed to it.

**The meter.** Limits apply to how much text, how many steps, and how much of the computer's working space (its memory) a rule may use. An operation that builds something big is charged for what it builds.

**A closed list of tools.** A rule can only use the functions on a fixed list, such as "starts with", "contains", "length of" and "compare version numbers". The list is written in the reference.

## How we know it works

- **Every example in the documentation is run by a test.** If the page says a rule gives an answer, a test proves it.
- **Hostile inputs.** Tests feed rules designed to waste time or memory, with rules inside rules inside rules, huge lists and tricky text patterns. Each must stop within its limit.
- **Random inputs.** A tool called a fuzzer makes a great many strange rules and checks that nothing crashes.
- **Measured cost.** Tests compare the memory rules really use with what the meter charged.

## For engineers

- [The expression language reference](../reference/expressions.md) lists every function with an example. It is generated from the code, so it cannot drift.
- [The gates](../gates.md) explains how the single-language rule is enforced.

::: tip Words we use
- **Expression**: a short rule that works out one value from other values.
- **CEL**: the Common Expression Language, the one language used for expressions.
- **Meter**: the price and limit placed on how much work a rule may do.
- **Function**: a named tool inside the language, such as "starts with".
- **Fuzzer**: a tool that makes thousands of odd inputs to look for crashes.
- **Branch**: a separate line of work in a project's history. See [page 8](code-hosting-screens.md).
:::

Next: [7. The job queue](the-job-queue.md).
