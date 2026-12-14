---
title: "Shared library"
level: architecture
status: next
question: "How are steps, shared libraries and templates published, pinned, upgraded and fetched?"
---

# Shared library

**In short.** A library version will be created only by a publishing Flight that validates, tests and scans the tagged commit; it is then stored once by digest and never changed. Pipelines will name an exact tag or commit, with no ranges, branches or lock files, and every Flight will record the digest it used. The updater will propose each upgrade as a pull request that changes one line and shows the plan difference for every consumer.

::: warning Planned
Nothing on this page is built. It is the specification that the library module is written against. Every invariant on it is planned, and a name in a code span is a planned spelling, not an identifier that exists in the repository.
:::

**Up:** [Shared library and extensions](../../concepts/next/library.md) · [Architecture](../index.md)  
**Down:** [Extensions](extensions.md) · [Pipeline definition](../pipelines/definition.md) · [Using the shared library](../../guide/library.md)

## Problem and scope

Teams repeat the same steps across thousands of pipelines. A **library** is a Git repository that holds steps, shared libraries and templates as one unit, reviewed like any code. A **template** is a contract: typed inputs and outputs, with tests beside it. A pipeline that uses a library must run the same thing every time, must not depend on the library's repository being reachable at run time, and must be upgraded by a change a person reviews.

In scope: the library repository, publishing by tag, pinning, upgrades, templates as contracts, custom steps, the native library and starters, and fetching. Out of scope: other ways to extend the platform ([Extensions](extensions.md)).

| Who | What they get |
|---|---|
| One developer | The native library with starters and supported tool images, used by name with an exact version; nothing to set up. |
| An enterprise | Its own library repository per Organization, published versions checked and tested, a catalog, required templates set by Organization rules, and upgrades proposed as pull requests with a preview across every pipeline. |

## Invariants

| Id | Property | Will be held by | Test that must fail it | Status |
|---|---|---|---|---|
| LIB-1 | A published version is immutable. Its content digest is recorded; its tag cannot move, be deleted or be published again. | Immutable tags in the library repository (GIT-5) and a unique version row. | Move the tag; publish the same tag again. | Planned |
| LIB-2 | Publishing runs the library's checks and the tests beside each template and step. A version whose checks fail is not published. | Publishing is a Flight whose success creates the version. | A failing template test leaves no version. | Planned |
| LIB-3 | A pipeline names an exact tag or a full commit. There is no range, no branch, no floating major version and no lock file. | PIPE-24. | `@v3` where `v3` is not a tag of one commit is refused. | Planned |
| LIB-4 | Every Flight records the digest of every library version it used. | Column on the Flight. | Read the Flight's record after a run. | Planned |
| LIB-5 | A template declares typed inputs and outputs. A use that passes a value of the wrong type, omits a required input or reads an undeclared output is refused at planning. | Planner check against the contract. | One case for each. | Planned |
| LIB-6 | A library version is fetched at most once per Station and once per Flight, from the platform's store, never from the library's Git repository and never per step. | STN-13. | Count downloads for a ten-step Flight. | Planned |
| LIB-7 | The native library uses the same format, the same publishing rules and the same pinning as an Organization's library. | One code path. | Publish a native version through the same Flight. | Planned |
| LIB-8 | An upgrade is proposed as a pull request that changes one version line, with a preview of the plan difference for every pipeline that uses the library. | The updater computes plans for both versions. | The preview lists every consumer. | Planned |
| LIB-9 | A custom step's declared outputs are enforced: a step that writes an undeclared output, or omits a declared one, fails as "broke its contract". | Station checks the outputs file. | Write an extra output. | Planned |
| LIB-10 | A library's content comes only from the platform's store or from the customer's own repository; nothing in a published version is fetched from a third party when it runs. | Publishing stores every file of the version. | Run with outside network refused. | Planned |

## Components

| Component | Planned path | Responsibility |
|---|---|---|
| Library module | `modules/library` | Libraries, versions, catalog, consumers, the updater. |
| Publishing | a Flight of the library repository | Checks, tests, then a stored version. |
| Planner | `modules/pipelines/plan` | Expands `uses` from stored versions. |
| Station cache | `cmd/station` | Content-addressed cache of versions. |

```mermaid
%% alt: A tag in the library repository starts a publishing Flight; on success the platform stores the version; pipelines pin it and Stations fetch it from the store.
flowchart LR
  REPO["library repository"]
  PUB["publishing Flight: checks and tests"]
  STORE["stored version, by digest"]
  PLAN["planner"]
  ST["Station cache"]
  REPO -- "tag v1.4.0" --> PUB
  PUB -- "passed: store" --> STORE
  STORE -- "templates at plan" --> PLAN
  STORE -- "files once per Station and Flight" --> ST
```

*Figure: after publishing, nothing reads the library's repository again; the stored, checked version is the only copy a Flight uses.*

## Mechanism

### Library repository

A library repository has a `library.yaml` that names the library, its description and the libraries it requires (each at an exact version), and folders for its parts:

| Folder | Holds |
|---|---|
| `templates/<name>.yaml` | Pipeline and step templates with their contracts. |
| `steps/<name>/step.yaml` | Custom steps with their manifests and code. |
| `shared/<name>/` | Shared scripts and files steps use. |
| `tests/` | Tests beside each template and step. |

An Organization may have several libraries. A repository's own `./steps/<name>` is a custom step of that repository, used without publishing.

### Publishing by tag

Pushing a tag that matches the version pattern starts a publishing Flight. It validates every template and manifest, runs the tests (template tests plan the template with given inputs and compare the plan; step tests run the step in its image with given inputs), scans the files, and on success stores the version with its digest (LIB-1, LIB-2). The catalog page lists versions, contracts, documentation and consumers.

### Pinning

`libraries.<name>.version` names an exact tag or full commit (LIB-3). The Flight records the digest (LIB-4). A library's own requirements are pinned the same way. Nothing floats, so a re-run runs the same library (PIPE-8).

### Upgrades

The updater watches new versions. For each repository that uses an older version it opens a pull request changing the one version line, with a preview of the plan difference for every pipeline that uses it (LIB-8). An "Updates" page lists pending upgrades with one Apply button, which opens that pull request. A library author can test a candidate version against every consumer before tagging it and see each plan difference, including a draft Flight of chosen consumers.

### Templates as contracts

A template file declares `template`, `description`, `inputs` (typed: `string`, `number`, `boolean`, `list`, `objects`, `environment`, `service`, `secret` reference, `output` of another step; with `default`, `options`, `fields`, `default_from`), `outputs` mapped from its steps, `containers` and `steps`. Within a template, a step or a list entry can be kept by a test on an input. A pipeline uses a template with `uses: <library>/<template>` and `with`, and adapts it with `skip` (drop stages), `extend` (add steps before or after a stage), `replace` (take a stage over), `stages` (per-stage resources and services). Expansion is bounded by depth and step count (PIPE-3). Contract violations are refused at planning (LIB-5). An Organization rule may require that a pipeline use a named template; the required template's stages cannot be skipped.

### Custom steps

A custom step is code in any language with a manifest: `step`, `contract` version, `description`, `image` or a supported toolchain, `command`, typed `inputs` (including secret references), typed `outputs`, `resources`, `timeout`, and permissions (`network` hosts, `write` paths). The Station runs it in a sandbox from its manifest: read-only file system except declared paths, no network unless hosts are listed. The runtime contract gives inputs as a file, takes outputs, results (summary, annotation, finding, test, mask, needs a person), artifacts and reports from files, and reads exit codes: pass, fail, failed but allowed, needs a person. Step kits for common languages and `launchway step test` help authors.

### Native library

The platform's own library uses the same format (LIB-7). It holds the checkout step, starters (pipelines for common languages and kinds of project: services, libraries, container images, charts, static sites, infrastructure, configuration management), step templates (build, test, lint, scan, secret scan, image build, deliver, infrastructure plan and apply), supported tool images, and custom steps such as license checks. Native features replace what people would otherwise script: checkout options, caches, test reports, scans, builds, Launches. Every image and file in it is pulled in, scanned, approved and stored by the platform (STN-14).

### Fetching

The planner reads templates from the stored version. The Station fetches a version's files once per Station by digest and places them for the Flight once, exposed to steps as library paths (LIB-6).

## Data model

```mermaid
%% alt: A library has versions by digest; Flights record the versions they used; upgrades are pull requests per consumer.
erDiagram
  LIBRARIES ||--o{ LIBRARY_VERSIONS : "published, immutable"
  LIBRARY_VERSIONS ||--o{ FLIGHT_LIBRARY_USES : "recorded per Flight"
  LIBRARIES ||--o{ CONSUMERS : "pipelines that pin it"
```

*Figure: consumers are known from pinned versions, so an upgrade preview reaches every pipeline that uses a library.*

| Planned table | Notes |
|---|---|
| `library.libraries` | `org_id`, `repository_id`, `name` |
| `library.versions` | `tag`, `commit`, `digest`, `object_id`, `published_at` |
| `library.consumers` | pipeline and pinned version |

## Failure modes

| Situation | What happens |
|---|---|
| Version not published | Planning refuses with `library_version_unknown`. |
| Tests fail at publishing | No version; the Flight shows the failing tests. |
| Contract mismatch | Planning refuses naming the input or output. |

## Limits

| Limit | Planned default |
|---|---|
| Libraries per pipeline | 10 |
| Template nesting | 4 |
| Expanded steps | 500 |
| Version size | 2 GiB; one file 256 MiB |

## Trade-offs

| Decision | Rejected | Why | Cost accepted |
|---|---|---|---|
| Exact versions, no lock file. | Ranges with a lock file. | A lock file is a second source of truth that drifts. | Every upgrade is a pull request. |
| Published copies stored by the platform. | Cloning the library at run time. | No run-time dependency on a repository; checked content only. | Publishing is a step authors must take. |
| One format for native and customer libraries. | A privileged native format. | Customers can read, copy and extend the native parts. | The native library obeys the same limits. |

## Verification

Not built. Planned: publishing tests, a pinning test across a moved tag, a fetch-count test, and a contract test per input type.

## Known limits

A public catalog shared between Organizations is not in the design; libraries are per Organization and the native library is shared.
