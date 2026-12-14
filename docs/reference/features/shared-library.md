---
title: "Feature ledger: Shared library"
level: reference
status: next
question: "Which capabilities of the original Launchway in shared library does the rebuild keep, improve or replace, and where is each specified?"
---

# Feature ledger: Shared library

**In short.** 85 capabilities of the original in this area: 68 kept, 17 improved, 0 replaced by another capability. Every row in this area is planned: specified, not built. A row does not describe working software. The outcomes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Library repository

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Libraries are ordinary Git repositories; one tag versions templates and scripts together | Kept | [Shared library: Library repository](../../architecture/library/index.md#library-repository) | Planned |
| Libraries fetched from the built-in Git host and from outside hosts | Kept | [Shared library: Library repository](../../architecture/library/index.md#library-repository) | Planned |
| Three shelves, reviewed publishing and rules across Organizations | Kept | [Shared library: Library repository](../../architecture/library/index.md#library-repository) | Planned |
| Sharing: anyone offers a library, pulled in through intake that scans, approves and stores an immutable copy | Kept | [Shared library: Library repository](../../architecture/library/index.md#library-repository) | Planned |
| List the shared libraries pipelines may use with the time of the last fetch, the platform's own library always first | Kept | [Shared library: Library repository](../../architecture/library/index.md#library-repository) | Planned |

### Publishing by tag

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Library release, validate and announce with version rules and update notices | Kept | [Shared library: Publishing by tag](../../architecture/library/index.md#publishing-by-tag) | Planned |
| Support level states who maintains a library, never who may use it | Kept | [Shared library: Publishing by tag](../../architecture/library/index.md#publishing-by-tag) | Planned |
| Intake scans pulled-in code for vulnerabilities, secrets, license, malware and conformance, then approves and stores it immutable | Kept | [Shared library: Publishing by tag](../../architecture/library/index.md#publishing-by-tag) | Planned |
| Community step-template catalog admitted through intake | Kept | [Shared library: Publishing by tag](../../architecture/library/index.md#publishing-by-tag) | Planned |
| In-product catalog of shared templates and steps with usage counts, and a catalog page | Kept | [Shared library: Publishing by tag](../../architecture/library/index.md#publishing-by-tag) | Planned |
| Federated public index of templates and custom steps | Kept | [Shared library: Publishing by tag](../../architecture/library/index.md#publishing-by-tag) | Planned |

### Pinning

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Library version is an exact Git tag or full commit, stored immutable, fingerprint recorded on every Flight, mismatch refused; no lock file | Improved: tags cannot move; exact pin only | [Shared library: Pinning](../../architecture/library/index.md#pinning) | Planned |
| Libraries are Git repositories on a server-allowed list named in a libraries block, never by URL; the platform library is implicit | Improved: allowed names only, no URLs | [Shared library: Pinning](../../architecture/library/index.md#pinning) | Planned |
| Library versions never re-resolved on resume | Kept | [Shared library: Pinning](../../architecture/library/index.md#pinning) | Planned |
| Signed-tag verification and version lines | Improved: pin exact tag or commit; tags cannot move | [Shared library: Pinning](../../architecture/library/index.md#pinning) | Planned |
| Signed and verified steps and pipelines checked against a policy, with a signing identity per Organization | Kept | [Shared library: Pinning](../../architecture/library/index.md#pinning) | Planned |
| Supply-chain trust for borrowed steps: signed-tag check and pin by digest | Kept | [Shared library: Pinning](../../architecture/library/index.md#pinning) | Planned |
| Everything external pinned by digest | Improved: exact tag or commit, no lock file | [Shared library: Pinning](../../architecture/library/index.md#pinning) | Planned |
| Libraries require libraries by tag or full commit, never a branch; a library cannot use a library it does not require or require in a circle | Kept | [Shared library: Pinning](../../architecture/library/index.md#pinning) | Planned |

### Upgrades

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Try a library change on real consumers in waves with a halt, with upgrade proposals and an Updates page | Improved: upgrade is a one-line pull request with preview | [Shared library: Upgrades](../../architecture/library/index.md#upgrades) | Planned |
| Run a pipeline with a library at another branch or commit to test before release | Improved: tried on real consumers; override no one reviewed refused for protected refs | [Shared library: Upgrades](../../architecture/library/index.md#upgrades) | Planned |
| List steps and templates with versions, what changed, who uses them and an update on offer | Improved: update notices for templates too | [Shared library: Upgrades](../../architecture/library/index.md#upgrades) | Planned |
| Template catalog and deprecation notices | Kept | [Shared library: Upgrades](../../architecture/library/index.md#upgrades) | Planned |

### Templates as contracts

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Templates list and template page with tabs Overview, Interface with inputs and outputs, Versions and Used by | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| List a library's templates at a version with their parameters and outputs | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Template file with a name matching the file, description, parameters, containers, steps and outputs | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Template parameter types: string, number, boolean, list, objects, environment, service, secret reference and step output, with options | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Derived parameter defaults with format, non-empty and override | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Parameter taken from a variable; objects parameter with allowed fields; a file whose parameter is a locked variable is refused | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Object parameters as lists of records feeding loops and entries | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Parameter value formats, conditional list entries, per-entry fan-out and list parameters spliced into pattern lists | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Template step switch on a parameter being equal, in a set, empty or all | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Use step with parameter values (scalars, input references, loop values, output references), capped; keys outside a closed set are refused | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Template outputs exposed to steps that need the using step | Improved: typed outputs | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Template as a contract with typed outputs, fixed steps, examples, tests and a contract-diff check | Improved: typed inputs and outputs; nesting and size caps checked first | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Adapt a template use by skip, extend before or after, replace a stage and per-stage resource and service overrides | Improved: change and add keys replace them | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Change and add keys and fixed steps modify a template in set ways, replacing a template's steps as a set | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Eject a template; explain with per-line origin and a resolved view | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Required templates and fixed steps, with a page showing what comes from above | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Templates nest to a visible cap and expand to a capped step count, with library count and step id limits; a template authorizes nothing | Improved: every limit a visible setting; size counted before expansion | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Local templates referenced by relative path | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Deploy, verify, rollback and rollout steps allowed inside library templates | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Templates take secret references, marked as such | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |
| Whole-library pipeline applied to many repositories | Kept | [Shared library: Templates as contracts](../../architecture/library/index.md#templates-as-contracts) | Planned |

### Custom steps

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Custom steps in any language: a directory in Git with a manifest, typed contract and test kit | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Custom step manifest: name, contract version, description, image or toolchain, command, resources and timeout | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Custom step typed inputs including secret references and records, with defaults, options and bounds | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Custom step declared outputs enforced after the step | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Custom step declares permissions for network hosts, writable workspace paths and secrets, read-only otherwise | Improved: enforced by name on every executor | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Custom step runtime contract: inputs and outputs files, results lines for summary, annotation, finding, test, mask and needs-a-person, artifacts, reports and workspace facts | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Custom step exit codes: pass, fail, failed-but-allowed as pass with warning, needs a person with a question, crash | Improved: needs a person is a waiting state that pauses the Flight and shows who must act | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Step kits in common languages, including TypeScript, with matching test vectors | Improved: TypeScript kit added | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Step SDKs in common languages with a protocol spec | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Step manifest synthesized into a template for custom steps | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Custom steps of the same repository referenced by relative path | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Custom steps can repeat over records, declare resources, carry permissions and be required from libraries, but cannot take services | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Create a new step, test and validate it from the command line, running like a Station | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Step test runs a step in its image with no network and a read-only workspace and checks output types | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Step validate compares a contract against a Git ref, including permission widening | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Test commands for templates, libraries and any step, with snapshot tests of template output | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Custom steps list: each custom step of a library at a version with typed inputs, outputs and what it may do | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Custom step page: manifest, tagged versions, what each version changed in inputs, outputs and permissions, and which Repositories use it | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Warning when the newest step version widens permissions | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Each Flight records the library, commit, manifest digest and requested permissions of every custom step it used | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |
| Share a custom step; write-your-own-step wizard | Kept | [Shared library: Custom steps](../../architecture/library/index.md#custom-steps) | Planned |

### Native library

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Platform library in the same format as user libraries, released on its own track separate from the server and Stations, with release notes | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Built-in library implicit with no declaration | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Delivery features are steps in the platform library | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Built-in starters for common languages and delivery shapes, recipes, flight plans and best-practice repository files, versioned with the release | Improved: own release track | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Ready flight-plan templates for common languages, containers, charts, infrastructure and static sites | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Step templates for build, check, test, scan, deliver and infrastructure | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Shipped custom steps for license collection and secret scanning | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Starters page with search and kind filter, inputs, example file and a what-it-runs graph | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Use-this saves a starter on a branch with a pull request link | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Starter detection proposing a pipeline for a repository without one | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Starters used only when they match the server's plan release | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Two-step beginner pipeline text | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| First green Flight with no setup | Improved: starters give a first green Flight with no setup | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Hardened default pipelines per language from an init command | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Built-in starter library whose own files produce no findings | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Worked examples for local runs, caches, release flows, service templates, rollout and monorepo pipelines, signed image build, deploy tutorial and agent steps | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |
| Branch-strategy templates and a branching-pattern recommender when a repository is created | Kept | [Shared library: Native library](../../architecture/library/index.md#native-library) | Planned |

### Fetching

| Capability | Outcome | Specified in | Status |
|---|---|---|---|
| Library fetched once per Station and once per Flight, never once per step, and mounted read-only | Kept | [Shared library: Fetching](../../architecture/library/index.md#fetching) | Planned |
| Library mirror cache on the Station keyed per Organization | Improved: never shared across Organizations | [Shared library: Fetching](../../architecture/library/index.md#fetching) | Planned |
| Platform library files mounted read-only in the step with a hash that must match or the Station refuses | Kept | [Shared library: Fetching](../../architecture/library/index.md#fetching) | Planned |
