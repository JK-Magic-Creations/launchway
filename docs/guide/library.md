---
title: "Using the shared library"
level: how-to
status: next
question: "How will a person use a template, publish a library version and take an upgrade?"
---

# Using the shared library

**Question.** How will a person use a template, publish a library version and take an upgrade?

Nothing on this page is built. It is the worked example the library is designed against. Names in code spans are the planned spelling.

**Up:** [Shared library and extensions](../concepts/next/library.md)  
**Down:** [Shared library architecture](../architecture/library/index.md) · [Using pipelines](pipelines.md)

## Steps

1. Create the library repository `ci-library` with `library.yaml`:

   ```yaml
   library: acme
   description: Build and test steps for Acme services
   ```

2. Add a template with its contract, `templates/go-service.yaml`:

   ```yaml
   template: go-service
   description: Test and build a Go service
   inputs:
     package: { type: string, default: ./cmd/app }
     image:   { type: string }
   outputs:
     binary: { from: build.path }
   steps:
     test:
       image: { param: image }
       run: go test ./...
     build:
       needs: test
       image: { param: image }
       run: |
         go build -o out/app "$PARAM_PACKAGE"
         echo "path=out/app" >> "$LAUNCHWAY_OUTPUTS"
   ```

3. Add a test beside it, `tests/go-service.yaml`, that plans the template with given inputs and checks the plan.
4. Tag `v1.0.0`. A publishing Flight runs the checks and tests; on success the version is stored and shown in the catalog.
5. Use it in a pipeline:

   ```yaml
   pipeline: build
   libraries:
     acme: { repository: ci-library, version: v1.0.0 }
   steps:
     service:
       uses: acme/go-service
       with:
         image: registry.example/tools/go@sha256:0123abcd
   ```

6. Publish `v1.1.0`. The Updates page lists every repository on `v1.0.0` and offers Apply, which opens a pull request changing the one `version` line, with the plan difference for each pipeline.
7. Before tagging, a library author can test the candidate against every consumer and read each plan difference.

## What the platform refuses

| Refusal | Planned invariant |
|---|---|
| A version written as a branch, or a moved tag | [LIB-1, LIB-3](../architecture/library/index.md#invariants) |
| A version whose tests fail | [LIB-2](../architecture/library/index.md#invariants) |
| A wrong input type or an undeclared output | [LIB-5](../architecture/library/index.md#invariants) |

## Done when

- The Flight records `acme` at `v1.0.0` with its digest.
- The upgrade pull request changed one line and showed every consumer's plan difference.
