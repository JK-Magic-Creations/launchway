# 3. Gates and the judge

<Status s="built" />

<p class="reading-time">About 4 minutes</p>

## The idea

A new building must pass inspections before anyone may live in it. An inspector checks the wiring, the fire exits and the foundations. If one check fails, nobody moves in.

Launchway treats its program the same way. Every change to the code must pass a list of automatic checks. Each check is called a **gate**. A gate that fails stops the change. There are no exceptions, no "we will fix it later" list, and no switch that turns a gate off.

There is a second rule, and it is the clever one. The builder must not be able to edit the inspection rulebook. A **judge** makes sure of that. The judge always uses the rulebook as it was *before* the change, never the builder's new version.

```mermaid
%% alt: A change goes to the judge. The judge copies the rulebook and tools exactly as the main version has them, and the rest from the change. It runs all the gates in a clean room. It then checks that the rulebook was not touched. If the rulebook was changed, the owner must approve by hand.
flowchart LR
  A["A change"] --> J{"The judge"}
  R["The rulebook,<br/>exactly as it stands<br/>on the main version"] --> J
  J --> G["All the gates<br/>run in a clean room"]
  G --> P["Pass"]
  G --> F["Fail: stopped"]
  P --> Q{"Did the change<br/>touch the rulebook?"}
  Q -->|"no"| OK["Accepted"]
  Q -->|"yes"| O["The owner must<br/>approve by hand"]
```

## Why it matters

Suppose a company's rule is "every change must pass the security scan". A busy engineer is late and the scan keeps failing. The easy way out is to edit the rule, so the scan is skipped. The change goes live with a security hole, and nobody notices for a year.

Without a judge, the rules only protect against honest mistakes. With one, they also protect against shortcuts taken in a hurry.

## How it works

**The gates.** There are about a dozen. Some examples, in plain words:

- **Tidiness.** The code is laid out the same way everywhere, so people can read it.
- **Known weaknesses.** The code and the parts it borrows are checked against lists of known security problems.
- **Secrets.** Nobody has left a password in the code's history.
- **Licenses.** Every borrowed part comes with a license we are allowed to use.
- **Tests.** Many small experiments run, and enough of the code must be covered by them.
- **Architecture.** Rules about which part may talk to which. For instance, only one place may start background work, and only one place may ask what time it is.

**One way to do each thing.** Some jobs are risky when done in many different ways, such as waiting, telling the time, or starting another program. Each is allowed in **one** carefully written place. Everywhere else, a gate refuses it.

**The judge.** The judge builds a scratch copy of the project. The rulebook, the tools and the gate scripts come from the main version. Everything else comes from the change. It then runs all the gates in a clean, closed-off setting. Afterwards it checks again that nothing protected was altered. It ends with a result:

| Result | Meaning |
|---|---|
| 0 | Passed, and the rulebook was not touched. |
| 1 | Failed, or something could not be trusted. |
| 3 | Passed, but the rulebook was touched. The owner must approve. |
| 4 | Failed under the main rules, but the change's own rules pass. Only the owner can accept this. |

## How we know it works

Every gate has a **test of its own**. The test feeds the gate a deliberately bad example and checks that the gate refuses it. A gate that cannot say no is not accepted.

The judge itself is tested from start to finish on a fresh copy of the project. A harmless change must pass with result 0. A change to the rulebook must give result 3.

## For engineers

- [The gates and the judge](../gates.md) lists every gate and what it refuses.
- [Make targets](../reference/make-targets.md) lists the commands.
- [Repository layout](../reference/repository-layout.md) shows which paths are protected.
- [Review standard](../development/review-standard.md) says how changes are judged by people.

::: tip Words we use
- **Gate**: one automatic check that a change must pass.
- **Judge**: the program that runs the gates using the main version's rulebook.
- **Rulebook**: the file that lists the rules and which paths are protected.
- **Protected path**: a file that cannot change without the owner's approval.
- **Test**: a small experiment that checks that a piece of code does what it should.
- **Secret**: a password or key that must stay private.
- **License**: the legal permission to use a piece of software.
:::

Next: [4. The data layer](the-data-layer.md).
