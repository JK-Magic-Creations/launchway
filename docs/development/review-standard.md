---
title: The review standard
level: how-to
status: exists
question: "What must a change meet before it is merged?"
---

# The review standard

**Up:** [Build and check](build-and-check.md) · [Quality gates](gates/index.md) · [Rules](rules.md)

A change is done when the gates pass and someone other than its author has read the diff. Two rules shape the review.

## A test must fail without its fix

For every fix, show the test failing before the change and passing after it. A test that cannot fail proves nothing, and the rule `test-assertion` in [Rules](rules.md) refuses a test with no assertion that can be reached.

## Review is adversarial

A review looks for what breaks the change: a second way to do the same thing, a path around a rule, a test that passes by not running, a rule loosened for one file. A finding is fixed, not recorded in a list. Nothing is suppressed.

## What a reviewer looks for

- One way to do each thing. A second way to wait, tell the time, run a process, read configuration, make an HTTP request or start background work is refused.
- A protected path changed. It needs the [owner](../glossary.md#owner)'s approval.
- Every new gate has a test that makes it refuse.
- Layers hold: the kernel never imports a module, a module never imports another module, nothing imports a command.
