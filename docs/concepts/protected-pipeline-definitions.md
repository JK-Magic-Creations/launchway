---
title: "Protected pipeline definitions"
level: concepts
status: next
question: "How will a change be checked by the definitions of its target branch and not by its own edited copy?"
---

# Protected pipeline definitions

**Question.** How will a change be checked by the definitions of its target branch and not by its own edited copy?

Nothing on this page is built. It states requirements; the mechanism, the format and the settings are not chosen.

**Up:** [Product model](product-model.md) · [Your pipeline is yours](your-pipeline-is-yours.md)  
**Down:** [Stations](next/stations.md)

A **protected pipeline definition** is a pipeline or policy file that an Organization has marked as protected. A change that touches a protected file is checked by the definitions on its target branch, not by the edited copy it carries, and it needs a [Clearance](../glossary.md#clearance) before it proceeds.

## What it is for

A change can edit the very definitions that check it. If the edited copy decides the outcome, a change can loosen the checks that judge it, and the result says nothing about the change. Reading the definitions from the target branch keeps the checks as the Organization last accepted them, and the Clearance puts a person's decision on any edit to them.

## Requirements

| Requirement | Meaning |
|---|---|
| An Organization marks the files. | Which pipeline and policy files are protected is the Organization's choice. |
| The target branch decides the checks. | A change that touches a protected file is checked by the definitions on its target branch, not by its own copy. |
| An edit needs a Clearance. | A change to a protected file does not proceed until it has a Clearance. |
| It is a policy, never imposed. | The Organization turns it on; a [setup profile](your-pipeline-is-yours.md#what-the-platform-offers) may turn it on. |
| It is recorded. | The check, the Clearance and the outcome are part of the [records](next/records.md) of the action. |

## What is decided and what is not

Decided: the requirements above.

Undecided: how a file is marked, where the policy is stored, how a change is evaluated against the target branch, who may give a Clearance and what a rejected change shows its author.

## What it is not

It is not a requirement on how anyone builds or tests. The platform protects the files an Organization names and does not read, rewrite or judge what is inside them. An Organization that does not turn the policy on keeps its pipeline exactly as it defines it.

The same idea is applied to this project's own code, with its own tooling: see [the judge](../development/gates/judge.md).
