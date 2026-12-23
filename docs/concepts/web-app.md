---
title: "Web application"
level: concepts
status: exists
question: "What does the web application show, and what can code in the page do?"
---

# Web application

**Question.** What does the web application show, and what can code in the page do?

**Up:** [Concepts](index.md)  
**Down:** [Web application](../architecture/web/index.md) · [Web security](../architecture/web/security.md)

The **web application** is the browser interface of the platform. It is a single-page application, built to static files, that talks to the server of its own installation over [the API](api.md) and to nothing else.

## What it is for

A person who runs software delivery needs one place to see the state of the platform and act on it. Every page shows what the server answers, and says so when the server does not answer or refuses. A page never shows data the server did not send.

## The model

- A **page** has an address, a title, and a place in the navigation if it has one. The pages are compiled into the application; pages of modules will be compiled in the same way.
- A visitor who is not signed in gets the front page, register, sign-in, the return from an identity provider, first run, joining and recovery, and nothing else. A signed-in page is open to whoever is signed in, or it is the **operator's**, or a **person's**. The operator is the person who runs the installation, signs in with a passkey, and belongs to no Organization. A person is a member of one or more Organizations and signs in to one of them, by its slug, with a passkey of their own or through an identity provider the Organization connected. The two sessions are two cookies, and neither stands for the other: one browser may hold both, as when the operator is also an Owner. A page that needs a session is shown only to a browser that has it; anyone else is taken to the matching sign-in and brought back after. The operator's pages and the Organization's pages sit in their own parts of the navigation.
- Every call to the server goes through one client generated from the API contract. An answer the server refuses becomes an error the page shows, with the request id that finds the request in the server's log.
- The application is shaped as a frame: a header, the navigation, and the content of the page. It has light and dark colors, works on a narrow screen, and every part of it can be reached by keyboard and read by a screen reader.

Today the application has:

- a front page that says what the platform does today and what is being built, and a register page that says Organizations are opened by invitation;
- a home page that shows the server's health, readiness and contract, and a page that lists the operations of this installation;
- the operator's first run with a code from the host, which on an installation with no Organization goes on to create the first one and hand it to its first Owner; sign-in with a passkey; and account (passkeys, sessions, and the way back in);
- the operator's Organizations: the list, a page at a time by state; creating one with its first Owner's invitation, which the operator accepts in the same browser as a second identity or gives to someone else; and each one's page, to suspend and resume it, issue its invitation again, show its Owners' member ids for a recovery code, and delete it once its slug is typed again;
- a person's way in: accepting an invitation (`/join`), signing in to an Organization by its slug, and recovering with a code from the host;
- inside an Organization: its [members](../guide/manage-members.md) and their roles, where an Owner invites people, gives roles and removes members; its [audit trail](trail-pages.md), for a member whose role reads it; and the person's account (passkeys, accounts linked at an identity provider, sessions, and the way back in); and, for an Owner, the [identity providers](../guide/connect-an-identity-provider.md) members may sign in through;
- the operator's [installation trail](trail-pages.md): the work done on the installation itself;
- the [API explorer](api-explorer.md): every operation of the contract the server serves, each at its own address, with a form that sends it with the browser's session;
- inside an Organization, a home page of the signed-in person, the list of repositories, the list of pipelines with their latest Flights, pages to add and remove SSH keys and deploy keys, and in-product lessons;
- a page for an unknown address, and a page shown in place of a page that failed.

A repository opens from the list. Its page reads the server: the name, who may read it and the HTTPS and SSH clone addresses with a button that copies each; the files of a branch, a tag or a commit, folders first, and a file's text with line numbers (a binary file, a file larger than the server shows, a link and a submodule are named in words and never drawn, and a file's text is never read as markup); the branches and tags, each with its last commit and, for a branch, how far it is from the default branch as the server counts it; and the commits of a ref or a path, a page at a time, each opening with its message and the files it changed. A repository with nothing pushed says how to push to it. There is no column for pipelines, tests, security or where a branch is live, until the server has operations to fill them.

The home page answers one question first: does anything need me? One sentence under its title says it from what was read ("One pipeline is failing and one run is running.", "Nothing needs you."). Under it stand the week in numbers: the runs of the last seven days with a small chart of what passed and failed each day, the share that passed and the typical time of a run (each set beside the week before only when both weeks were read whole), and how many Stations were seen in the last five minutes. Then come the pipelines that are failing, waiting or running, each with its run's steps as a small runway and the way to the run; the repositories changed last, with their last commit; the person's own runs; and, until every step is done, the steps to get started. Home reads the runs of at most six pipelines, and says so when there are more; a number that does not cover the whole week says so.

The list of pipelines puts each on one line: its name, where its file is, how its latest run stands and when, its last ten runs as bars (a taller bar took longer), and the next thing to do with the latest run (see why, watch it, open it). It filters by what fails, by what runs, by the person's own, and by words.

**Pull requests** is a tab of the repository. It lists the open ones (drafts marked), your own, the merged and the closed, newest first, a page at a time. The box above the list filters the rows already read; the server has no search of titles. A pull request has its title and description, its commits, the files it changes with each file's difference, the runs at its newest commit, both branches and, where the target branch has an owners file, the owners of what changed. While it is open its title and description can be edited, it can be marked ready or put back to draft, and closed; a closed one can be reopened. A change made by someone else meanwhile is not written over. Where it has no description, its overview shows the files it changes with their totals and how the runs at its newest commit stand; to keep the page quick it reads the runs of two pipelines there, and all of them under Runs. A new one is opened with + New, from a comparison of two branches, or with a commit saved from a page. Reviews and merging are not in the web app yet.

**+ New** on a repository adds a file or a pull request, or starts a pipeline for it. A text file of a branch can be edited or deleted from its view. Each is one commit, on the branch or on a new branch with a pull request, with the same rules as saving a pipeline file; a file's line endings are kept. Binary files, files larger than the server shows and files that mix line endings are changed with Git. A branch with no new file is made with Git.

A person whose role only reads is offered none of these changes, nor is anyone in an archived repository.

A pipeline opens from the list. Its page is one page, the same in every build. Under the name stand what the pipeline does in one sentence, read from its file, and how its last run went in words; a button starts a run for a caller who may (`can.run`: the role holds `pipelines.run`, the Organization is active and the pipeline is not archived), and the page says that a run takes the newest commit of the ref at the moment it starts. The ref is the default branch, or the branch or tag chosen beside the button or named by `?ref=` (an address that names no branch or tag of the repository is ignored, and the page says so). It has two tabs.

**Definition** is the pipeline's file at the chosen ref, shown as a runway, as the file, or as both at once, and all three are one text. A step is chosen on the runway or by putting the cursor in its lines; its name, commands, image, description, condition, time limit and what it waits for are changed beside it; steps are added, removed, moved and made to run together by buttons or by dragging; and every change can be undone and redone. A change rewrites only the lines of the step it is about, so comments and order stay as written. A change that would leave a file the page cannot read is not made. The server checks the text as it changes and its problems are shown at their lines. A file the runway cannot show stays editable as text, with the line and the reason. The changes are shown in words and line by line, and the file can be copied or downloaded. For a repository this server does not host, the page says where the file is and shows the runs.

**Save** commits the file from the page, and while there are changes it is the page's main button. A Viewer is offered no way to save. It asks for a commit message, filled in, and whether the commit goes on the branch that was read or on a new branch with a pull request. Saving is a push, so it needs the right to push, which today only Owners have; the rules of the branch apply, and the page shows the server's words when a rule or an archived repository refuses the commit. A file the server refuses is not offered for saving, and a tag cannot be saved to. The commit names the version of the file the page was opened from: a file someone else changed meanwhile is not written over. The page says so, shows their change, and then either keeps yours in a new commit over theirs or takes theirs. When no answer comes, pressing the button again sends the same request, which makes one commit only. After a commit the page links to it and to the pull request, and says which run it started, or why none started. Leaving the page with changes that are not saved asks first.

**Runs** lists the recent runs, newest first, each with its number, its state in words, who started it, the ref and commit and how long it took, with a filter by result and by ref over the runs read so far. While a run is going the page says how many of its steps are over. The runs, and the state of each pipeline on the screen in the list, are read again every few seconds while the page is open. While more pipelines can be loaded, the list says that its search and tabs cover only those loaded.

**+ New pipeline** on the list opens a page to choose a repository and a starting template and edit the file in the same editor. Changing the starting point after you have changed the text asks first. Where there are several pools of Stations it asks which one runs the pipeline. One button then commits the file under `.launchway/pipelines/` and makes the pipeline. If the commit is made and the pipeline is not, the page says so and offers only the second part. A push made before the pipeline existed, such as the commit of its own file, starts no run: the first run is started from the pipeline's page, or by the next push. Where the server does not say the repository's address, the page writes out the `launchway pipelines create-pipeline` command instead.

A run opens from that list. Its page reads the server and opens with how the run stands in one sentence (which step failed, with its exit code, or which one runs) and what comes next. Then come the steps in order on the runway with each one's state and how long it took, the log of the step chosen (the step that failed, or the one that runs, at first), who started it, and the ref and commit. A person who may start runs can cancel one that is open, with a reason if they give one; it says that it is being stopped until the Stations have stopped its steps. An open run of an archived pipeline, which starts no runs, can still be canceled. A run that ended can be run again at its own commit (every step, those that failed or were canceled, or from one step and what needs it), and the page first says what would run, what is taken over and why a step would get no secret. A new run at the same ref is offered beside it. A run says who canceled it and why, which run it repeats or was repeated as, and which newer run replaced it. A log is read as text in pieces of at most 64 KiB, the last piece first, with a button for the piece before; while its step runs the page asks again every few seconds, waits as long as the server asks when it says to slow down, and stops when the step ends, when the tab is hidden and when the page is left. A log is drawn as text lines only, terminal escapes are removed, and no more than a bounded number of lines are drawn at once. The run links to the pipeline file as it was at the run's commit. The run's artifacts are listed with a link to the server's own download, which the browser sends with its session.

The pages of one Project still need server operations the application does not call yet, so they exist only in development builds with sample data and are left out of a production build.

See [The operator's first run and account](../development/operator-account.md), [Create an Organization](../development/create-an-organization.md) and [First run of an Owner](../development/owner-first-run.md).

What the contract has no operation for, the application does not offer: renaming an Organization, searching the list, listing the Organizations a person is a member of (so there is no switcher between them), inviting a member beyond the first Owner, pending invitations, removing a member, and giving a sole Owner back their access, which only a command on the server's host does.

```mermaid
%% alt: The browser loads the static files and calls the server's API through one generated client; nothing else is reached.
flowchart LR
  B["browser"] -- "loads static files" --> W["page"]
  W -- "one generated client" --> S["server of the installation"]
  S -- "answer, or a problem with a request id" --> W
```

*Figure: the page reaches only the origin it came from.*

## Guarantees

| Guarantee | Condition | Held by |
|---|---|---|
| The page loads code, styles and images only from its own origin, runs no inline script or style and calls no other origin. | Holds when the server sends the content security policy, as the server of the repository does from `web/security-headers.json`. | [Web security invariants](../architecture/web/security.md#invariants) |
| A page shows only what the server answered; the bundle holds no invented data. | None. | [Web invariants](../architecture/web/index.md#invariants) |
| An error shows what went wrong in words, and the request id when the server gave one. | None. | [Web invariants](../architecture/web/index.md#invariants) |
| Every page has no accessibility violation that the automated check finds at level A or AA, and can be used by keyboard. | Automated checks do not find every violation. | [Web invariants](../architecture/web/index.md#invariants) |

## What it does not do

- It offers only what the contract has an operation for. An Organization has one way in for a member, its first Owner's invitation: until its Owners can invite others, accepting that invitation as the operator leaves nobody else a way to join, so the page asks first and says so.
- It knows a person's Organization, by its slug, from the session itself: no page asks which Organization it is, and a loaded-afresh page shows the same. The slug is typed in one place only, the sign-in page, which offers the one last used on the device.
- It does not decide who may do what. That is the server's answer; the page only asks and shows it.

## Go deeper

- Architecture: [web application](../architecture/web/index.md), [web security](../architecture/web/security.md).
- Internals: [web structure](../internals/web/structure.md).
- Development: [add a web page](../development/add-a-web-page.md), [web gates](../development/gates/web-gates.md).
