# Projects as application services {#squadrons-as-application-services}

A **Project** is an application service: one named thing a team is accountable for, with an owner, a support group, the repositories, pipelines and images that make it, and the environments each may launch to. This page is the guide to the Projects list and page, the inventory behind it, and how to connect a CMDB (configuration management database) when you have one. A Project is stored as a `unit`, and the API paths, commands and file keys keep that name. Its plain word is Team (see [Projects and Repositories](projects-and-repositories.md)).

You do not have to set anything up. Launchway keeps its own inventory from what it already knows, and a CMDB is something you add later.

## The small team: nothing to set up

Open **Projects**. Launchway has already made a component for every repository, every pipeline file and every image repository it knows about, and put each under the Project its Repository sits in. A repository in no Project is listed as unassigned, and the page offers the likely Project for it.

- **Owner** (the person accountable, also called the ATC) and **support group** are plain fields on the Project. Set them when you want them.
- **PCI scope** is a flag. It is off. Nothing becomes stricter because of it unless a policy you wrote says so.
- There is no approval board and no allowed-to-deploy rule until you add one. A Project with no rules launches wherever it did before.

```text
launchway inventory list
launchway inventory set payments --owner ada --support-group payments-oncall
```

The inventory is refreshed when the page is opened (at most every ten minutes), when a rule is added, and with `launchway inventory sync`. A built-in component whose source has gone is removed, unless a person gave it a CMDB id, an allowed environment or a place by hand.

## The list and the page

The list shows each Project with its owner, support group, health, how many Repositories and components it has, and a PCI scope tag. The tabs are **All**, **Mine** (you are its owner), **Starred** and **Last visited** (both kept in this browser, not on the server) and **PCI scope**; sort by last activity, name, health or what needs a person, and narrow by business application. The tab, the sort and the filter are in the address, so a view can be bookmarked.

A Project's page is a page of cards: the service facts, the delivery measures, **Launches by environment** (what is launched where, and "not allowed" where a rule forbids it), the Flights in the air, the Clearances waiting, its repositories (home or shared, with their CMDB ids) and pipelines, its changes and incidents, and the audit evidence. People, shared settings, Operations and moving Repositories are on the **Settings** page of the Project.

## Applications {#applications}

A Project's page has an **Applications** card, and **Applications** under the Project lists each application
(one service of one Repository) against the environments it was launched to: its version and whether it is healthy
and matches Git in each, with filters for what is not healthy or has drifted. An application's page picks an
environment and shows what is launched there, by which Flight (a pipeline run) and which change, and looks into it:
resources with sync and health, logs, events, the feature toggles of that environment (changed with a reason, through
the same safeguards as anywhere), the secrets it uses by reference only, its configuration compared with another
environment, the history with rollback, the rollout's metrics, and who may open a terminal or a port there. How the
terminal and the port work is in [Access to running workloads](access-to-workloads.md#in-the-browser).

## Components and their Projects {#components-and-their-squadrons}

A component is a **repository**, a **pipeline** file or an **image** repository. A component may belong to several Projects (a shared library does) and has one **home** Project, the one that owns it.

Put a component under a Project three ways, and every one of them can be turned off by taking the component out again:

1. **By hand.** *Assign repositories and pipelines* on the Project page shows suggestions, best first, with the reason: the repository's service file names the Project's application service, a rule fits, the Repository already sits in that Project, or the names are alike. `launchway inventory assign ID PROJECT [--home]`.
2. **By a file in the repository (proposed, not decided).** A repository says which application service it belongs to in `.launchway/service.yaml`:

   ```yaml
   cmdb: APM0004211         # the application service's id in the CMDB
   component: CI0004211-01  # optional: this repository's own component id
   topics: [payments, api]  # optional: words the rules below can match
   ```

   A key that is spelt wrong is an error, not ignored. The file is read at the tip of the default branch.
3. **By a rule that keeps assigning.** A rule matches the application service id the file names (`cmdb`), a topic (`topic`) or the repository's name (`name`), with `*` and `?`, and proposes the matches (with their pipelines) for a Project. Rules are evaluated when they are added and at every refresh.

   **A file or a rule only proposes.** A repository's file is written by whoever can push to it, so a link it makes (or a rule makes) waits as *waiting for confirmation* in the Assign dialog, and counts for nothing until the Project's owner or an administrator confirms it (`launchway inventory confirm ID PROJECT`; refuse it with `unassign`). A file can name its own component id only when no other component holds that id.

   ```text
   launchway inventory rules add --kind name --pattern 'payments-*' --project payments
   ```

**Taking a component out sticks.** `launchway inventory unassign ID PROJECT` keeps rules, files and the built-in refresh from putting it back; only a person assigning it again does.

## Who may change what

Owning a Project does not make another Project's repository yours. Taking a component into a Project needs you to edit that Project, to read the repository, and to be an administrator or the owner of the component's current home Project; changing a component's CMDB id or where it may launch is for the owner of its home Project or an administrator, and a CMDB id belongs to one component. Only an administrator changes whether a Project is in PCI scope. A person sees only the components and Projects of repositories they may read.

## Where a component may launch

Give a component the environments it may launch to:

```text
launchway inventory component set CMP_ID --allow staging,prod-*
```

From then on, a Launch of that component's Repository to any other environment fails at its deploy step with a message that names where it may go, for example "the repository payments-api may launch only to prod-*, staging, and production is not one of them". On the Project page the table of Launches by environment shows **not allowed** in those cells. A component with no rules is not limited, and an installation with no rules at all sees no change. A rollback goes through the same check. If the rules cannot be read just now, the Launch is held back and says so, rather than going through.

## A CMDB: one provider is in charge

With a CMDB, **Connect a CMDB** (or `launchway inventory connection set`) puts one provider in charge of the inventory: ServiceNow, a generic service, or your own code. Application services, their owners, support groups, business applications and PCI scope come from it; components Launchway knows that the CMDB lacks are made there; change records and incidents are opened there.

Only an administrator connects one. Credentials are sealed under the installation's root key and are never shown again, and the address must be allowed by the egress allow-list (`forge.adapter_allow`). On a hosted installation with several Organizations, an outbound connection is not available; a code connection runs on a runner instead.

### ServiceNow

Launchway reads the classes of the common service data model through the Table API: application services (`cmdb_ci_service_discovered`), business applications (`cmdb_ci_business_app`), components (`cmdb_ci_appl`) and the relations between them (`cmdb_rel_ci`). Changes are opened as `change_request` and incidents as `incident`. Every table name is a setting.

```json
{
  "instance": "https://yourcompany.service-now.com",
  "query": "operational_status=1",
  "service_mapping": {
    "fields": { "support_group": "u_team", "pci_scope": "u_card_level" },
    "transforms": { "pci_scope": "hasPrefix(value, 'CARD') ? 'yes' : 'no'" }
  }
}
```

```text
launchway inventory connection set --provider servicenow --config servicenow.json --secret-file -
```

The credentials (`{"username": "...", "password": "..."}` or `{"token": "..."}`) are read from the file, or from standard input for `-`; never from an argument. **Field mapping** says which field of the CMDB each Launchway field is read from, and a **transform** is an `expr` expression over `record` (the row, every field as text) and `value` (what the mapping found). A transform that does not compile is refused when the connection is saved.

| Launchway field | Read from by default |
| --- | --- |
| `name`, `owner`, `support_group` | `name`, `owned_by`, `support_group` |
| `business_application`, `business_owner` | `business_application`, `business_owner` |
| `organization` | `company` |
| `pci_scope` | `u_pci_scope` |

### Any other CMDB: the generic service

A service that answers one JSON contract can stand in for any system. Launchway sends `POST` to the address with `{"op": "...", "payload": {...}}` and expects JSON back:

| `op` | `payload` | answer |
| --- | --- | --- |
| `list_services` | `{}` | `{"services": [{"id", "name", "owner", "support_group", "business_application", "business_owner", "organization", "pci_scope"}]}` |
| `get_service` | `{"id"}` | `{"service": {...}}` |
| `list_components` | `{"service_id"}` | `{"components": [{"id", "name", "kind"}]}` |
| `upsert_component` | `{"component": {"name", "kind", "service_id"}}` | `{"component": {"id", ...}}` |
| `link` | `{"service_id", "component_id"}` | `{}` |
| `file_change` | the change request | `{"id": "CHG..."}` |
| `file_incident` | the incident | `{"id": "INC..."}` |

### Your own code: a worked example

When no mapping can say what your CMDB means, a step on a runner answers the same contract. It is a lookup step of a Repository's pipeline, the kind a form of a Flight uses, with two optional inputs and the answer written to its `options` output:

```yaml
pipeline: cmdb-bridge
inputs:
  op:      { type: string, required: false }
  payload: { type: string, required: false }
steps:
  answer:
    kind: lookup
    image: registry.example/tools/cmdb-bridge:1
    run: ./answer "$INPUT_OP" "$INPUT_PAYLOAD"   # prints the JSON of the table above to $LAUNCHWAY_OUTPUT_options
```

```json
{ "flight": "cmdb-bridge", "step": "answer" }
```

Launchway starts the step as a Flight of its own for each operation (a sync may start a few), reads the JSON it wrote and records the Flight like any other. The step may call whatever your network allows, which is the point: an internal system, a spreadsheet or a script. Keep it small and answer only the operations you need; an operation the step does not know can print `{}`.

## Sync: never an overwrite

`launchway inventory sync` (and the schedule) reads the CMDB, binds what is already bound, and creates in the CMDB the components it lacks. Components are matched to the CMDB's by CMDB id only, never by name: a component here that has the same name as one there but no id is reported as a difference, for a person to give it the id. Only confirmed components that belong to a bound Project are created in the CMDB. It **never overwrites** a value a person set here, and never writes over a record that exists in the CMDB. A difference is recorded and shown on the connection (and as a count on the Projects page): the owner here is not the owner there. Deal with it in whichever system is wrong, then mark it resolved; the next sync reports it again if it is still there. The stricter value of the PCI flag wins without a difference. *Last synced* shows on the Project and on the connection.

To make a Project from an application service in the CMDB, choose **New Project, from the CMDB** (or `launchway inventory import CMDB_ID`). It is bound to that service, and the components the CMDB lists for it come with it.

## Changes, incidents and evidence

A Project page shows its **changes** and **incidents**. With a CMDB in charge, `--file` opens the record there and keeps its number; without one, give the number a person opened elsewhere. An incident can name the change it was likely caused by, and the **change failure rate** is the share of linked changes that an incident was tied to; a Project that links nothing shows no rate rather than a good one. The delivery measures beside it (launches a week, lead time, time to restore) are the Project's Repositories' Insights over the last 90 days.

An **evidence pack** is what an auditor asks for one Project over one period (at most 400 days): the inventory, the Launches with their Clearances (approvals), the change records, the incidents, the dev access given on its Repositories, its entries in the audit log and the result of checking the audit log's hash chain. It also lists the role bindings that cover the Project. Every source is read to its end and the pack is written as it is read; the manifest, the last file, holds a SHA-256 of every file, and says per file whether it stopped at a limit (`truncated`) and whether the whole pack is `complete`. A change's approval is shown as what the person who recorded it wrote (*recorded by NAME*), not as a checked approval: the checked approvals are in the approvals file. It is for an administrator or the Project's owner, and holds only repositories the person who exports it may read.

```text
launchway inventory evidence payments --from 2026-07-01 --to 2026-09-30 --out q3.zip
```

## Reference

The routes are under [Projects as application services](../reference/http-api.md#squadrons-and-the-inventory); the commands under [launchway inventory](../reference/cli.md#launchway-inventory); every route has its MCP tool in [Interface parity](../reference/interface-parity.md).
