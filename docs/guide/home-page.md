# What the home shows, and why {#what-the-tower-shows-and-why}

Home answers one question: what should I look at? It is a grid of **widgets**, and each person arranges their own, starting from the default of their role. It does not show a list of everything that ever failed.

## The widgets

Each widget is one small file in the web source: a title, the one question it answers, the sizes it takes, the levels it is for, whether it follows the page's viewing, and how it reads and draws its rows. The page draws every widget from those files alone. The server's catalog is written from them (`internal/api/widgets.json`, kept equal by a test on each side) and served by `GET /api/v1/dashboard/widgets`, the CLI `launchway dashboard widgets` and the MCP tool `dashboard`, so the page, a script and an agent read the same catalog.

| Widget | What it shows |
| --- | --- |
| **Needs you** | What has failed or is stuck, one action each: **Re-run failed steps** on a failed Flight you may operate, otherwise **See why**. Clearances are not repeated here: they are in **Clearances waiting**. |
| **Clearances waiting** | The Clearances that wait for a decision, each with the evidence and **Clear** as its one button; **Hold** is in the row's menu (see [One tap](#one-tap)). |
| **Flights in the air** | Flights running or waiting for a Runner, with their progress and **Cancel** in the row's menu. |
| **Latest Launches** | The latest Launches with their environment and version, and **Roll back** in the row's menu where the server offers one. Not in any role's default: add it from the catalog. |
| **Delivery metrics** | The four DORA measures from [Insights](measuring-delivery.md): Launch frequency, lead time for changes, change failure rate and time to restore. Each is a big number with its measure, a rating (Elite, High, Medium or Low by the DORA bands), an arrow against the period before, and a note (the **i** button) on how it is measured. Choose 7, 30 or 90 days. Where there is nothing to measure it says **Not enough data yet**; time to restore says what it needs (change and incident records) when Launches failed but no restore is recorded. On Team lead and Administrator Homes by default, and on a Project's page. |
| **My Projects** | Your Projects (folders) with their health: how many Repositories, what needs a look, what runs, the latest result. Repositories in no Project are one line of their own. |
| **Security findings** | The findings of the latest Flight of each pipeline, by severity. |
| **Queue and Runners** | Flights waiting, and how many Runners answer. Hidden from people who may not see Runners. |
| **Open pull requests** | The pull requests that wait on you. |
| **Finished Flights** | Flights that finished lately and how each ended (succeeded, failed, canceled). |
| **Finish setting up** | The next setup step, for an administrator, until setup is done. |
| **My work items** | Your open work items, your work inbox and what agents did for you. Not in any role's default: add it from the catalog. |
| **Note**, **Pinned** | A note in Markdown, and a link to a filtered list. They are not in any default; add as many as you like and choose **Edit** on one to write its title, text or address. |

There used to be widgets for **Changes on their way** (the same thing as Flights in the air), **Failed Flights** (a filtered copy of Needs you, whose **Re-run failed steps** moved into it) and **One Repository** (use My Projects, or the Repository's own page). They are gone; a saved layout that still names one loses only that widget.

On **Needs you**, **Snooze a day** and **Set aside** are personal: they change nothing for anyone else, an entry returns by itself if something newer replaces it, and **Show set aside** brings it back. Setting an entry aside is written to the Audit log as a personal preference.

The page has one choice, in the title row, that every widget follows (the delivery measures are the team's, so under **Mine** they count **My Projects** and say so); choose **Mine** (Flights and Launches you started or wrote, and Clearances that wait on you: ones you may approve), **My Projects** (the Repositories of the Projects a role binding names you on; a role that covers every Repository, with no list of Repositories or only wildcards such as `*` or `*/*`, does not count, so an administrator's My Projects is their real memberships) or **Everything I can see**. Home starts at My Projects; a person in no Project is offered **Show everything I can see**. The choice and the period are kept for you. The commit author is something anyone can write into a commit, so **Mine** is a view and never a permission. The server does the narrowing, in the query, and only narrows: no choice shows more than your permissions allow.

## Customize

Choose **Customize** at the top of Home. Drag a widget to move it, or focus it and press the arrow keys (each widget also has **earlier** and **later** buttons). Choose a size (small, wide or full width), remove a widget, or **Add widget** to open the catalog. **Reset to my role's default** puts your Home back. **Done** ends customizing. Every change is kept on the server, so it follows you to every browser and device, and it changes nothing for anyone else.

The default depends on your role:

| Role | Default widgets | Starts on |
| --- | --- | --- |
| Developer | Needs you, Flights in the air, Clearances waiting, Open pull requests, Finished Flights, Finish setting up | Mine |
| Team lead | Needs you, Delivery metrics, My Projects, Security findings, Queue and Runners | My Projects |
| Approver | Clearances waiting, Needs you, Finished Flights | Mine |
| Administrator | Needs you, Queue and Runners, Security findings, Finish setting up, Delivery metrics, My Projects, Finished Flights | Everything I can see |

Your role is read from what Launchway already knows (never from what happens to be in a queue): an administrator is an Administrator, a person in a group whose name says lead or manager is a Team lead, a person who may not run anything and is in a group whose name says approver is an Approver, and everyone else is a Developer.

An administrator chooses **Arranging** in the Customize bar to change the default of a role the same way; a person who has not arranged their own Home sees the new default. The same is done with `launchway dashboard role set ROLE FILE`, `PUT /api/v1/dashboards/roles/{role}` and the MCP tool `dashboard` (action `set_role`). Every layout is checked before it is kept: known widgets only, each once, at most 24, with a size the widget supports. A saved layout also holds each widget's own settings (a note's text, a pinned address, and the choices below).

## Live

An open Home changes the moment something does, with no timer and no refresh. The page keeps one connection to `GET /api/v1/stream?notices=1` (server-sent events, so it works through the same proxy as the Flight page's live log). The server sends small notices: a Flight started, moved or ended, a Clearance began or stopped waiting, a Launch changed state. A notice carries no record, only which Flight and which Project; the page fetches again only the widgets that read that kind of thing, with your own rights. You are sent notices only for Projects you may read.

Each person may hold six of these connections (tabs) and a server 2,000; one beyond is answered `429` with `Retry-After`. If the connection drops the page reconnects after one second, then two, four and so on up to thirty, and reads again what it missed when it is back. When it cannot be had at all (an older server, a proxy that cuts it) the page falls back to reading every 15 to 30 seconds, as it did before.

## One tap

On **Clearances waiting** each Clearance shows who started it, when it expires, how many approvals it needs and how many it has, and what the Flight's tests and findings say. **Clear** answers it in one tap and is the row's one button; **Hold** is in the row's menu and asks first. On a protected environment **Clear** asks as well, because a tap on a phone is easy to make by mistake. They are the same calls as the Flight's page, so the same rules hold: only the people the Clearance names (or anyone with the operator role if it names none), not the person who started the Flight where the installation does not allow that, not twice, and not after the deadline. A button the server would refuse is off, and the reason is written under the row. A Clearance that needs two approvals records yours and waits for the second.

## Actions on cards

**Cancel** on a Flight in the air and **Re-run failed steps** on a failed one ask first (the second shows what runs again and what is reused, from the server's plan) and need the operator role on the Project; after a re-run a message offers **Undo**, which cancels the new Flight. **Roll back** on a Launch is the Launch page's own control, with its reason and its emergency path on a protected environment. Every action calls what the Flight or Launch page calls, so the server refuses what it would refuse there.

## Shared layouts

A person with the admin role on a Project (its owner or lead) chooses **Share with a project** in the Customize bar. Members who can read the Project then see **Use `<name>`** above their Home, and choose **Use a copy** (a layout of their own, changed by nobody else) or **Follow it** (they see the Project's layout, kept in sync, until they arrange their own, which ends following; **Stop following, keep what I see** keeps a copy). The same is done with `launchway dashboard shared share|show|unshare PROJECT`, `launchway dashboard use PROJECT [--follow]`, `launchway dashboard unfollow`, the routes under `/api/v1/projects/{name}/dashboard` and `/api/v1/me/dashboard/shared`, and the MCP tool `dashboard` (actions `share`, `shared`, `unshare`, `use`, `unfollow`). A shared layout may hold only widgets the whole Project can use.

## Make your own widgets

A widget is data. Choose **Add widget**, then **Make a widget…**, or use `launchway dashboard widget create FILE`, `POST /api/v1/dashboard/custom-widgets` or the MCP tool `dashboard` (action `custom_create`). A definition has a title, a **view** (list, number, chart, table or line of changes), the sizes it may take, a few settings (the words shown when there is nothing, a label for a number, a link), an **audience** and a **source**:

- **Audience**: only you; everyone in a Project (needs the admin role on it); or everyone (administrators).
- **A list from Launchway**: an entity (Flights, Launches, Clearances, findings or tests), a few named filters, an order and a number of rows, at most 50. The server checks every filter name and value, never reads without a bound, and answers with what *you* may see: pointing a widget at a Project you cannot read shows nothing, whoever made it.
- **An Insights measure**: one of the measures of [Insights](measuring-delivery.md) over 1 to 90 days, for everything you may see or one Project.
- **A step that runs code**: a lookup step of a Repository's pipeline, the same kind of step a form uses to make an option list. It runs on a Runner as a Flight of its own, writes a JSON list of rows (`value`, `label`, `description`), gets no secrets, and is held to the caps of form lookups (a few at once for a Repository, two for a person, one a second). Making the widget and refreshing it need the operator role on the Repository; people who only read see the last list made. No code runs in the browser or in the server.

Shipped widgets are customized, not copied: **Edit** on **Needs you**, **Flights in the air**, **Finished Flights** and **Latest Launches** lets you show them as a number and narrow them to one Project or branch.

## The same widgets at every level

Home is the widest level: everything you can see. A Project, an Application, one environment of an Application, a Repository and a Pipeline are narrower levels, and the same widgets work at each, showing more detail the narrower the level (the delivery metrics are the organization's on Home, a Project's on its page, and so on down to one environment's Launches). Each widget lists the levels it supports (`levels` in the catalog); `GET /api/v1/dashboard/widgets?level=project` lists what a level can hold. A layout is kept for a person at each level: `GET`, `PUT` and `DELETE /api/v1/me/dashboard?level=project&id=web`, `launchway dashboard show --level project --id web`, and the MCP tool `dashboard` with `level` and `level_id`. An administrator sets the default of a role at a level with `PUT /api/v1/dashboards/roles/{role}?level=project`. The Project's page uses its delivery metrics card today; the cards of the other levels join as their pages adopt the grid.

## Needs you

A failure is listed only when it still needs someone. The rule is the same on Home, in the count on Home in the sidebar, in the Flights list (**Needs attention**), in `launchway attention` and `launchway runs list --needs-attention`, and in the MCP tool `attention`.

1. Flights of one pipeline are grouped by where they came from: the pull request, or else the branch.
2. In each group the newest Flight that was not canceled decides.
3. If it is waiting to start or running, an older failure there is **superseded**: it is not listed. It shows in **Flights in the air** as "Retrying #412". Someone is already on it.
4. If it succeeded, the group is fine.
5. If it failed, the failure is listed when the group matters to you: the Flight's default branch, a `release/` or `hotfix/` branch, your own pull request or a Flight you started, or a pipeline you follow (a favorite). A failure on someone else's feature branch is not yours to chase.

Besides failures, **Needs you** lists a deployment that failed and was not followed by a successful one or by a return to the last good version, a decision that waits for someone, a Flight waiting to start for more than 15 minutes, and a Flight running for more than three times its pipeline's usual time (never less than 30 minutes) that is not paused for a decision. Each entry says **why it is here** and **what to do**.

## Flights in the air

The widget lists the Flights in progress: the pipeline, the step it is at, how long, and a bar for how many steps are done. A Flight that waits for a decision says so. It changes the moment a Flight starts, moves or ends (see [Live](#live)).

## Finding your way around

The areas are in a grouped sidebar on the left, in the order of a change's journey: Home, Projects, Repositories, Pipelines, Flights, Clearances (the number is how many wait on you), Launches and Artifacts; then **Plan and measure** (Work, Insights), **Operate** (Activity) and **Admin** (Library, Access, Settings). Learn, the person signed in with their role, and **Collapse** are at the bottom. **Collapse** folds the sidebar to icons, and the browser remembers the choice. Pages that are not built yet are not offered. On a phone the sidebar is a drawer that the menu button opens, and the bottom bar keeps Home, Flights, Clearances and Launches one tap away.

The top bar has the search (**Ctrl K**, **Cmd K** or **/**), the inbox, the theme and **Help**. **Help** opens the Assistant column with a short text about the page you are on. It is closed everywhere until you ask, and the browser remembers whether you left it open.

## Speed

Home makes one call for all of this, answered by the server from the last 14 days of Flights (at most 30,000 of them) and cached for a few seconds. With 5,000 pipelines and 200,000 Flights the rule takes about 120 ms on the server.
