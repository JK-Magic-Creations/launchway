# What the Tower shows, and why

Home answers one question: what should I look at? It is a grid of **widgets**, and each person arranges their own, starting from the default of their role. It does not show a list of everything that ever failed.

## The widgets

Each widget is one shared definition: a title, the sizes it takes, whether it has a scope switch, and the call it reads. The server serves the list (`GET /api/v1/dashboard/widgets`, the CLI `launchway dashboard widgets`, the MCP tool `dashboard`), so the page, a script and an agent read the same catalog.

| Widget | What it shows |
| --- | --- |
| **Needs you** | What waits on a decision or has failed, one action each (the rule below). |
| **Approvals waiting on me** | How many Clearances wait on you, the oldest, and the first ones with a way to review. |
| **Sorties in the air** | Sorties running or waiting for a Station, with their progress. |
| **Failed Sorties** | Failures that nothing newer is retrying. |
| **Changes on their way** | Always the three most relevant: those that wait on you, then the failed ones, then the furthest along. The header says "3 of N", and **View all** opens the Sorties list. |
| **Delivery metrics** | Launches a week, lead time and change failure rate, from [Insights](measuring-delivery.md). Hidden until there is a Launch to measure. |
| **My Squadrons** | Your Flights (codebase) with their health, by Squadron. |
| **Security findings** | The findings of the latest Sortie of each pipeline, by severity. |
| **Holding pattern and Stations** | Sorties waiting, and how many Stations answer. Hidden from people who may not see Stations. |
| **Open pull requests** | The pull requests that wait on you. |
| **Recent activity** | Sorties that finished lately. |
| **Finish setting up** | The next setup step, for an administrator, until setup is done. |
| **My work items** | Your open work items, your work inbox and what agents did for you. Not in any role's default: add it from the catalog. |
| **Note**, **Pinned**, **One Flight** | What you kept on the earlier Home: a note in Markdown, a link to a filtered list, the status of one Flight (codebase). They are not in any default; add as many as you like and choose **Edit** on one to write its text, address or Flight. They were moved into your own Home the first time you opened it. |

On **Needs you**, **Snooze a day** and **Set aside** are personal: they change nothing for anyone else, an entry returns by itself if something newer replaces it, and **Show set aside** brings it back. Setting an entry aside is written to the Logbook as a personal preference.

Where a widget has a scope switch, choose **Mine** (started by you, from your commits, or waiting on you), **My Squadrons** (the Flights (codebase) you are a member of, at any role) or **Everything I can see**. A scope only narrows a list: the server has already left out what you may not see, so no choice shows more than your permissions allow.

## Customize

Choose **Customize** at the top of Home. Drag a widget to move it, or focus it and press the arrow keys (each widget also has **earlier** and **later** buttons). Choose a size (small, wide or full width), remove a widget, or **Add widget** to open the catalog. **Reset to my role's default** puts your Home back. **Done** ends customizing. Every change is kept on the server, so it follows you to every browser and device, and it changes nothing for anyone else.

The default depends on your role:

| Role | Default widgets | Starts on |
| --- | --- | --- |
| Developer | Needs you, Sorties in the air, Failed Sorties, Clearances waiting on me, Changes on their way, Open pull requests, Recent activity, Finish setting up | Mine |
| Team lead | Needs you, Delivery metrics, My Squadrons, Changes on their way, Failed Sorties, Security findings, Holding pattern and Stations | My Squadrons |
| Approver | Clearances waiting on me, Needs you, Changes on their way, Recent activity | Mine |
| Administrator | Needs you, Holding pattern and Stations, Security findings, Finish setting up, Delivery metrics, My Squadrons, Recent activity | Everything I can see |

Your role is read from what Launchway already knows (never from what happens to be in a queue): an administrator is an Administrator, a person in a group whose name says lead or manager is a Team lead, a person who may not run anything and is in a group whose name says approver is an Approver, and everyone else is a Developer.

An administrator chooses **Arranging** in the Customize bar to change the default of a role the same way; a person who has not arranged their own Home sees the new default. The same is done with `launchway dashboard role set ROLE FILE`, `PUT /api/v1/dashboards/roles/{role}` and the MCP tool `dashboard` (action `set_role`). Every layout is checked before it is kept: known widgets only, each once, at most 24, with a size and a scope the widget supports. A saved layout also has a slot for each widget's own settings, which the shipped widgets do not use yet.

## Needs you

A failure is listed only when it still needs someone. The rule is the same on Home, in the count on Home in the sidebar, in the Sorties list (**Needs attention**), in `launchway attention` and `launchway runs list --needs-attention`, and in the MCP tool `attention`.

1. Sorties of one pipeline are grouped by where they came from: the pull request, or else the branch.
2. In each group the newest Sortie that was not canceled decides.
3. If it is waiting to start or running, an older failure there is **superseded**: it is not listed. It shows in **Sorties in the air** as "Retrying #412". Someone is already on it.
4. If it succeeded, the group is fine.
5. If it failed, the failure is listed when the group matters to you: the Flight's default branch, a `release/` or `hotfix/` branch, your own pull request or a Sortie you started, or a pipeline you follow (a favorite). A failure on someone else's feature branch is not yours to chase.

Besides failures, **Needs you** lists a deployment that failed and was not followed by a successful one or by a return to the last good version, a decision that waits for someone, a Sortie waiting to start for more than 15 minutes, and a Sortie running for more than three times its pipeline's usual time (never less than 30 minutes) that is not paused for a decision. Each entry says **why it is here** and **what to do**.

## Sorties in the air

The widget lists the Sorties in progress: the pipeline, the step it is at, how long, and a bar for how many steps are done. A Sortie that waits for a decision says so. The page asks again every ten seconds.

## Finding your way around

The areas are in a grouped sidebar on the left, in the order of a change's journey: Home, Squadrons, Repositories, Pipelines, Sorties, Clearances (the number is how many wait on you), Launches and the Depot; then **Plan and measure** (Work, Insights), **Operate** (Activity) and **Admin** (Library, Access, Settings). Learn, the person signed in with their role, and **Collapse** are at the bottom. **Collapse** folds the sidebar to icons, and the browser remembers the choice. Pages that are not built yet are not offered. On a phone the sidebar is a drawer that the menu button opens, and the bottom bar keeps Home, Sorties, Clearances and Launches one tap away.

The top bar has the search (**Ctrl K**, **Cmd K** or **/**), the inbox, the theme and **Help**. **Help** opens the Wingman column with a short text about the page you are on. It is closed everywhere until you ask, and the browser remembers whether you left it open.

## Speed

Home makes one call for all of this, answered by the server from the last 14 days of Sorties (at most 30,000 of them) and cached for a few seconds. With 5,000 pipelines and 200,000 Sorties the rule takes about 120 ms on the server.
