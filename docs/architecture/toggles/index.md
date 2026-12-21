---
title: "Feature toggles"
level: architecture
status: in-development
question: "How does a toggle decide which value an application gets, and how do the server and every SDK agree?"
---

# Feature toggles

**Question.** How does a toggle decide which value an application gets, and how do the server and every SDK agree?

**Up:** [Architecture](../index.md)

## Problem and scope

An application asks for a toggle by key and says who is asking. The answer must be the same on the server and in every SDK, must be quick enough for a hot path, and must never fail the application: a malformed definition gives a safe value, not an error that reaches a user. The scope is two parts. The evaluation package `modules/toggles/eval` is the model, the evaluator and the checks on a definition; it has no database and serves no requests. The module `modules/toggles` stores toggles and their state per environment, changes them and answers an evaluation through the package; it never decides a value itself. Delivering a ruleset to applications, the SDKs and streaming of changes are not built.

## What is built and what is not

| Part | Status |
|---|---|
| The evaluator, the bounds and the shared vectors | Built |
| The module: toggles of an Organization (key, kind, salt, safe value of a kill switch), their state in each environment, checked by the evaluator's own rules, with each change in the ledger | Building |
| The operations: list, make, read, change the description, archive, remove, read and set a state, set a state of a production-like environment as a decision, and evaluate | Building |
| Toggles of a type other than boolean; rules that compare numbers; segments | Not built: see [What the contract cannot say yet](#what-the-contract-cannot-say-yet) |
| Toggles of a Project, rollouts as a change over time, experiments, approvals and the watch window of the safeguards | Not built |
| A ruleset for an environment served to applications, SDKs, streaming of changes | Not built |
| A web page | Not built |
| A toggle change that returns with a release rolled back | Not built |

## The module

The module `toggles` needs the module `delivery`, which owns environments. A state is kept for a toggle and an environment name, the name the delivery module answers for the name asked (the lookup `delivery.environment` by key, read in any case); the module keeps no copy of an environment and asks it again for each request. An environment that is not there is not found, and an archived one is read and takes no change. A toggle that nobody has set in an environment is off there and serves `false`, or the safe value of a kill switch.

The same key can be a toggle in every Organization; a toggle is one record of its Organization and each table is behind the wall. An Organization holds at most the number its setting `max_toggles` says (1,000 unless set), archived toggles included.

### Operations

| Operation | Permission | Safety | What it does |
|---|---|---|---|
| `togglesListToggles` | `toggles.read` | read | A page of toggles in key order; archived ones only when asked for. |
| `togglesCreateToggle` | `toggles.manage` | change | Makes a toggle. Its salt is made for it. A kill switch names its safe value. |
| `togglesGetToggle` | `toggles.read` | read | Reads it, with its ETag. |
| `togglesUpdateToggle` | `toggles.manage` | change | Changes the description, against the ETag. Key, type, kind and salt never change. |
| `togglesArchiveToggle` | `toggles.manage` | change | It is no longer served and takes no change of state. |
| `togglesRemoveToggle` | `toggles.manage` | destructive | Removes an archived toggle and its states for good. |
| `togglesGetState` | `toggles.read` | read | The state in an environment, or the resting state, with its ETag. |
| `togglesSetState` | `toggles.manage` | change | Replaces the state in an environment that is not production-like, against the ETag. |
| `togglesSetProtectedState` | `toggles.protect` | decision | The same in any environment, production-like ones included; asks for a passkey of the last five minutes, and an agent may not make it. |
| `togglesEvaluate` | `toggles.read` | read | What the toggle serves for a context, with the reason, as `Explain` answers it. |

### Safety and bounds of the module

| Property | How it holds | Test |
|---|---|---|
| A state the evaluator could not read, a loop of prerequisites, a prerequisite that is not a live toggle, and a kill switch whose off value is not its safe value are never kept. | The new state is checked with `CheckState` and, together with the toggles it depends on, with `CheckRuleset`. | `TestAStateTheEvaluatorsRulesRefuseIsNotKept` |
| The API answers an evaluation as the evaluator package does. | `Evaluate` loads the toggle and the toggles it names as prerequisites and calls `Explain`; nothing else decides a value. | `TestAnEvaluationAnswersAsTheEvaluatorDoes` |
| A production-like environment (or one the delivery module does not say is not) is changed only as a decision of a holder of `toggles.protect`. | The ordinary route refuses it and names the protected route. The one change it allows there is turning a kill switch off with everything else as it was, so a kill switch can always be thrown. | `TestAProductionChangeIsADecisionAndAKillSwitchCanAlwaysBeThrown` |
| Two changes of one state do not overwrite each other. | A state is replaced against the ETag of the version read, with the toggle locked for the change. | `TestAStateChangesAgainstTheVersionItWasReadAt` |
| Every change is an entry of the ledger, in the transaction of the change; a change that changes nothing writes none. | `u.Record` in each write; a state equal to the stored one returns before writing. | `TestATogglesLifeIsServedAndEachChangeIsInTheLedger`, `TestAStateChangesAgainstTheVersionItWasReadAt` |
| One Organization never sees another's toggles; an Organization's count is its own. | The wall on both tables; every query names the Organization. | `TestPermissionsAndTheWallBoundWhoSeesAndChangesWhat`, `TestTheWallSuitePassesTheTogglesModule`, `TestTheOrganizationHoldsTheMostTogglesItsSettingAllows` |
| A deleted Organization's toggles and states are erased. | The module's part in the deletion removes states and then toggles, a batch at a time. | `TestTheModuleErasesTheTogglesOfADeletedOrganization` |

### What the contract cannot say yet

The contract language and the generator of the web types have no way to say "a value that is a boolean, a text or a number" or an open JSON value, and so a toggle of another type, a rule that compares numbers or booleans in a context, and a JSON toggle cannot be written in a request. The first slice therefore serves boolean toggles, and rules whose clauses compare texts (equals, in, prefix, suffix, contains, exists and the version comparisons). The evaluator already reads all four types; the module widens when the contract can say a union of scalar values and an open value. Segments are not kept: a rule that tests membership of one is refused.

An environment's id is not in what the delivery lookup answers by name, so the module keys a state by the environment's name. An environment removed for good and made again with the same name would find the old states; the module does not yet subscribe to `delivery.environment_changed` to drop them.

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

Strings are compared, searched and hashed as raw UTF-8 bytes with no Unicode normalization, so the composed and decomposed forms of the same letter are two different keys and can fall in different buckets. A number is turned into text in one form, the one JavaScript's `String(number)` gives: the shortest digits that read back as the same number; written without an exponent from 1e-6 up to but not including 1e21, as `1234567.5`, `1000000000000000`, `0.00001` and `0.1`; as `1e-7`, `1.5e-7` or `1e+21` outside that, with no padding of the exponent; and zero, whatever its sign, as `0`. A number that is not finite has no text and cannot name a bucket. An SDK that writes numbers any other way puts people in other buckets, which the vectors catch.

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
