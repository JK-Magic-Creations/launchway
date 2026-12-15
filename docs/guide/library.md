---
title: "Using the shared library"
level: how-to
status: next
question: "How will a person use a template, publish a library version and take an upgrade?"
---

# Using the shared library

::: warning Planned
The shared library is not built yet. This guide is the worked example the library is designed against. Every file and key below is the **planned format**, and every result is written as what you will see once it ships. Follow the [roadmap](../roadmap.md) for progress.
:::

## Goal

Write a template with typed inputs, publish it as an immutable version by Git tag, pin a pipeline to that version, and take an upgrade as a one-line pull request.

## Before you start

- A pipeline that runs, as in [Using pipelines](pipelines.md).
- A repository for the library, in the same Organization.
- A role that may push tags to that repository.

## How a version is published

```mermaid
%% alt: The author pushes a version tag; a publishing Flight validates, tests and scans the library; on success the version is stored with its digest and appears in the catalog; pipelines pin it by tag and every Flight records the digest.
flowchart LR
  A["author pushes tag v1.0.0"] --> F["publishing Flight: validate, run template tests, scan"]
  F -- "any check fails" --> N["no version; the tag can be fixed and pushed again"]
  F -- "all pass" --> V["version stored once, with its digest; the tag can never move"]
  V --> C["catalog: contracts, docs, consumers"]
  V --> P["pipelines pin v1.0.0; each Flight records the digest"]
```

*Figure: a version exists only if its checks passed, and once it exists it never changes.*

## Steps

1. **Create the library repository** `ci-library` with a `library.yaml` at its root:

   ```yaml
   # library.yaml (planned format)
   library: acme
   description: Build and test steps for Acme services
   ```

2. **Write a template with typed inputs** as `templates/go-service.yaml`:

   ```yaml
   # templates/go-service.yaml (planned format)
   template: go-service
   description: Test and build a Go service
   inputs:
     image:   { type: string }
     package: { type: string, default: ./cmd/app }
     race:    { type: boolean, default: false }
   outputs:
     binary: { from: build.path }
   steps:
     test:
       image: { input: image }
       run: |
         if [ "$LAUNCHWAY_INPUT_RACE" = true ]; then go test -race ./...; else go test ./...; fi
     build:
       needs: test
       image: { input: image }
       run: |
         go build -o out/app "$LAUNCHWAY_INPUT_PACKAGE"
         echo "path=out/app" >> "$LAUNCHWAY_OUTPUTS"
   ```

   Inputs reach the commands as environment variables, never pasted into the text of `run`. `image` has no default, so every use must pass it.

3. **Add a test beside it**, `tests/go-service.yaml`, that plans the template with given inputs and checks the plan.

4. **Publish.** Tag the commit and push the tag:

   ```sh
   git tag v1.0.0 && git push origin v1.0.0
   ```

   You should see a publishing Flight run the checks and tests. On success, `acme` `v1.0.0` appears in the catalog with its inputs, outputs and documentation.

5. **Pin it from a pipeline.** In the service's `.launchway/pipeline.yaml`:

   ```yaml
   # .launchway/pipeline.yaml (planned format)
   pipeline: build
   libraries:
     acme: { repository: ci-library, version: v1.0.0 }
   steps:
     service:
       uses: acme/go-service
       with:
         image: registry.example/tools/go@sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef
         race: true
   ```

   You should see the plan expand `service` into its `test` and `build` steps, and the Flight record `acme` at `v1.0.0` with its digest.

6. **Take an upgrade.** Publish `v1.1.0`. The Updates page lists every repository still on `v1.0.0` and offers Apply, which opens a pull request that changes the one `version` line and shows the plan difference for each pipeline that uses it.

7. **Test before you tag (optional).** A library author can plan a candidate version against every consumer and read each plan difference before pushing the tag.

## What you should see

- Each Flight records `acme` at `v1.0.0` with its digest, and a re-run uses the same version even after `v1.1.0` exists.
- The upgrade pull request changed one line and showed every consumer's plan difference.

## What can go wrong

| Symptom | Cause | Fix |
|---|---|---|
| The pipeline is refused at planning with "version". | The version names a branch, or a tag that moved. | Pin an exact tag or a full commit ([LIB-1, LIB-3](../architecture/library/index.md#invariants)). |
| No version appears after the tag push. | A check or test of the publishing Flight failed. | Read the publishing Flight, fix, and push a new tag ([LIB-2](../architecture/library/index.md#invariants)). |
| The pipeline is refused at planning with "input". | A missing required input, a value of the wrong type, or an undeclared output read. | Match the template's contract ([LIB-5](../architecture/library/index.md#invariants)). |

## Next

- [Shared library and extensions](../concepts/next/library.md): what the library guarantees.
- [Shared library architecture](../architecture/library/index.md): publishing, pinning, upgrades and templates in full.
