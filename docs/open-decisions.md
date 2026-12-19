---
title: "Decisions"
level: frame
status: next
question: "Which design questions about pipelines and Git hosting were open, and what was decided for each?"
---

# Decisions

**Question.** Which design questions about pipelines and Git hosting were open, and what was decided for each?

Questions 1 to 15 below were DECIDED on 2026-12-13, question 16 on 2026-12-14, and questions 17 and 18 after that. The former recommendation of each is now the decision, and the design pages state it as part of the design. A page that depends on a question links here for the reasoning.

**Up:** [Roadmap](roadmap.md)  
**Down:** [Pipelines](architecture/pipelines/index.md) · [Git hosting](architecture/git/index.md) · [Device management](architecture/devices/index.md) · [Server roles and placement](architecture/server-roles.md)

## Questions that shaped the first pipeline slice

| # | Question | Options | Decision (2026-12-13) | Why |
|---|---|---|---|---|
| 1 | Where does a pipeline's definition live in the first slice? | In the repository from the start; or held by the platform first and moved to the repository later. | In the repository from the start. The first slice already clones a repository, so it reads the file at the commit being run. A pipeline whose image holds its code still keeps its file in a small repository. | Definitions live in Git and a browser edit is a commit; nothing has to be migrated later. |
| 2 | How does a Flight get the credential to clone and to push an image? | A value held by the platform; or a reference resolved on the Station. | A reference resolved on the Station, with a Kubernetes Secret in the Station's namespace as the first secret store and connected secret managers next. For repositories the platform hosts, the platform issues a run-only token. | Secret values stay with the customer. |
| 3 | Which images may a step use? | Only images the platform pulled in, scanned and stored; any image from a registry the Organization connected, pinned to a digest; any public image. | A connected registry, pinned to a digest, from the first slice; intake becomes the default once the platform's registry exists; never a floating public tag. | Intake-only delays the first slice; any public image runs code no one scanned by default. |

## Other questions

| # | Question | Options | Decision (2026-12-13) | Why |
|---|---|---|---|---|
| 4 | Does the whole "core done" list come before the first pipeline slice? | All of it first; or the hard prerequisites first and the rest alongside. | The hard prerequisites first (module interface, contract fields for modules, scoped permissions, Station claim and identity); the software graph's write path before the second slice; the rest alongside. | The graph, inventory, MCP server and API explorer do not block running a step. |
| 5 | What is the clone address, and is there a compatible API for another host's tools? | Addresses and an API compatible with another host's tools; or `/{organization}/{repository}.git` with no compatible API. | `/{organization}/{repository}.git`, with old addresses redirecting; no compatible API. | There are no outside users to keep compatible; a partial compatible API failed its own tests. |
| 6 | When are results written back to a commit on outside hosts, and when are outside results accepted? | Both at once; or write-back first. | Write-back of statuses, comments and releases in the connection from the start; accepting outside results as required checks with pull requests. | Write-back is part of a connection; required checks belong to the pull-request slice. |
| 7 | Is there one ledger entry per step attempt? | Per attempt; per Flight and security-relevant event only. | One entry per Flight start and finish and per security-relevant event (secret use, Clearance, Launch, cancel); step attempts in the module's own partitioned tables. | Per-attempt entries for the largest Organization reach the order of a billion rows a year. |
| 8 | Are forks and large files in? | In; or out. | Both in. | Both are part of the product; large files with locking were confirmed. |
| 9 | What does the clone step do by default? | Full clone; shallow. | Shallow by default for Flights, with full, sparse, submodules and large files as options. | A shallow clone transfers only the commits a Flight reads, and the options cover the rest. |
| 10 | Does sign-in use passkeys only, or also passwords with an authenticator? | Passkeys only; both. | Passkeys only, as the code being built already does. | Decided with the rest; one strong method keeps sign-in simple and phishing resistant. |
| 11 | May the hosted service charge for hosting and compute? | No charge; usage only. | Usage only (storage and Flight minutes), with every limit visible; every feature stays free to everyone. | Features are free; resources cost money to provide. |
| 12 | How many cells does the largest size need? | Decide from estimates; measure first. | Measure one cell once Stations exist, then set the number. | Estimates on paper disagree by an order of magnitude. |
| 13 | Is build egress control on by default? | Off; record every destination; allow-list. | Built into the Station; "record every destination" first, then "allow-list" once people have seen their own list. | An allow-list nobody has seen breaks builds; a record shows what a dependency reaches. |
| 14 | How do the pipeline and Git pages look? | The mock-ups' colors and a flat list; the existing colors and a finder. | Keep the existing icon and colors; a finder with Projects as folders, never one flat list of pipelines. | A flat list does not work with thousands of pipelines. |
| 15 | Where does this project's own gate judge run? | A dedicated runner host; a privileged pod. | A dedicated runner host. | A privileged pod gives a change under judgment too much reach. |

## Questions decided later

| # | Question | Options | Decision (2026-12-14) | Why |
|---|---|---|---|---|
| 16 | Where do the device management protocols run? | Inside the main server's devices module; or a separate server role, the device server (working name), with its own placement. | A separate device server that speaks the device management protocols of the mobile and desktop operating systems, is the only part devices talk to, holds the push credentials and the device certificate authority's keys, and scales on its own for millions of devices. The main server's devices module holds profiles, policies, assignments, compliance results, ledger entries and graph nodes. The default installation runs the device server beside the main server with no setup; a customer who must keep device keys on its side runs it there. The two roles never share credentials. It is one of the server roles of [Server roles and placement](architecture/server-roles.md), which states how a role server runs, joins, is placed and talks to the main server. See [Device management](architecture/devices/index.md#the-device-server). | An endpoint every device must reach from anywhere, very sensitive keys and check-in volume do not belong in the control plane; it is the same split as Git hosting's [Git servers](architecture/git/index.md#git-servers). Stations stay step runners, not device endpoints. |

## Decided after 2026-12-14

| # | Question | Options | Decision | Why |
|---|---|---|---|---|
| 17 | May the platform store a secret's ciphertext, though only a Station can open it? | References only, so the platform holds no secret bytes; or ciphertext the platform cannot open, held under the Organization's own key, with only Stations able to read it. | Ciphertext the platform cannot open counts as a reference. It may be stored, and only a Station opens it (decided 2026-12-19). | A person gets a vault in the product without the platform ever being able to read a value. |
| 18 | How does the platform scan images and packages for known vulnerabilities? | Fetch a scanner from outside each time it runs; or take the scanner in, check it, store it ourselves and run that copy. | The scanner is pulled in, checked, approved and stored by us before any run, like every other outside tool; no run fetches one. | It follows the rule that nothing is fetched from third parties while the platform works. |

## Open questions

No question is open. A new question is added here with the recommendation that the design pages are written against.

**Up:** [Roadmap](roadmap.md)
