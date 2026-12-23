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
| The module: toggles of a Project (key, kind, salt, safe value of a kill switch), their state in each environment by the environment's id, checked by the evaluator's own rules, with each change in the ledger. The state body is kept in the clear, not sealed (see [what a state holds](#the-module)) | Building |
| The operations: list by Project and across the Organization, make, read, change the description, archive, remove, read and set a state, set a state of a production-like environment as a decision, and evaluate (a POST that carries the context) | Building |
| Toggles of a type other than boolean; rules that compare numbers; segments | Not built: see [What the contract cannot say yet](#what-the-contract-cannot-say-yet) |
| Rollouts as a change over time, experiments, approvals and the watch window of the safeguards | Not built |
| A ruleset for an environment served to applications, SDKs, streaming of changes | Not built |
| A web page | Not built |
| A toggle change that returns with a release rolled back | Not built |

## The module

The module `toggles` needs the module `delivery`, which owns environments, and the Projects register of the kernel.

**Projects.** A toggle belongs to one Project, named when it is made and never changed; its key is unique within the Project, so two Projects of an Organization can each hold `dark-mode`. The routes are under the Project, and a list across the Projects of the Organization is there too. Prerequisites name toggles of the same Project. The Project is asked of the kernel's register on every operation of a toggle. **A Project that was deleted** is not there: every operation under it (reads, evaluate and writes) answers not found, so its toggles serve nothing and cannot be changed; their rows stay, and the list across the Projects of the Organization still shows them, until the deletion of a Project sweeps them, which is not built. **A Project that is archived (or below one that is)** is frozen: its toggles are read and evaluated as before, and every write (make, change the description, archive, remove, set a state) is refused with a conflict. The toggle is declared as a resource kind, but it is not yet placed in the Projects register: a placed resource would block the deletion of an Organization, the way the vault's secrets would, so `project_id` is kept in the toggle's own row (see [what is not built](#what-the-contract-cannot-say-yet)). **Rights are per Organization, not per Project:** a holder of `toggles.read` reads the toggles of every Project of the Organization, and a holder of `toggles.manage` or `toggles.protect` changes them in every Project, as the pipelines' permissions are (`toggles.read`, `toggles.manage`, `toggles.protect`). The limit `max_toggles` counts toggles of the whole Organization, not of a Project, archived ones included, and is counted under a lock row so that creations at once cannot pass it.

**Environments by id.** A state is kept for a toggle and an environment's id, which the delivery lookup answers (the attribute `id`); the environment's name is kept beside it only to show. The name is read in any case (the delivery module folds case, and its lookup would fold accents) and is turned into the id on each request; the module keeps no copy of an environment. Environment names are letters of the alphabet, digits, dots, dashes and underscores (the contract's pattern), so a name with an accent is refused before the module reads it (400) and no accent variant reaches an environment. The ETag of a state is made of the toggle's id, the environment's **id** and the state's version, so an ETag read before an environment was removed and made again under the same name lets no write through to the new one (412), on the ordinary route and on the protected one. An environment removed for good and made again under the same name has a new id, so the toggle shows its resting state there and the ledger holds no change carried over. An environment that is not there is not found, and an archived one is read and takes no change. A toggle that nobody has set in an environment is off there and serves `false`, or the safe value of a kill switch.

**What a state holds.** The body of a state (its rules, and the values of its clauses, which may hold an email or a user id) is customer content. It is **personal data kept in the clear**, not sealed under the key of the Organization as other customer content is, in a column classed `operational` whose note and whose table's `about` text say so, and that is a known exception: the migration check wants customer content sealed, but a module cannot hold a sealed column yet, because the generated queries of a module would have to name the kernel's sealed type and the rules of the architecture check keep a module from importing it. The module's own copies of two facts, whether the state is on and the keys of its prerequisites, sit beside the body so that the module can ask them without reading every body. The description of a toggle stays operational, as the descriptions of inventory items are.

The same key can be a toggle in every Organization; a toggle is one record of its Organization and each table is behind the wall. An Organization holds at most the number its setting `max_toggles` says (1,000 unless set).

### What needs the protected step

A change of a toggle itself, not only of its state, can alter what production answers: a new kill switch serves its safe value at once, an archived toggle is no longer found so the application's own default applies, and a removed key is free for a different toggle. So one rule covers making, archiving and removing, beside `togglesSetProtectedState`.

The rule applies only while the Organization has a production-like environment that is not archived, the notion the protected route goes by, which the delivery module answers (the lookup `delivery.production`). With none, there is nothing to protect: developers, their tokens, the command line and tools make, archive and re-create toggles as any other change, and a signed-in person removes them.

The **protected step** is: a signed-in person who holds `toggles.protect` (maintainer or owner), with a step-up of the last five minutes (a passkey, or a sign-in through the Organization's identity provider), checked by the same code as on `togglesSetProtectedState`. No API token can take it, with or without a delegation, and so no tool and no command of the command line can.

| What is done, while there is a production-like environment | Protected step |
|---|---|
| Make a toggle that serves `false` at rest (every kind but a kill switch, and a kill switch whose safe value is `false`) | No |
| Make a kill switch whose safe value is `true` | Yes |
| Make a toggle, of any kind, with a key that was removed from the Project before | Yes |
| Change the description | No |
| Set the state in an environment that is not production-like | No |
| Set the state in a production-like environment (but turning a kill switch off) | Yes, by `togglesSetProtectedState` |
| Archive a kill switch | No |
| Archive any other toggle, whether or not it was ever set in production | Yes |
| Remove an archived toggle | Yes |

Why the lines are where they are:

- The server does not record whether a key was ever asked for, so with a production-like environment every toggle is taken to be asked for there. Environments belong to the Organization, not to a Project, so one such environment covers every Project.
- A toggle that never had a state stored in production is still protected from archiving, because the application's own default, which the server cannot know, may differ from what the toggle answered.
- What was done while there was no production-like environment stays done: a toggle archived or removed then by a token changed nothing in production, because there was none. An environment made (or a tier strengthened) afterwards protects what is done from then on; one made at the same moment as such a change may not be seen by it.
- An archived kill switch answers its safe value, which is what it answered off, and one that is on in production is not archived. So archiving it changes no answer.
- Making an ordinary toggle for a key that an application already asks for, and that never existed, does change that answer from the application's default to `false`. It is left to developers, tokens and tools: it can only say `false`.
- Removing a toggle keeps its key (in `toggles.removed_keys`: the Project and the key, nothing else), so the key is not used again in an Organization with production without the step. The row stays until the Organization is deleted.

A refused change changes nothing: a token is answered `sign_in_required`, as on the protected route; a person without `toggles.protect` is answered `forbidden`; an older step-up is answered `step_up_required`. The words of the first two say who can make the change and where (a maintainer or an owner, signed in in a browser), and the command line prints them as they are. The ledger's entry of a making, an archiving or a removal says whether it was a protected change.

### Operations

| Operation | Permission | Safety | What it does |
|---|---|---|---|
| `togglesListProjectToggles` | `toggles.read` | read | A page of the Project's toggles in key order; archived ones only when asked for. |
| `togglesListToggles` | `toggles.read` | read | A page of the Organization's toggles across its Projects, in key and then Project order. |
| `togglesCreateToggle` | `toggles.manage` | change | Makes a toggle. Its salt is made for it. A kill switch names its safe value. With production, some makings need [the protected step](#what-needs-the-protected-step). |
| `togglesGetToggle` | `toggles.read` | read | Reads it, with its ETag. |
| `togglesUpdateToggle` | `toggles.manage` | change | Changes the description, against the ETag. Key, type, kind and salt never change. |
| `togglesArchiveToggle` | `toggles.manage` | change | It is no longer served and takes no change of state. Refused, with the wording of the protected refusal, while it is on in a production-like environment or a live toggle there names it as a prerequisite. With production, needs [the protected step](#what-needs-the-protected-step) unless it is a kill switch. |
| `togglesRemoveToggle` | `toggles.manage` | destructive | Removes an archived toggle and its states for good, and keeps that its key was removed. A signed-in person only; with production, [the protected step](#what-needs-the-protected-step). |
| `togglesGetState` | `toggles.read` | read | The state in an environment, or the resting state, with its ETag. |
| `togglesSetState` | `toggles.manage` | change | Replaces the state in an environment that is not production-like, against the ETag. A bearer token may make it. |
| `togglesSetProtectedState` | `toggles.protect` | decision | The same in a production-like environment (a plain 422 in any other, pointing to the ordinary route); asks for a passkey of the last five minutes, and neither an agent nor a bearer token may make it. |
| `togglesEvaluate` | `toggles.read` | change (see below) | A POST with `{key, context}`: what the toggle serves for a context, with the reason, as `Explain` answers it. It changes and records nothing; a bearer token may call it. |

The contract's lint allows the safety `read` on GET and HEAD only, and a POST must take an idempotency key, so evaluate is marked `change` with an optional key and says in its reason why it records nothing. The context is a list of `{name, value | values}`, because the contract has no open request object.

**What evaluate answers for an archived toggle.** An archived kill switch answers its safe value (reason `off`, why `toggle_archived`), so that archiving never turns a stopped risk loose (which is why a kill switch is archived without the protected step); an archived toggle of another kind is `not_found`, and the caller's own default applies. **What it loads.** Only what the evaluator can use: prerequisites to the depth of 10 and 64 evaluations. A chain deeper than that answers `prerequisites_too_deep` and a wider one `prerequisites_too_many`, not a missing prerequisite. Saving a state reads the full closure, to find loops.

### Safety and bounds of the module

| Property | How it holds | Test |
|---|---|---|
| A state the evaluator could not read, a loop of prerequisites, a prerequisite that is not a live toggle, and a kill switch whose off value is not its safe value are never kept. | The new state is checked with `CheckState` and, together with the toggles it depends on, with `CheckRuleset`. | `TestAStateTheEvaluatorsRulesRefuseIsNotKept` |
| The API answers an evaluation as the evaluator package does. | `Evaluate` loads the toggle and the toggles it names as prerequisites and calls `Explain`; nothing else decides a value. | `TestAnEvaluationAnswersAsTheEvaluatorDoes` |
| A production-like environment (or one the delivery module does not say is not) is changed only as a decision of a holder of `toggles.protect`. | The ordinary route refuses it and names the protected route. The one change it allows there is turning a kill switch off with everything else as it was (with the rule ids given or left out), so a kill switch can always be thrown, also from its resting state. | `TestAProductionChangeIsADecision`, `TestAKillSwitchCanAlwaysBeThrown`, `TestAKillSwitchIsTurnedOffFromItsRestingStateAndWithOrWithoutRuleIds`, `TestRealTogglesAProductionEnvironmentTakesStateOnlyByTheProtectedRoute` |
| While there is a production-like environment, a making, an archiving or a removal that can alter what it answers takes the protected step. | One rule (`protect.go`) is asked by all three; it asks the server whether the caller could call `togglesSetProtectedState`, and then for its step-up (`api.SteppedUp`), when the delivery module says there is production. | `TestMakingAToggleThatServesOnAtRestIsAProtectedChange`, `TestArchivingAToggleIsAProtectedChange`, `TestAKeyCannotBeSwappedWithoutTheProtectedStep`, `TestRealTogglesAProtectedMakeArchiveOrRemoveAsksForAFreshPasskey`, `TestRealTogglesAStepUpThroughAnIdentityProviderIsAcceptedAsTheProtectedRouteAcceptsIt`, `TestTheCommandLineSaysWhoMakesAProtectedToggleChange` |
| What cannot alter production stays open to developers, tokens and tools. | The rule asks for nothing there, and nothing at all while there is no production-like environment. | `TestAnOrdinaryToggleChangeStaysOpenToATokenAndATool`, `TestWithNoProductionEveryChangeOfAToggleStaysOpen`, `TestTheProductionLookupSaysWhetherAnyEnvironmentIsProductionLike` |
| A token and an agent cannot make a protected change. | The operation is a decision that asks for a recent passkey and takes no bearer token. | `TestTheMarksOfTheTogglesOperationsAreTheOnesTheDesignNames`, `TestRealTogglesAProductionEnvironmentTakesStateOnlyByTheProtectedRoute` |
| The states of an environment belong to its id. | The state's unique key is the toggle and the environment id. | `TestAStateBelongsToTheEnvironmentByItsIdAndTheLedgerNamesBoth`, `TestRealTogglesAnEnvironmentMadeAgainUnderTheSameNameInheritsNoState` |
| A toggle that is on in production, or is a prerequisite there, is not archived. | `Archive` asks the clear columns for both before archiving. | `TestAToggleThatIsOnInProductionIsNotArchivedUntilItIsTurnedOff`, `TestAToggleThatIsAPrerequisiteInProductionIsNotArchived` |
| Two changes at once cannot make a loop of prerequisites. | An advisory lock on the Organization and environment is taken before the check of the closure. | `TestTwoChangesThatWouldMakeALoopOfPrerequisitesAreNotBothKept` |
| An archive and a change of state that names the toggle as a prerequisite at the same moment are never both kept. | A change of state holds its own toggle row FOR NO KEY UPDATE and reads each prerequisite's row FOR KEY SHARE; the archive holds the row FOR UPDATE, so it waits for the state change (and then is refused) or the state change finds the toggle archived (and is refused). Plain FOR SHARE is not used: it would wait for a change of the prerequisite's own state, which holds that row and waits for the environment lock. | `TestAnArchiveAndAStateThatNamesTheToggleAreNeverBothKept`, `TestChangesOfStatesThatNameEachOthersTogglesDoNotDeadlock` |
| The toggles of a Project that is gone serve nothing and take no change; those of an archived Project are not changed. | Every operation asks the kernel's register of Projects first. | `TestTheTogglesOfADeletedProjectAreNotLive`, `TestTheTogglesOfAnArchivedProjectAreReadAndEvaluatedButNotChanged` |
| A prerequisite names a toggle of the same Project. | The walk of the closure reads the Project's own toggles only. | `TestAPrerequisiteNamingAToggleOfAnotherProjectIsRefused` |
| An archive check costs one lookup of each environment, and an environment that was archived holds nothing. | The environments named by states are collected and each is asked of the delivery module once; one that is archived is skipped, since it serves nothing. A partial index holds only the states that name a prerequisite. | `TestTheArchiveCheckAsksForEachEnvironmentOnce`, `TestRealTogglesAToggleIsHeldByAnEnvironmentStrengthenedLaterAndFreedByItsArchiving` |
| A cursor of the wrong shape is refused. | The handler holds the position of a cursor to the number of parts the list gives; the answer is `invalid_cursor` (400), as every other cursor the list refuses. | `TestAListCursorOfAnotherShapeIsRefused` |
| An evaluation stores nothing under an Idempotency-Key. | The contract lint makes a POST of an Organization take a key, and has no mark for a POST that stores no answer, so the header is declared and the handler refuses it with a 422. | `TestAnEvaluationRefusesAnIdempotencyKey` |
| Creations at once cannot pass `max_toggles`. | The count is read under a lock row. | `TestCreationsAtOnceCannotPassTheLimitOfToggles` |
| An evaluation loads a bounded number of toggles. | The walk stops at the evaluator's depth and budget and says which was passed. | `TestAnEvaluationIsBoundedAndSaysWhichBoundWasPassed` |
| Two changes of one state do not overwrite each other. | A state is replaced against the ETag of the version read, with the toggle locked for the change. | `TestAStateChangesAgainstTheVersionItWasReadAt` |
| Every change is an entry of the ledger, in the transaction of the change; a change that changes nothing writes none. | `u.Record` in each write; a state equal to the stored one returns before writing. | `TestATogglesLifeIsServedAndEachChangeIsInTheLedger`, `TestAStateChangesAgainstTheVersionItWasReadAt` |
| One Organization never sees another's toggles; an Organization's count is its own. | The wall on every table; every query names the Organization. | `TestPermissionsAndTheWallBoundWhoSeesAndChangesWhat`, `TestTheWallSuitePassesTheTogglesModule`, `TestTheOrganizationHoldsTheMostTogglesItsSettingAllows` |
| A deleted Organization's toggles and states are erased. | The module's part in the deletion removes states, then toggles, then removed keys, a batch at a time. | `TestTheModuleErasesTheTogglesOfADeletedOrganization` |

### Lock order

Every write path takes its locks in one order, so none waits in a circle:

| Path | Locks, in order |
|---|---|
| Make a toggle | The Project is read (no lock); the lock row of the Organization's limit; then the new row, and then the removed keys are read. |
| Change the description, archive, remove | The toggle's row FOR UPDATE. Archive then only reads states; remove keeps the key, and deletes the states and the toggle. |
| Set a state | The toggle's row FOR NO KEY UPDATE; the advisory lock of the Organization and the environment's id; the rows of the toggles the new state names as prerequisites (and, through them, those they name) FOR KEY SHARE; then the state's own row. |

FOR UPDATE conflicts with both of the others, and those two do not conflict with each other, so two changes of states that name each other's toggles wait on the environment lock only.

### What the contract cannot say yet

The contract language and the generator of the web types have no way to say "a value that is a boolean, a text or a number" or an open JSON value, and so a toggle of another type, a rule that compares numbers or booleans in a context, and a JSON toggle cannot be written in a request. The first slice therefore serves boolean toggles, and rules whose clauses compare texts (equals, in, prefix, suffix, contains, exists and the version comparisons). The evaluator already reads all four types; the module widens when the contract can say a union of scalar values and an open value. Segments are not kept: a rule that tests membership of one is refused.

**Not built, in the module.**

- Keys removed before the table of removed keys existed have no record, so such a key is made again like a new one.
- A sweep of the states of environments that were removed: the module does not yet subscribe to `delivery.environment_changed` to drop the rows of an environment that is gone. They are never served, because a new environment has a new id; they only take room.
- A tier change that lists the toggles that are on and asks for the protect permission. An environment whose tier is strengthened later (to production-like) keeps the states that were set through the ordinary route; who can cause that is a holder of `delivery.admin`.
- A union value type in the contract (and so toggles of other types), and an open context in a request.
- A sealed body of a state (an exception to the rule that customer content is sealed; the body holds personal data, the values of rules, in the clear, and the table's `about` text in the data inventory says so): it waits on a way for a module to hold a sealed column (a name for the sealed type on the surface a module may use, which is a kernel decision).
- Placing the toggle in the Projects register, which waits on the deletion of an Organization sweeping resources before Projects. Placed, it would block the deletion of a Project that still holds toggles (today a Project is deleted with its toggles left behind, unserved and unreachable except in the list across the Projects) and would erase them with the Project.
- The salt of a toggle is visible to every reader of it; it is not a secret, and the rollout it fixes is the same for every SDK.
- Two routes for a state stay (ordinary and protected), and only boolean values are served.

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

A version is `major.minor.patch`, each a whole number with no leading zero and exactly three of them, with an optional leading `v`, an optional pre-release after a dash (parts split by dots, none empty, numbers before words and compared as numbers, a number with no leading zero) and build metadata after a plus sign that does not change the order. Both hold only letters, digits and dashes. This is the reading of `kernel/semver`, which expressions use too. Text over 128 bytes is not read as a version, and a clause that meets one is an error.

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
