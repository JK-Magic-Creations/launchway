---
title: "Feature ledger: Delivery"
level: reference
status: next
question: "Which capabilities does the platform specify in delivery, and where is each specified?"
---

# Feature ledger: Delivery

**In short.** 30 capabilities in this area. Tiers, environments, freezes and the admission check are built; no Clearance or Launch exists yet. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Clearances

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Organization change policy: weighted risk rules with CEL conditions, editable thresholds, who may give a Clearance, and a board; every condition checked before saving | CEL conditions in every risk rule | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |

### Approvals and environments

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| An approval step stops a Flight until a Clearance is given by the approvers named for it | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approvers are people or groups, a number of approvals can be required, and the rule can forbid approving your own change | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| An approval wait has a time limit, after which the Flight is rejected or expired as the pipeline says | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| An automated agent can never give a Clearance | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| Approve by a signed one-tap link in a notification, for a person who is signed in | - | [Delivery: Clearances](../../architecture/pipelines/delivery.md#clearances) | Planned |
| An environment is a named place, such as staging or production, with protection: who may deploy, from which branches, with which Clearances | Environments with a tier, approvals, a change setting and a window are built; who may deploy from which branches is not. Freezes, windows and approval rules are not enforced yet: they are recorded and shown, and the check previews what freezes and windows would refuse, but no deployment is held by them and no change record is made. | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Building |
| A deploy lock lets one Launch at a time reach an environment, and a person can hold it by hand | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |
| Freeze windows refuse Launches to an environment during the times set | Freezes, windows and approval rules are not enforced yet: they are recorded and shown, and the check previews what freezes and windows would refuse, but no deployment is held by them and no change record is made. | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Building |
| An Organization names its tiers, and rules that guard production follow the tier's meaning and never its name | A name that reads as nothing is taken to be production until a person sets its tier | [Delivery: environments](../../architecture/delivery/index.md) | Built |
| Environments are put in a promotion order the Organization sets, and archived rather than deleted while anything may name them | - | [Delivery: environments](../../architecture/delivery/index.md) | Built |
| A check says whether a launch to an environment may go, and a rollback is never held by a window or a freeze | Freezes, windows and approval rules are not enforced yet: they are recorded and shown, and the check previews what freezes and windows would refuse, but no deployment is held by them and no change record is made. | [Delivery: environments](../../architecture/delivery/index.md) | Built |
| Nothing makes a production-like environment weaker except its owner, through a decision recorded as weaker | A guess about a tier is always strict | [Delivery: environments](../../architecture/delivery/index.md) | Built |

### Deployments

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Every Launch is a record of the commit, the image digest, the environment, the Clearances and the result | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| GitOps write-back: a Launch changes the image digest in the deployment repository through a recorded commit | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A Launch can ask a GitOps controller to sync and wait until the application is healthy; without a controller the same Launch records are kept | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A Station on the customer side applies Helm charts or plain Kubernetes manifests, so no inbound access to the cluster is needed | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| Verification after a Launch queries a metrics source and an HTTP check, and its result gates the Launch | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| Rollback returns an environment to the last good image digest by a verified Launch; a database is never rolled back | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A canary Launch waits at each step of a progressive rollout and rolls back on a failed check | - | [Delivery: Verification and rollback](../../architecture/pipelines/delivery.md#verification-and-rollback) | Planned |
| A matrix of applications by environment shows what is deployed where, with the Launch that put it there | - | [Delivery: Launches](../../architecture/pipelines/delivery.md#launches) | Planned |
| A preview environment for a pull request is removed when the pull request closes, and a reaper removes any left over | - | [Delivery: Environments](../../architecture/pipelines/delivery.md#environments) | Planned |

### Change records and toggles

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A change record is made for each Launch with a risk score from the Organization policy | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A standard change is approved ahead of time by conditions the policy states | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Incidents are recorded and linked to the Launches that may have caused them | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| Change records can be sent to an outside ticket system, switched on for an Organization | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
| A feature toggle is a record of a Project with a state for each environment (by its id), changed and evaluated through the API; boolean toggles, and a change in a production-like environment is a decision | The toggles module | [Feature toggles](../../architecture/toggles/index.md) | Building |
| A toggle is read through an open toggle interface by SDKs, with a served ruleset and streamed changes | - | [Feature toggles](../../architecture/toggles/index.md) | Planned |
| Toggles of other types, number comparisons and segments | - | [Feature toggles](../../architecture/toggles/index.md) | Planned |
| A toggle change is recorded and returns with the release when the release is rolled back | - | [Delivery: Releases and change](../../architecture/pipelines/delivery.md#releases-and-change) | Planned |
