---
title: "Feature toggles: evaluation"
level: architecture
status: in-development
question: "How does a toggle decide which value an application gets, and how do the server and every SDK agree?"
---

# Feature toggles: evaluation

**Question.** How does a toggle decide which value an application gets, and how do the server and every SDK agree?

**Up:** [Architecture](../index.md)

## Problem and scope

An application asks for a toggle by key and says who is asking. The answer must be the same on the server and in every SDK, must be quick enough for a hot path, and must never fail the application: a malformed definition gives a safe value, not an error that reaches a user. The scope is the evaluation package `modules/toggles/eval`: the model, the evaluator and the checks on a definition. It has no database and serves no requests. Where toggles are stored, changed and delivered is the toggles module.

## The model

A toggle has a **type** (boolean, string, number or JSON) and a **kind** that says what it is for: release, kill, experiment, operational or permission. A kill switch has a safe value, and turning it to that value is never held for approval.

In each environment a toggle has a **state**: on or off, the value served while off, prerequisites, rules in order, and the value served when no rule matches (the fallthrough). A rule has clauses that must all match, and serves one value or a percentage rollout.

A **clause** tests one attribute of the context with an operator: equals, in, prefix, suffix, contains, exists, in a segment, version comparison by semantic versioning (equal, less, greater, with or without equal), or number comparison. A clause can be negated. There is no regular-expression operator, so no definition can cost more than its size. A **segment** is a named set of included keys, excluded keys and rules, shared by many toggles.

## Evaluation order

1. The toggle is not in the ruleset: reason `not_found`, and the caller's own default applies.
2. The toggle is off: the off value, reason `off`.
3. Each prerequisite is evaluated for the same context. If one does not serve its required value: the off value, reason `prerequisite_failed`.
4. The first rule whose clauses all match decides: reason `rule_match`, with the rule's id.
5. Otherwise the fallthrough decides: reason `fallthrough`.

A rollout that cannot find its bucketing attribute serves the off value with reason `missing_bucket_key`. A ruleset that is malformed or past a bound serves the off value with reason `error`. A bound passed while a rule is read ends the evaluation with that error even when the clause was negated: a size that cannot be read is never taken for a match. A prerequisite that several toggles name is evaluated once for the call. `Explain` returns the same answer with the reasoning: the bucket, the share that held it, the prerequisite that failed, and why an error happened.

## Kill switches

A toggle of kind `kill` names its **safe value**, the one that stops the risky thing, and its off value must be that value; `CheckFlag` refuses a kill switch with no safe value or with another off value. Every way an evaluation can go wrong (an error, a failed prerequisite, a missing bucketing attribute, a ruleset past a bound) serves the off value, so on any evaluation error a kill switch serves its safe value and the risky thing stays stopped. The one exception is a toggle that is not in the ruleset at all, where the caller's own default applies; an application gives a kill switch its safe value as that default.

## Percentage rollouts

A rollout has shares, each a value and a weight in hundredths of a percent, adding up to 10,000. The bucket of a context is fixed by one hash that every SDK repeats:

1. Take the UTF-8 text of the toggle's salt, a dot, and the bucketing attribute as text (by default the context's `key`).
2. Hash it with SHA-256.
3. Read the first four bytes as an unsigned 32-bit number, big-endian.
4. The bucket is that number modulo 10,000.

Shares are laid end to end in the order written, so the first share holds buckets from 0 up to its weight. A person stays in one bucket, so raising a share from 5% to 25% keeps everyone who was already in. Changing the salt reshuffles everyone. A boolean is hashed as `true` or `false`.

## Text that every implementation agrees on

Strings are compared, searched and hashed as raw UTF-8 bytes with no Unicode normalization, so the precomposed and the decomposed form of the same letter are two different keys and fall in two different buckets. A number is turned into text in one form, the one JavaScript's `String(number)` gives: the shortest digits that read back as the same number; written without an exponent from 1e-6 up to but not including 1e21, as `1234567.5`, `1000000000000000`, `0.00001` and `0.1`; as `1e-7`, `1.5e-7` or `1e+21` outside that, with no padding of the exponent; and zero, whatever its sign, as `0`. A number that is not finite has no text and cannot name a bucket. An SDK that writes numbers any other way puts people in other buckets, which the vectors catch.

A version is `major.minor.patch`, each a whole number with no leading zero and exactly three of them, with an optional leading `v`, an optional pre-release after a dash (parts split by dots, none empty, numbers before words and compared as numbers) and build metadata after a plus sign that is ignored. Text over 128 bytes is not read as a version, and a clause that meets one is an error.

## Agreement between the server and the SDKs

The file `sdk/vectors/evaluation.json` holds a ruleset, a context and the expected answer for each case, and the expected bucket for a set of salts and values. The evaluator and every SDK run it unchanged, and an SDK that disagrees fails its own build.

## Safety and bounds

| Property | How it holds | Test |
|---|---|---|
| Evaluation never panics and always answers with a known reason. | It reads stored data only through checked type switches and bounds every loop. | `FuzzEvaluate` |
| An attribute of a type that cannot be compared never matches, negated or not. | A clause on such an attribute is false before negation applies. | `TestAnUnknownAttributeTypeNeverMatches` |
| An evaluation costs a bounded amount. | At most 100 rules, 20 clauses per rule, 200 values per clause, 20 shares, 10 prerequisites, 5,000 segment keys, a list attribute of 1,000 elements, prerequisite depth of 10 and 64 distinct prerequisite evaluations in one call. A segment names no other segment. Past a bound the answer is the off value with reason `error`. | `TestEvaluationBoundsOnUncheckedData`, `TestThePrerequisiteBudgetIsExact` |
| A definition past a bound is refused when saved, with an error that says what to change. | `CheckState`, `CheckSegment`, `CheckRuleset` and `CheckContext` hold the same bounds, and bound string lengths too. | `TestEachBoundIsRefusedWithAClearError` |
| The common paths allocate nothing. | Text is hashed from a stack buffer of 256 bytes, versions are compared in place, prerequisite answers are kept in a fixed array and values are returned as stored. A key and salt that together pass 256 bytes, and more than 16 distinct prerequisite toggles in one call, allocate. | `TestEvaluationDoesNotAllocate`, which names each path: a rollout, a rule match, a segment, a numeric key, a prerequisite, a version comparison |
| A loop of prerequisites cannot be saved and cannot hang. | `PrerequisiteLoop` finds it; evaluation stops at a depth. | `TestALoopOfPrerequisitesIsAnErrorWithTheOffValue` |

## Safeguards

The package also holds the pure rule for the protections around changing a toggle: a reason, an approval, how many approvals and a watch window. Each level (Organization, project, environment) sets some and may lock some for everything below, and `Resolve` says which level decided each one. Applying them to a change belongs to the toggles module.
