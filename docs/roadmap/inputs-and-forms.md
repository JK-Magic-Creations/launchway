# Inputs and forms

<p class="rm-crumbs"><a href="../roadmap.html">Roadmap</a> › Areas › Inputs and forms · <a href="../roadmap-list.html">as a list</a></p>

A person should almost never type what Launchway can offer. One typed input definition in the pipeline file becomes a form that offers real values, reacts to earlier answers, checks every value as you go, and is checked again on the server whoever sends it. <!-- roadmap-status --> **Status.** As of 28 November 2026, 5 milestone items name this page: 0 available, 2 in progress and 3 planned (what is already in the Available today list is counted there). <!-- /roadmap-status --> **In short:** typed inputs with a pattern, a minimum, a maximum, a default and a list of choices are **available today** (see the [pipeline reference](../reference/pipeline.md)), and run forms with options fetched from branches, tags, artifacts, Environments and lookups, fields that follow earlier answers and checks as you type are built in a first slice (see [run forms](../guide/run-forms.md)); options from earlier Flights and one form engine for every wizard are planned in [Milestone 1](milestone-1.md) and [Milestone 2](milestone-2.md).

## One definition, every way in

```mermaid
flowchart LR
  Def["inputs: in the pipeline file"] --> Eng["Form engine on the server"]
  Lvl["Variables and locks at each level"] --> Eng
  Src["Where options come from"] --> Eng
  Eng --> Web["Web form"]
  Eng --> Cli["Command-line prompts"]
  Eng --> Api["HTTP API and agent endpoint"]
  Web --> Chk{"One server check"}
  Cli --> Chk
  Api --> Chk
  Pat["Schedules and triggers"] --> Chk
  Chk -->|valid| S["Flight with typed values"]
  Chk -->|refused| Why["A message per field, with the fix"]
```

The definition is data, not a script in the browser. Options, defaults, which fields show and which values are allowed are worked out on the server from the definition and the answers so far, so the web form, the command line, the API, the agent endpoint, schedules and triggers all meet the same rules. A value a schedule or a trigger supplies is checked exactly like a person's, and a refusal is written down, never replaced by a silent default.

## Where the choices come from

```mermaid
flowchart TD
  Fixed["A fixed list in the file"] --> Form["The field offers values"]
  Own["Launchway's own objects:<br/>Environments, versions in Artifacts,<br/>branches, people, Runners"] --> Form
  Lookup["A lookup an operator defines,<br/>reached through the site agent"] --> Form
  Earlier["Outputs of an earlier Flight"] --> Form
  Form --> Narrow["Narrowed by earlier answers<br/>and by your own rights"]
```

Planned: when you start a release of the `storefront` Repository, the environment is already the one you used last, the version list shows the newest images in the artifacts with whether each passed its security scan, and choosing `prod` adds the fields a protected environment needs. Free text is the last resort, and when it is used it has a pattern, a plain message and a live check.

## The same forms everywhere

The form engine that starts a Flight (run) also asks for values halfway through, as a Clearance (approval) with fields, and draws every wizard in the product. The answers become typed values that later steps read, and the record says who gave them. A ready-made pipeline template can be offered as a job with a form, a schedule and a "may start" right, under the same Clearance and policies as everything else.

## What it will not do

A form cannot make a value true: a version that existed when you picked it is checked again when the Flight starts. Options are only as fresh as their source, so each list says when it was read. Secrets are picked by name and never shown or typed.

Go back to the [Roadmap](../public/roadmap.html).
