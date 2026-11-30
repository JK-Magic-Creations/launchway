# Changes {#changes}

A Launch to a protected Environment is a **change**. Launchway keeps a record of it as it happens, so that nobody files anything by hand: what was launched, why, who made it and who cleared it, the evidence, and how it went. This page says how an Environment decides whether a Launch makes a change record, and what the record holds.

You do not have to set anything up. A small install makes a receipt for every Launch to production and does not wait.

## What an Environment says {#environment}

Each Environment in the server's configuration has three optional settings (see [the server's configuration](../reference/server-config.md)):

```yaml
environments:
  - name: production
    target: cluster-a
    projects: ["*"]
    tier: production        # dev, test, staging or production; read from the name when left out
    change: required        # none, record or required
    window: { days: [mon, tue, wed, thu, fri], from: "09:00", to: "16:00", zone: America/Chicago, outside: wait }
```

| Setting | Meaning |
|---|---|
| `tier` | What kind of place it is. A name such as `prod`, `staging` or `qa` is read as the tier it says; any other name is `dev`. |
| `change` | `none` makes no record. `record` makes a record and does not wait. `required` makes a record and waits for the Clearance its risk asks for. The default is `required` in the production tier and `none` below it; an Organization of one person gets a receipt and nothing waits (see below). |
| `window` | When Launches here are allowed. Outside it a Launch waits until the window opens (`outside: wait`, the default) or is refused (`outside: refuse`). |

A Repository in a Project marked for card-data rules (PCI scope) always has `required` in the production tier, whatever the Environment says. For card data an Environment that is `protected`, or that says nothing of what it is (no `tier`, and a name such as `prod`, `staging` or `qa` does not say it either), counts as production. A rule can only be made stricter, never looser, by what a Project is.

`GET /api/v1/environments` and the `get_deployments` tool show the tier and the change setting that apply.

## The record {#record}

Every Launch to an Environment whose change setting is `record` or `required` makes a record before it moves. Nobody files it. It holds:

| Part | What it says |
|---|---|
| What | the Project and Repository, the Environment, the version, the commit and branch, and the version the Environment ran before |
| Why | the commit's subject, as the Flight read it |
| Who | the commit's author, the person who started the Flight, and later who cleared it |
| Evidence | what the steps before the Launch reported: tests, findings, and the history of the service here (how often its last Launches failed, how many ran clean) |
| Type and risk | `standard`, `normal` or `emergency`, and a score with the reasons for it |
| State | `assess`, `awaiting_clearance`, `awaiting_cab`, `implementing`, `watching`, `closed_success`, `closed_failed`, `closed_rolled_back` or `cancelled` |
| Back-out | the version a rollback would return to |
| Result | how it ended: succeeded, failed or rolled back |

A change that a person or a CMDB opened elsewhere and tied to a Project (`launchway inventory change add`) is in the same table, in the state `recorded`, and is not counted as a Launch.

The record is written when the Flight's step commits, so that it is there as soon as the Launch is open. If the record cannot be read when a Launch is about to move, the Launch is held back and says so, and moves when you try again: a guard that lets everything through when it breaks is no guard.

### A small install

In an Organization with one person, the record is a **receipt**: it says what, why, who and the result, and nothing waits. A Launch to production in a small install works as it always did. Once a second person joins, an Environment set to `required` asks for a Clearance (see Risk and Clearance below).

## Reading changes {#reading}

```text
launchway change list --open
launchway change show chg_3f2a91c7d4e0b5a6
```

`GET /api/v1/changes` and `GET /api/v1/changes/{id}`, and the `list_changes` and `get_change` tools, do the same. A person sees the changes of the Repositories they may read; a change they may not read is answered as not found.

## Risk and Clearance {#clearance}

In an Environment set to `required`, the change is scored before the Launch moves, and the score says what it needs.

**Risk.** A **policy** is a list of rules. Each rule has a weight and a **CEL** condition over the change (`change`), the service (`service`), the component, the Environment, the Flight (`run`) and `vars`. The conditions that ship:

| Rule | Condition | Weight |
|---|---|---|
| Large change | `change.files_changed > 200` | 20 |
| Touches migrations or infrastructure | `change.paths.exists(p, begins(p, "migrations/") || begins(p, "infra/") || begins(p, "terraform/"))` | 25 |
| Tests failed or missing | `change.tests != "passed"` | 40 |
| High or critical findings | `change.findings.high + change.findings.critical > 0` | 30 |
| Security scans could not run | `size(change.scans_could_not_run) > 0` | 30 |
| Service has failed often | `service.change_fail_rate_90d > 0.15` | 20 |
| Outside business hours | `change.outside_business_hours` | 10 |
| Destroys resources | `change.plan.destroy > 0` | 35 |
| Changes a database | `change.kinds.exists(k, k == "database")` | 25 |

A scan that did no work (its tool was missing or crashed, or it could not reach its data) is not a clean scan: the change names it in `change.scans_could_not_run`, and the rule `Security scans could not run` weighs it like the findings it hides (30), so a change that is otherwise quiet is at least medium. An Organization that wrote its own rules before this rule shipped does not get it; add it to the rules to have it. The total (at most 100) is **low** below 30, **medium** from 30 and **high** from 60. The score and every rule that fired are on the record, so an auditor can see why. A rule that cannot be judged counts as fired. The files, paths and plan counts are read from the commits when the server can read them; when it cannot, the record says so (`known_range` is false) and those rules stay quiet.

**Types.**

| Type | When | What it needs |
|---|---|---|
| Standard | a **standard change** matches: a pre-approved kind of change, written as a CEL condition and kept in Git | nothing, and it is still recorded |
| Normal | anything else | the Clearance its risk asks for |
| Emergency | declared on a change that waits, with a reason | nothing before; a review afterwards |

**What each needs.**

| Risk | Needs |
|---|---|
| low, or a standard change | nothing: it goes on and the record says why |
| medium | a **Clearance** from the people the policy names (anyone who may launch there, by default) |
| high | the **board** (the CAB): a quorum, two people by default, from the group the policy names. With no board named, a normal Clearance, and the record carries a warning |

In an Organization with one person nothing waits, and the record is a receipt. The number of files, the paths, the kind of thing they touch (database, infrastructure, chart) and the resources an infrastructure plan of the Flight says it destroys are read for the rules. When the commits cannot be read whole (the Repository cannot be read, the earlier Launch's commit is not there, or the history is longer than 500 commits and only part of it was read), the record says so and the change is judged as if its commits were unknown: the rule `Commits not read` adds 30, no standard change matches, and in card-data scope the Clearance is held until they can be read. A Project in the scope of card-data rules always needs a Clearance in production, in an Organization of one as well, which then waits for a second person (or an administrator's emergency).

**Separation of duties.** The person who made a change cannot clear it: the one who started the Flight, and every commit author. Authors are read from the commits between what the Environment ran and what is launched (the history up to the commit when nothing has been launched there), committers and `Co-authored-by` trailers included, and each is matched to a person by the e-mail address their identity provider vouched for when they signed in (`email_verified`); an address with no such word, and the address of a local account, names nobody; the ones who are not known are listed as unmapped on the record, with their address. In a Project in card-data scope an unmapped author holds the Clearance until they are known (they sign in with that address, or an administrator sets it on their account), because it cannot be told that the person clearing did not write the commits. The Organization may allow it (`allow_self`; it is on by default only while the Organization has one person), but a Project in card-data scope never does. The person who made it may still refuse it. A person decides once, and the policy says who may decide at each stage.

```text
launchway change approve chg_3f2a91c7d4e0b5a6 --comment "Checked the migration"
launchway change reject chg_3f2a91c7d4e0b5a6 --comment "Not before the freeze ends"
launchway change cancel chg_3f2a91c7d4e0b5a6 --reason "Wrong build"
```

**Emergency.** `launchway change emergency ID --reason TEXT` makes a change that waits an emergency. The reason is required. The Launch goes on at once and a review is due: someone other than the author runs `launchway change review ID --note TEXT`. An emergency nobody has reviewed within the policy's time (72 hours) is listed by `launchway change overdue`.

**The policy.** `launchway change policy show` and `set --file policy.json` (an administrator's). Every condition is CEL and is checked when you save it. A policy that was damaged by hand and no longer passes its own check holds Launches back, with the reason, until it is fixed.

```json
{
  "rules": [{ "name": "Touches the ledger", "weight": 40, "when": "change.paths.exists(p, begins(p, \"ledger/\"))" }],
  "medium_at": 30, "high_at": 60,
  "approvers": { "groups": ["payments-leads"] },
  "cab": { "groups": ["cab"], "count": 2 },
  "templates": { "library": "org-changes", "version": "3f2a91c7d4e0b5a63f2a91c7d4e0b5a63f2a91c7" }
}
```

**Standard changes in Git.** `templates` names a library of the server, pinned to a full commit id (not a tag or a branch, which can be moved while a standard change goes without a Clearance), and a directory in it (`change-templates` by default). Each file there is YAML:

```yaml
templates:
  - name: image-only
    when: change.tests == "passed" && change.findings.high == 0 && service.clean_launches >= 5
    repositories: [shop*]
```

Adding one is a reviewed commit, and a new commit id in the policy. A file that cannot be read leaves no standard changes at all, which is the stricter way. `launchway change templates` lists what was read.

A change that waits for a Clearance is on the Approvals page and among the Clearances waiting on a person on Home, beside the approval steps of pipelines, and is approved or rejected the same way (`launchway approvals`, `POST /api/v1/runs/{id}/steps/{step}/approve`) or with `launchway change approve`. Its entry says `kind: change` and names the change.

## After the Launch {#result}

The record follows the Launch to its end and says how it went.

| What happens | The record |
|---|---|
| The Launch goes out and a verification of it passes | state `watching`, and the verdict among the evidence |
| A verification fails | the result is `failed`, with what failed, and an incident opens for it (a draft); the change stays open until its Launch ends |
| The Launch ends launched | `closed_success`, or `closed_failed` if a verification failed or a watch found a fault |
| The Launch is rolled back, by the pipeline's own rollback step or by a person | `closed_rolled_back` |
| The Launch fails | `closed_failed` |
| The Flight is cancelled before the Launch opened | `cancelled` |

**A rollback.** A person's rollback ([Rolling back after success](rollback-after-success.md)) is a Flight of its own. It closes the changes it undoes as rolled back, each pointing at the rollback's Flight, and it has a short record of its own: an emergency change with the reason the person gave. A rollback never waits for a Clearance or a board, because holding a bad version for a meeting is the worse risk, and its review is the Environment's own rollback review, not a second one.

**The change failure rate.** The share of a Project's changes, over the last 90 days, whose Launch ended failed or rolled back or has an incident tied to it. It is on the Project's page and in `GET /api/v1/units/{name}/inventory`. A Project that records nothing shows no rate rather than a good one.

A fault found after the Launch, such as an incident tied to it or a breach found by a watch, marks the change `caused_incident` and counts as a failure. See [Incidents](incidents.md).

## Windows, freezes and the calendar {#windows}

An Environment's `window` says when Launches to it are allowed (see [What an Environment says](#environment)). A **freeze** is a span of time in which Launches to an Environment, or to every one, wait.

| | What happens to a Launch |
|---|---|
| Outside the window, `outside: wait` (the default) | its change is **scheduled**, the Flight waits holding no lock, and the Launch goes on when the window opens |
| Outside the window, `outside: refuse` | the Launch is refused at once, saying when the window opens |
| In a freeze | the Launch waits, with the freeze's reason, and goes on when the freeze ends or is lifted |
| A change that waited for a Clearance | still meets the window and the freeze after the Clearance |

A Launch that waits is recorded even where the Environment would not have asked for a record, so that you can see it wait. **Emergency.** Only an administrator declares one: `launchway change emergency ID --reason TEXT` takes a held Launch through its window or its freeze (and past a Clearance), because a freeze is the Organization's decision. The reason and who declared it are recorded, an administrator lifting a freeze is told through the `change.break_glass` notification event, and the change is reviewed afterwards by someone other than its authors and the one who declared it. A rollback is held by a freeze too: an administrator asks for it with `break_glass` (`POST /api/v1/projects/{name}/rollbacks`), giving the reason a rollback always has.

```text
launchway change freezes add --from 2026-12-20 --to 2027-01-03 --reason "Holiday freeze" --environment production
launchway change freezes list
launchway change freezes remove frz_3f2a91c7d4e0b5a6
launchway change calendar --environment production
```

**Conflicts.** When a change is made while another change to the same service in the same Environment is still going on, both records say so (`Another change is open here`, and an entry on each timeline). It is a warning: it names the other change and who started it, and blocks nothing.

**The calendar.** `GET /api/v1/change-calendar` and `launchway change calendar` list the changes by day, scheduled and past, with each Environment's window, whether a Launch could go there now, and the freezes. Narrow it by Environment or Project; a person sees the changes of the Repositories they may read.

## The pages {#pages}

**Changes** in the sidebar has the **Calendar** (the Environments with their windows and whether a Launch could go now, the freezes, and the changes by day) and **Change records** (every change, filtered by state). A change's page shows what was launched, why its risk is what it is, who made it and who cleared it (and the commit authors Launchway does not know as people), the evidence, how it went, and its timeline; while it waits for a Clearance it has the buttons to approve or reject. A Project's page links to its changes. **Business applications**, from the Projects list, shows each application with its Projects, the share of its changes in the last 90 days that failed or were rolled back, and its open incidents. The incident pages are at `/incidents`; see [Incidents](incidents.md).

## What a change does not cover {#gap}

A change is made for a Launch (a deploy step) and a rollback. A plain step of a pipeline that reaches production with credentials of its own, such as a script that runs a command against a production system, is not a Launch: it makes no change record, waits for no Clearance and is not held by a window or a freeze. Pipelines have no `environment` key on a plain step to say where it acts. Keep such credentials to protected Environments' deploy steps, write a [policy](../reference/policy-rules.md) that refuses what you do not want, and keep who may start such a Flight small. This is a known gap.
