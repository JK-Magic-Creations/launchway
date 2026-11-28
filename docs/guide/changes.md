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
| `change` | `none` makes no record. `record` makes a record and does not wait. `required` makes a record and waits for the Clearance its risk asks for. The default is `record` in the production tier and `none` below it. |
| `window` | When Launches here are allowed. Outside it a Launch waits until the window opens (`outside: wait`, the default) or is refused (`outside: refuse`). |

A Repository in a Project marked for card-data rules (PCI scope) always has `required` in the production tier, whatever the Environment says. A rule can only be made stricter, never looser, by what a Project is.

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

In an Organization with one person, the record is a **receipt**: it says what, why, who and the result, and nothing waits. A Launch to production in a small install works as it always did. Once a second person joins, an Environment set to `required` asks for a Clearance (see the next section of this page).

## Reading changes {#reading}

```text
launchway change list --open
launchway change show chg_3f2a91c7d4e0b5a6
```

`GET /api/v1/changes` and `GET /api/v1/changes/{id}`, and the `list_changes` and `get_change` tools, do the same. A person sees the changes of the Repositories they may read; a change they may not read is answered as not found.
