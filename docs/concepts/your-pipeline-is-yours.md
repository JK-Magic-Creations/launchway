---
title: "Your pipeline is yours"
level: concepts
status: next
question: "What does the platform control in a pipeline, and what does it leave to the Organization?"
---

# Your pipeline is yours

**Question.** What does the platform control in a pipeline, and what does it leave to the Organization?

The pipeline parts are not built. This page states the intent as requirements; the mechanisms are not chosen.

**Up:** [Product model](product-model.md)  
**Down:** [Protected pipeline definitions](protected-pipeline-definitions.md) · [Stations](next/stations.md)

The platform runs what an Organization defines, in the environment the Organization sets up. It does not require a build tool, a script layout or a set of rules. Each Organization defines its own pipeline and environment.

## What the platform offers

| Offer | Meaning |
|---|---|
| Defaults | A starting pipeline and settings for a new Project. |
| Suggestions | Advice on what a Project could add, which the Organization may ignore. |
| Setup profiles | Named sets of defaults, from permissive to strict. An Organization picks one and may override any part of it. |

Every offer can be overridden. A default is never a requirement, and a suggestion never blocks a pipeline.

## What the platform guarantees

The guarantees are about the platform's own behavior and not about anyone's build tooling.

| Guarantee | Meaning |
|---|---|
| Isolation between Organizations | One Organization's data, work and secrets are not visible to another. See [Organizations and isolation](tenancy.md). |
| Records of what happened | What ran, what changed and who approved it are recorded. See [Records](next/records.md). |
| Secret values resolved on the customer's side | A secret's value is resolved where the customer runs the work and does not travel back to the platform. See [Stations](next/stations.md). |

## What is decided and what is not

Decided: the principle and the guarantees above.

Undecided: the content of each setup profile, the form of a pipeline definition and how a suggestion is shown.

## What it is not

It is not a promise that every pipeline is safe. An Organization that chooses a permissive setup gets a permissive pipeline. An Organization that wants the files of its pipeline to be checked by the target branch can turn on [protected pipeline definitions](protected-pipeline-definitions.md).
