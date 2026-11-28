# Incidents {#incidents}

An incident is what went wrong, and which change probably caused it. Launchway opens one for you when a Launch fails its own check, lets you declare one, ties it to the change that likely caused it, and counts how long it took to put right. It is the other half of [Changes](changes.md): the change says what was launched, the incident says what it broke.

You do not have to set anything up.

## Where incidents come from {#sources}

| Source | What happens |
|---|---|
| A **verification** of a Launch fails | an incident opens for it, tied to that change |
| A **watch** after a Launch finds a fault | the same, and the change is marked as having caused an incident |
| A person **declares** one | `launchway incident declare --title "Checkout returns 500" --repository shop --environment production` |

An incident that a failed check opened is a **draft** at first, so that one noisy check does not become a page of incidents. It becomes real when a person confirms it (`launchway incident confirm ID`) or when a second signal agrees, such as a fault found by a watch for the same Launch. A draft is shown as one, and is left out of the time to restore.

## The likely cause {#cause}

When an incident is declared, Launchway looks at the changes launched to the same Repository in the same Environment before it opened, in the last week. Each gets a score: closer in time scores higher, and a change that already looked bad (a failed verification, a fault found, a rollback) scores higher still.

| Score | What it is | What happens |
|---|---|---|
| The incident was opened by that change's own verification or watch | full score | tied at once, and the page says why |
| **Strong**: the only change within two hours, and it scores high | "likely cause" | shown as the likely cause; one command confirms it |
| Weak, or two changes close together | candidates | listed, never tied by themselves |

A person confirms the link: `launchway incident link ID --change CHG`. The change is then marked as having caused an incident and counts as a failure in the change failure rate. An Organization that wants strong links confirmed without waiting turns on `auto_confirm_incidents` in its [change policy](changes.md#clearance); only a strong link is ever confirmed that way.

## Rolling back {#rollback}

When the change tied to an incident is what its Environment runs now, `launchway incident show ID` offers **Roll back** with what it would do: from this version back to the one before, and what that risks. `launchway incident rollback ID` starts it. It is a rollback like any other: it needs the operator role on the Environment, goes through the same checks, and the reason it records names the incident.

**It is never started by itself.** An incident alone never rolls anything back. The one automatic rollback is the one a pipeline's own rollback step does when its verification fails, which the team set up on purpose.

## The states, and the time to restore {#states}

An incident is **open**, **mitigated** (the harm has stopped, the fault is not gone) or **resolved**. `launchway incident mitigate ID` and `launchway incident resolve ID --note "rolled forward"` move it. The time from its opening to its resolution is its **time to restore**; the Project's page shows the mean and the median over the last 90 days (`restore` in `GET /api/v1/units/{name}/inventory`), and shows no figure, rather than a good one, while nothing has been resolved.

An incident someone typed in before this release, or one a CMDB gave, is the same record: the old incident links were copied into incidents when the database was upgraded.

## Who may do what {#access}

Anyone who may read a Repository sees its incidents. Declaring, confirming, linking, mitigating and resolving need the operator role on the Repository, or being the Project's owner or an administrator. A rollback needs the operator role on the Environment too. Every one is in the audit log.

`GET /api/v1/incidents`, `GET /api/v1/incidents/{id}` and the `list_incidents` and `get_incident` tools read; `declare_incident`, `confirm_incident`, `link_incident`, `mitigate_incident`, `resolve_incident` and `roll_back_incident` do the rest, with the same checks.
