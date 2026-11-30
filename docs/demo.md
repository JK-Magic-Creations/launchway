# Try the demo

This page shows you how to run Launchway with demo data on your own machine in one command, and
walks through what you will see, screen by screen. It is for anyone who wants to look at Launchway
before installing it for a team.

> **Changing.** `make run` starts the single-program mode with an embedded database, which is for trying Launchway out and is being replaced. PostgreSQL is becoming the only supported database, and installation by a Helm chart on a Kubernetes cluster the only install of the server; see [Changed direction](public/roadmap.html#h-direction) on the roadmap and [Install on Kubernetes](howto/install-kubernetes.md). A Runner never needs Kubernetes.

> **Verified** on 2026-11-19 against commit f717337: `make all demo` in a fresh clone, then the server
> `make run` starts (`bin/launchway server --config examples/local.yaml`, on another port with
> `--listen`), a demo-app run that failed, was resumed, waited for approval and succeeded, and runs of
> demo-lib-app and demo-plain, with Podman on Linux; `scripts/docs-screenshots.sh` run twice from a
> fresh clone. **Not verified:** `make run` on port 8080 itself, Docker instead of Podman, macOS and
> Windows. The pictures on this page were made again on 2026-11-29 by `scripts/docs-screenshots.sh`
> from a build of the code at that date, on Linux with Podman.

## A hosted demo

There is no hosted demo yet. Until there is one, run the demo on your machine as below; it takes a
few minutes and needs no account anywhere.

<!-- Hosted demo: when the site configuration's demoUrl is set, link it here. -->

## What you need

- Go 1.27.4 or newer, Node 24 or newer with npm, and Git.
- Podman or Docker. Steps run in containers: `docker.io/library/alpine:3.22`,
  `docker.io/library/alpine:3.21` and `docker.io/library/redis:7-alpine`, pulled the first time.
- Network access the first time, for the npm packages, the Go modules and those images.
- Port 8080 free on 127.0.0.1.

## Run the demo

From a clone of the repository:

```sh
make run
```

`make run` does this:

1. Builds the web UI (`npm ci` and `npm run build` in `web/`) and the binary, `bin/launchway`.
2. Creates four small Git repositories next to your clone: `../launchway-demo` (the demo app),
   `../launchway-demo-library` (a [shared library](reference/pipeline.md) of templates, tagged
   `v1` and `v2`), `../launchway-demo-lib-app` (an app that uses the library) and
   `../launchway-demo-plain` (a repository with no pipeline file). An existing one is left alone.
3. Starts the server with `examples/local.yaml`, at **http://127.0.0.1:8080**. It keeps its data in
   an SQLite database in `launchway-data/` in your clone, and runs steps on a built-in runner.
4. Watches four Repositories: `demo-app`, `demo-lib-app`, `demo-plain` and Launchway itself.

There is no sign-in: the server listens only on 127.0.0.1, and every page says "No sign-in". Open
the address in a browser, then try these:

- **Repositories, demo-app, Start a Flight.** Pick `main`, keep the inputs and start it.
- **Watch it.** The steps appear as a graph and the logs stream in.
- **Resume it.** `smoke-test` fails on its first attempt on purpose. Press *Resume from smoke-test*:
  only that step and the ones after it run again.
- **Approve it.** The Flight then waits before `deploy-dev`. Open **Clearances** (a Clearance is an approval), and
  approve it.
- **Run the feature branch.** Start a run of `feature/new-button`: a unit test fails and the
  Security scan finds one more problem, shown as new.
- **Use the library.** Start a run of `demo-lib-app`: the library's `release` template is drawn as
  one group.

Stop the server with Ctrl+C. Everything is kept, so `make run` starts where you left off.

To use another port, build and create the repositories, then start the server yourself:

```sh
make all demo
./bin/launchway server --config examples/local.yaml --listen 127.0.0.1:8081
```

To remove the demo, delete what it made:

```sh
rm -rf launchway-data ../launchway-demo ../launchway-demo-library ../launchway-demo-lib-app ../launchway-demo-plain
```

> [!NOTE]
> A demo that runs only in containers, from the image `make image` builds, is not available yet.
> The image holds the server and Git but no shell or container runtime, so its built-in runner
> cannot run the demo's steps. To try Launchway in a cluster, see
> [Install on Kubernetes](howto/install-kubernetes.md).

## Screenshot tour

These screenshots come from a real server running the demo data of
`scripts/docs-screenshots.sh` (see [Make the screenshots again](#make-the-screenshots-again)). The
Repositories, people and addresses in them are made up.

A short silent recording of starting a Flight and watching it finish is in
[start-a-run.webm](public/images/tour/start-a-run.webm).

### Home

![Home for the user ana, on the Everything I can see view: one failed Flight needs her and two Clearances wait; below are the queue and Runners, security findings, a card for finishing setup, delivery measures and the list of finished Flights](images/tour/home-light.png)

What needs a person first, then the queue, security findings, delivery measures and the Flights that finished. The buttons above choose whose things Home shows: **Mine**, **My Projects** or **Everything I can see**. Open **Home** in the sidebar.

### Repositories

![The Repositories page: five repositories connected, a Hosted by Launchway section listing flight-api, a note that five Repositories are in no Project, filters, and a card for each repository such as demo-app and payments-api](images/tour/code-light.png)

Every repository the server watches or hosts, with its latest Flight, in cards or a table. Open **Repositories** in the sidebar.

### Pipelines

![The Pipelines page: five pipelines, two of them waiting, each with its branch, its latest commit, a row of dots for its recent Flights, how long the last one took and who started it](images/tour/pipelines-light.png)

One line for each pipeline: its latest Flight, the dots of its recent Flights and how long the last one took. Open
**Pipelines** in the sidebar.

### A pull request

![Pull request 1 of acme-flight/flight-api, Let travelers pick a seat: open, a line from Opened to Merge with checks 8 of 8 and the review needing one more approval, the latest Flight with its steps, and a box saying Cannot merge yet because it needs 1 more approval and 1 conversation is not resolved, above the list of passed checks](images/tour/pull-request-light.png)

A repository hosted by Launchway has pull requests, reviews and merge rules. The page says in one
sentence why a change cannot merge yet, and lists the checks the pipeline ran. Open a repository
from **Repositories**, then **Pull requests**.

### Start a Flight {#start-a-run}

![The dialog for starting a Flight on demo-app: a branch picker showing main and feature/new-button, the pipeline's inputs scan (a choice) and alpine (a list of values), and what will run](images/tour/start-run-light.png)

Choose a branch or tag, read straight from the repository, and fill in the pipeline's inputs.
Press **Start a Flight** on a repository's page.

### A run as it happens

![A running web-frontend Flight: the steps listed by stage, the e2e step repeated for chromium, firefox and webkit, and the firefox log streaming below](images/tour/run-live-light.png)

The steps are listed by stage, a repeated step shows one entry per value, and logs stream live. The **Graph** tab draws the same steps as a graph.
Open any Flight from **Activity**, then click a step.

### A failed Flight and Resume {#a-failed-run-and-resume}

![A failed demo-app Flight: What went wrong, smoke-test failed with exit code 1 and the last line it wrote, buttons to resume from the failed step or re-run, and below it the pipeline drawn as a graph with the failed step in red](images/tour/run-failed-light.png)

A failed Flight says which step failed, why, and the last lines it wrote. **Resume this Flight from the
failed step** runs only that step and the ones after it, at the same commit.

### Test results of a Flight {#test-results-of-a-run}

![The Tests tab of a failed web-frontend Flight: 22 tests, 19 passed, 2 failed, 1 skipped and 1 flaky, a bar of the shares, what changed against main (2 newly failing), downloads in four formats, and the failures below](images/tour/run-tests-light.png)

Every JUnit or `go test -json` report the steps wrote, with new failures and flaky tests marked.
Open a Flight's **Tests** tab.

### Test history of a Repository {#test-history-of-a-project}

![Tests and coverage of web-frontend: results Flight by Flight as stacked bars of passed, failed and skipped tests, and the time each Flight's tests took](images/tour/project-tests-light.png)

How a branch's results move over its recent Flights, with lists below of the tests that fail most, are flaky or are slowest.
Open a pipeline, then **Tests and coverage**.

### Security findings

![The Security tab of a demo-app Flight: the Security scan passed, the checks that ran with how many findings each made, and the findings listed with their severity, rule, file and line, each marked as already on the default branch](images/tour/run-security-light.png)

The checks that ran and their findings from any scanner that writes SARIF, by severity, compared with the branch's earlier Flights.
Open a Flight's **Security** tab.

### Artifacts {#artifacts}

![The artifacts tab of a demo-app run: an SBOM, a report from each compat step and the build's binary, each with its size and how long it is kept](images/tour/run-artifacts-light.png)

Files the steps kept, by step, with their size and how long they are kept, ready to download.
Open a Flight's **artifacts** tab.

### A shared library template

![A payments-api Flight: the steps of the platform library's release template framed as one group named release, with the template name and its five steps, drawn in stages](images/tour/library-run-light.png)

Steps that come from a library template are framed as one group, and the Flight records the
library's commit. Open a payments-api Flight from **Flights**.

### The library

![The Templates page of the Library: the templates that ship with Launchway, such as ansible-lint, build-only and container-image, each with a one-line description and how many inputs it takes](images/tour/library-light.png)

Ready-made parts of a pipeline kept in Git, each pinned by version, with typed inputs. Open
**Library**, then **Templates**.

### Learn

![The Learn hub: a search box, Start here and The concepts, and four paths to choose from: new to Launchway, writing pipelines, deploying and operating, and administering](images/tour/learn-light.png)

The documentation, inside the product and matching the release you run. Open **Learn** in the top
bar.

### Approvals

![The Clearances page with two Flights waiting: demo-app asking Deploy this build to dev? and payments-api asking Deploy this build?, each with its tests, findings, who started it and the time left, what happens if you approve or reject, a reason box and Approve and Reject buttons](images/tour/approvals-light.png)

Every Flight waiting for a person, with the question and how long is left. Open **Clearances** (a Clearance is an approval), then
approve or reject on the card.

### The pipeline editor

![The pipeline editor for demo-app with an unsaved change: a warning about a service started for nine steps, the YAML on the left and, on the right, Valid with 10 steps in 6 stages and the graph it makes](images/tour/editor-light.png)

Edit `.launchway/pipeline.yaml` from a branch, see the graph as you type, then **Run this draft** or
**Save…**. Press **Edit the pipeline** on a pipeline's page.

### Problems in the editor

![The pipeline editor with three problems listed by line, such as needs unit-test but there is no step with that name, and line 41 highlighted in the text](images/tour/editor-problems-light.png)

Mistakes are listed with their line and checked by the same code the server uses. Click a line
number to jump to it.

### Playground

![The Playground: a small pipeline in the editor on the left and, on the right, Valid with 5 steps in 4 stages and its graph](images/tour/playground-light.png)

Write any pipeline and see whether it is valid and the graph it becomes; nothing runs.
Open a pipeline and press **Try it without saving**, or **Pipelines**, then **Try a pipeline without saving**.

### Components

![The Components page searching for left-pad: two Repositories use it, web-frontend at 1.1.3 and demo-app at 1.3.0, with every Flight whose SBOM lists it](images/tour/components-light.png)

Find which Repositories and runs use a component, from the SBOMs the Flights made.
Open **Artifacts**, then **Components**.

### Policy

![The Policy page: two policies in report mode from the server's configuration, pinned-libraries and image-digests, their rules, recent verdicts of Flights, and the waivers section](images/tour/policy-light.png)

The policies in force, where they come from, and their recent verdicts; the demo's are in report
mode, so they warn but never block. Open **Settings**, then **Rules**.

### Audit log {#audit-trail}

![The audit log: one row per change, such as run.start, pull.create, git.push and config.put, with the time, who, their address, the outcome, the Repository or Flight it was on and a detail](images/tour/audit-light.png)

Every change made through the API, who made it and whether it was allowed. Admins open
**Settings**, then **Audit log**.

## Make the screenshots again

`scripts/docs-screenshots.sh` makes every picture on this page, and the ones in
`docs/public/images/landing/` that the README and the landing page show, from a fresh server:

```sh
scripts/docs-screenshots.sh
```

It runs `make all`, creates the demo repositories and a configuration in a temporary directory
(`scripts/docs/seed-demo.sh`), starts a server and a runner named `build-1` on 127.0.0.1:18160,
starts runs through the API, hosts a repository with a pull request, takes the screenshots with
Playwright at 1440x900 and device scale 2 in light mode (`--dark` adds dark mode), and hides the
server's path on this machine in what the pages show, makes them smaller, and stops the server and the runner. It needs what `make run` needs, plus
Python 3 with Pillow, and a Chromium for Playwright in `~/.cache/ms-playwright` (or set
`LAUNCHWAY_DOCS_CHROME`). With ffmpeg installed it also makes the recording. Set
`LAUNCHWAY_DOCS_PORT` to use another port, pass `--no-build` to use the binary you have, and
`--keep` to keep the temporary directory and its logs.

## What next

- [Write your first pipeline](tutorials/first-pipeline.md).
- [Install Launchway on your laptop](howto/install-laptop.md) or [on one server](howto/install-single-server.md).
- Read the [concepts](start/concepts.md) behind runs, steps and approvals.
