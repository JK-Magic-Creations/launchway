# Starters: the library {#starters-the-hangar}

Pipelines that ship with Launchway, so that most repositories need a pipeline file of a few lines, or none.

The **library** (template library) is the library that comes inside Launchway; what is in it are the **starters**. It needs no registration and no version: it is the release's own, so
the server and every runner of the same release hold identical files. A pipeline uses a starter as `launchway/<name>`:

```yaml
pipeline: shop-api
steps:
  ci:
    uses: launchway/go-service
```

That is a whole pipeline: it checks the format, vets, tests with a report and a coverage profile, builds, scans the
dependencies and the files for secrets, and builds, scans, signs and (when you say where) pushes the image from the
`Dockerfile`. **Library → Starters** in the interface lists every starter with its inputs, an example file and what it runs, and
adds the file to a repository as a pull request. `launchway validate --resolved` prints the same list of steps for your file,
and `launchway templates list launchway` prints the inputs.

There are two kinds, both used with `uses:`:

- **Pipeline templates** are whole pipelines for a kind of repository. Most files use only one.
- **Step templates** (step templates) are single building blocks, for a pipeline you write yourself, such as `image-build` and `deliver`.


## A file of two lines

A file that is only one pipeline template needs no `steps:`, no name and no triggers:

```yaml
uses: launchway/python-service
with: { port: 8001 }
```

It stands for a pipeline named `ci` that runs on pushes to `main` and on pull requests (a change that touches only `docs/**` or Markdown is skipped), cancelling older Flights (runs). What the file writes itself (`pipeline`, `on`, `supersede`, `containers`) is kept. `launchway validate FILE --resolved` shows every step it makes.

## What a service pipeline template runs, and what blocks {#what-a-service-flight-plan-runs-and-what-blocks}

`go-service`, `python-service` and `node-app` run, by default: a format and style check, the unit tests with a parsed report and coverage, an audit of the dependencies for known vulnerabilities, static analysis where a free tool exists (`bandit` for Python, `staticcheck` for Go), a list of the dependencies' licenses, a secret scan, the build, and the image: built, scanned, with its bill of materials, signed, and pushed when the Repository has environments to deliver to. Provenance and signing use what the runner has configured. Coming: findings of the analysis in the Security tab, a coverage floor from the base branch.

Safeguards are on, and the team is in charge of each:

| Finding | By default | Input |
|---|---|---|
| A failed test | blocks | |
| A high or critical vulnerability in a dependency or the image | blocks | `audit_mode: report`, `scan_mode: report` |
| High severity static analysis (bandit) | blocks | `analysis_mode: report` |
| Style and formatting | advice (printed, never fails) | `lint_mode: enforce` |
| Coverage | advice | `coverage_minimum: 80` blocks below it |
| A license on your deny list | blocks | `license_deny: [GPL-3.0]` (empty: only listed) |

## Delivery

When the Repository has environments (in the server's configuration, in the order they are listed), the pipeline templates for services that ship an image deliver to **each of them, in that order**, after the image is built, from `main`. The environment's own setting decides where a person is asked first: a **protected** environment gets a Clearance step. Then, for each environment: the **launch (deploy)** (a commit of the image's tag and digest to the GitOps repository that Argo CD applies), a **health proof** (the launch runner calls `http://<workload>.<namespace>.svc.cluster.local:<port><health_path>` for a **watch period**, 5 minutes by default), and an automatic **roll back** (the deployment is reverted) if the launch or the proof fails. The next environment starts only after the one before has been proven. People are told by the server's notification rules: `approval.requested` when a decision waits, `deployment.failed` and `deployment.rolled_back` when it goes wrong.

Everything the delivery needs is worked out, and each value can be changed:

| Value | Worked out as | Change it |
|---|---|---|
| The service's name | the Repository's name | `service` |
| The image | `<image_namespace>/<service>` | `image_repository`, or set the variable `image_namespace` once |
| The Argo CD application | `<service>-<environment>` | `overrides: [prod.application=shop]` |
| The file in the GitOps repository | `apps/<application>/base.yaml` | `overrides: [prod.manifest=...]` |
| The namespace, the workload | `<service>-<environment>`, `<service>` | `overrides: [prod.namespace=...]`, `prod.workload` |
| The health address | the workload's service on `port` (8080) and `health_path` (`/healthz`) | `port`, `health_path`, `overrides: [prod.health_url=...]` |
| How it is written | the image's references in the manifest | `method: helm-values` sets `image.tag` and `image.digest` in a values file |
| An Argo Rollouts canary | off | `overrides: [prod.rollout=true]` |
| No proof, no decision for one environment | on | `overrides: [dev.verify=false, prod.approve=false]` |
| Which environments | the Repository's | `deliver: [staging, prod]`, or `deliver: []` for none |
| The watch period | 5 minutes | `verify_for: 10m` |

The Repository's name, environments and protection reach the pipeline template as variables (`launchway_project`, `launchway_environments`, `launchway_protected`), so the Flight records them like any variable it used. Values that are the same for many Repositories are variables too: `image_namespace`, `registry`, `gitops_repo`, `gitops_branch`, `health_source`, `health_path` and `delivery_overrides` can be set once at a level. Plain Kubernetes manifests and Helm values are what the launch step writes today; a chart repository and other deploy methods are coming.

## Switching stages off, adding steps and taking stages over

Three patterns, in order of how often you need them:

```yaml
uses: launchway/python-service
with: { port: 8001, coverage_minimum: 80, lint_mode: enforce }   # the common knobs are inputs
skip: [licenses, analysis]                                        # leave stages out, by name
extend:                                                           # add steps next to a stage
  - after: test
    steps:
      docs: { image: alpine:3.22, run: ./check-docs.sh }
replace:                                                          # take a stage over wholesale
  check: { image: python:3.13, run: ruff check . }
```

The stages are the step names in the pipeline template's list (`launchway templates list launchway` and the gallery show them). A misspelled stage is refused with the stages there are. Steps that need a skipped stage need what it needed; steps added `after` a stage are waited for by what waited for it. See [Changing what a template runs](../reference/pipeline.md#changing-what-a-template-runs).

## A repository with no pipeline file

A level can let a repository with no `.launchway/pipeline.yaml` run the pipeline template that fits what it holds:

```yaml
# launchway config set organisation default -f organisation.yaml
default_pipeline:
  detect: true
```

(or `pipeline: { detect: true }` on one Repository in the server's configuration). At each commit without a file the server looks at the
repository's top level (`go.mod`, `pyproject.toml`, `package.json`, `pom.xml`, `build.gradle`, `Chart.yaml`, a
`Dockerfile`, an `index.html`), chooses a pipeline template, and reads the versions it names (the Go version in `go.mod`, `.python-version`,
`.nvmrc`, the Java release in `pom.xml`). A repository where nothing matches has no pipeline, as before: nothing is guessed.
It is off until you turn it on, because it changes what a repository with no file does.

The Flight page says it plainly: **No pipeline file: using `launchway/go-service` because `go.mod` was found (and a Dockerfile)**,
with a button, *Add this file to the repository*, that saves the text on a new branch for a pull request, so that the file
becomes the repository's own and can be changed. A file in the repository always wins.

From the command line, `launchway init` proposes the same file for the directory you are in (and `--write` saves it).

## Pipeline templates {#flight-plans}

Each pipeline template has the same shape: look at the repository's own files for the tool and its version, restore and save the
dependency cache under a key made of the lock file and the tool version, check, test, build, and the image when there is a
`Dockerfile`. Every input has a default, so `uses: launchway/<name>` alone runs.

| Pipeline template | For | What it runs |
|---|---|---|
| `go-service` | A Go program with a `Dockerfile` | `gofmt` and `go vet`; `go test -json` with a Tests report and a coverage profile; `go build`; `govulncheck`; secret scan; the image |
| `go-library` | A Go module that is not launched | the same without the image, with the tests repeated for each Go version in `test_versions` |
| `python-service` | A Python program with a `Dockerfile` | dependencies by `uv.lock` (uv), `poetry.lock` (Poetry), `pdm.lock` (PDM) or `requirements*.txt` and `pyproject.toml` (pip), installed into one virtual Python environment that the tools of the later steps (`pytest`, `pytest-cov`, `ruff`) are added to and run from, whichever manager made it; `ruff`; `pytest` with a JUnit report and a Cobertura coverage report (`pytest-cov` is installed for the step and the options reach pytest through `PYTEST_ADDOPTS`, so a `test_command` of your own gets them too); secret scan; a dependency audit (`pip-audit`) of the packages the manager installed, never of the image's own `pip`, with the step's log saying what was audited; the image |
| `python-library` | A Python package | the same, tested on each version in `test_versions`, and a wheel built |
| `node-app` | A Node or TypeScript program with a `Dockerfile` | install by `pnpm-lock.yaml`, `yarn.lock` or `package-lock.json`; the `lint`, `format:check` and `typecheck` scripts the package defines (and `tsc --noEmit` for TypeScript); tests with a Tests and a Coverage report for jest, vitest, mocha and `node --test` (the reporter and the coverage tool are installed for the step, at pinned versions, and added to your `test_command` too; the repository lists nothing); the `build` script; secret scan; the image |
| `node-library` | An npm package | the same, tested on each version in `test_versions` |
| `java-maven` | A Maven build | `mvn verify` (or `./mvnw`) with the Surefire and Failsafe results in Tests and JaCoCo in Coverage; the jars kept; secret scan; the image when `image: true` |
| `java-gradle` | A Gradle build | `gradle build` (or `./gradlew`) with the test results and JaCoCo; the jars kept; secret scan; the image when `image: true` |
| `container-image` | A repository whose product is an image | secret scan; build, scan, bill of materials, sign and push |
| `static-site` | HTML, written by hand or built by a command | the build command if you give one; checks for `index.html` and for links to files that are not there; the pages kept as the artifacts `site` |
| `helm-chart` | A Helm chart | `helm lint --strict`, `helm template`, `helm package` (kept as the artifacts `chart`); secret scan |
| `build-only` | Anything that only has to build | the build of the `language` you name, kept as the artifacts `build` |
| `library-only` | Anything that is only checked | the checks and tests of the `language` you name, with their reports; no build, no image |

### The image

Pipeline templates with a `Dockerfile` build the image on the branch named by `image_branch` (default `main`), scan it, write its
software bill of materials and sign it, **and push it only when `push: true`**. The artifacts (registry) is `registry` (default `launchway`, the [built-in artifacts](registry.md) of this server, which names an
image under the Repository; or a name your runners' configuration lists). The built-in artifacts needs sign-in, so on a server with sign-in off the pipeline templates do not default to it: they push to the artifacts (registry) the server names in `registry.fallback`, or to the one the variable `registry` names, and with neither they do not push, and the Flight's variables say why (`launchway_pushing`) and the repository `image_repository`:

```yaml
steps:
  ci:
    uses: launchway/go-service
    with: { push: true, image_repository: team/shop, scan_mode: enforce }
```

Pull-request and draft runs never push. Launching, verifying and rolling back are not part of the pipeline templates yet; add them
with the delivery templates of your own library, after `ci` (`needs: ci`). **Coming:** the same steps built in, for a Repository
that has an environment configured, asking for approval where the environment is protected.

### Versions

The tool's version is an input (`go_version`, `python_version`, `node_version`, `java_version`) that sets the image the steps run in.
Detection reads the repository's own file and writes it into the file `launchway init` proposes. Go fetches the newer toolchain
a `go.mod` asks for, and the Node step warns when `.nvmrc` names another major version. The cache key always includes the version
as well as the lock files, so a new version starts a new cache.

### Matrix

The library pipeline templates take a list: `test_versions: ["1.26", "1.27"]` runs the tests once for each, as `test[go=1.26]` and
`test[go=1.27]`, each with its own log, cache and test report. They do not stop each other when one fails (`fail_fast: false`: a
library wants every version's answer). See [Repeating a step over lists](pipelines.md#repeating-a-step-over-lists).

### A database beside the tests

A service container beside the steps is written in your own file, and the test settings pass its address in `test_env`:

```yaml
containers:
  db: { image: docker.io/library/postgres:17, service: true, env: { POSTGRES_PASSWORD: test }, ready: { tcp: 5432 } }
steps:
  ci:
    uses: launchway/python-service
    with:
      test_env: "DATABASE_URL=postgresql://postgres:test@localhost:5432/postgres"
```

## Step templates

| Step template | One step that |
|---|---|
| `go-check`, `go-test`, `go-build` | formats and vets, tests with reports, builds Go |
| `python-check`, `python-test` | installs and lints, installs and tests Python |
| `node-check`, `node-test`, `node-build` | installs and checks, tests, builds Node |
| `maven-verify`, `gradle-build` | builds and tests Java |
| `helm-check` | lints, renders and packages a chart |
| `site-check` | builds and checks a static site |
| `secret-scan` | looks for private keys and provider tokens in the files |
| `image-build` | tags from the commit, builds, scans, signs, pushes (two steps; outputs `tag`, `digest`, `image`) |
| `collect-docs` | keeps a folder of documentation as the artifacts `docs` |

Assembled in a pipeline, they are the building blocks of a custom shape:

```yaml
pipeline: shop
steps:
  test: { uses: launchway/go-test, with: { race: true } }
  scan: { uses: launchway/secret-scan }
  image: { needs: [test, scan], uses: launchway/image-build, with: { image_repository: team/shop, push: true } }
```

**Coming:** separate cache steps are not needed, because a step carries its cache; publishing documentation to a site and notifying
from a step wait for the notification work.

## Changing a starter

- **Any input** is overridden with `with:`; the gallery lists them all with their defaults.
- **Test results and coverage** come with the test step, also when you set `test_command`. When the command is not one of the test tools the step knows (jest, vitest, mocha, `node --test` and pytest), it is carried out unchanged and the step's log shows a boxed notice that the tests ran but no report was produced, with the one line to add; the Tests page points to it. `coverage: false` turns coverage off.
- **Static analysis** (`analysis`, Python) reads the Repository's own source, never the virtual environment, installed packages, build output or vendored code. It records every finding of medium severity or worse as a finding in the backlog, and fails only at `analysis_severity` and `analysis_confidence` (both `high` by default); `analysis_paths` and `analysis_exclude` choose where it reads.
- **Timeouts.** The steps that test, audit and analyze have a timeout of their own (30 minutes for tests, 10 to 20 for the rest), not the default hour. When one is reached the log and the Flight (run) say so, and add the usual cause: a step that lasted that long with little output is usually waiting (for a connection the network policy drops, for a lock, for input). The Flight's page also says so when a running step has printed nothing for five minutes.
- **A command** is replaced with `test_command`, `lint_command`, `install_command` or `build_command`.
- **A starter of your own** replaces a built-in one by living in a library you list: write `uses: platform/go-service`. The name
  `launchway` is reserved for the built-in library, so a server's library cannot take it.
- **The scripts** are files in the library (`scripts/`), each unit-tested (`tests/run.sh`), so reading what a step does is
  reading a short script, never a string inside a template.

## How it is kept

The files are embedded in Launchway and written into the workspace at `.launchway/lib/launchway/` for each Flight, like any library.
A Flight records the library at a content hash where a Git library has a commit. A runner of another release refuses the Flight and
says to update it, rather than run scripts the server did not plan with. Each pipeline template is run for real against a tiny
repository of its language in the Repository's tests (a toolchain a machine lacks is skipped, with the reason).

## What is not built yet

- Launch, verify and roll back (rollback) inside the pipeline templates, with approval for protected environments.
- Language starters that also write assistant instruction files, formatter and linter configuration and a test layout into the repository.
- Values for a matrix read from an earlier step's output or from a file in the repository (the design is in
  [the reference](../reference/pipeline.md#for-each)).
- Findings from the secret scan in the Security tab; today the step fails with the file and line.
