---
title: "Feature ledger: Image build, scanning and signing"
level: reference
status: next
question: "Which capabilities does the platform specify in image build, scanning and signing, and where is each specified?"
---

# Feature ledger: Image build, scanning and signing

**In short.** 24 capabilities in this area. Every row is planned: no step kind builds or scans an image yet. The design notes and statuses are explained on the [feature ledger](../feature-ledger.md).

**Up:** [Feature ledger](../feature-ledger.md)

### Image build

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| An image step builds from the workspace with a rootless builder the Station connects to, never inside the step pod | - | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| A build can produce images for several processor architectures | - | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| The built image is pushed to a registry and its digest is recorded on the Flight | - | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |
| Build secrets are mounted for the build only and never reach an image layer | - | [Pipeline execution: Images](../../architecture/pipelines/execution.md#images) | Planned |

### Scanning

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Every built image is scanned for known vulnerabilities; skipping the scan is an exception that is recorded, needs an approval and expires | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| Built-in steps scan source for secrets, dependencies and infrastructure-as-code mistakes | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| The scanner database is stored by the platform and no Flight fetches it from outside | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A new advisory is matched against stored bills of materials, so the releases it affects are listed from the graph in one query | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A scan that could not run counts as not run, never as passed | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |

### Bills of materials, provenance and signing

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A bill of materials in a standard format is made for every image and stored with it | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A provenance record names the commit, the pipeline, the Station and the builder image | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A Station signs an image with a signing key of the Organization that is opened only on that Station, and the signature is stored beside the image in the registry | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A Launch verifies the signature and the provenance, and a policy can refuse an unsigned image | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Image and artifact signing keys are vault entries opened only on a Station; the platform never holds, shows or exports them | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |

### Findings and policy

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| Scan results in a standard result format are ingested from any step into one findings list | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| The list covers code, image, infrastructure, secret and dependency findings, filtered by repository, kind and severity | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A finding is accepted with a reason and an expiry, and reopens when the expiry passes | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A finding is linked in the graph to what is deployed | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |
| A policy gate over findings is an expression that fails closed and can be replayed on past Flights | - | [Delivery: Policies and standing checks](../../architecture/pipelines/delivery.md#policies-and-standing-checks) | Planned |
| Updates for outdated dependencies are proposed as pull requests | - | [Delivery: Security scans and findings](../../architecture/pipelines/delivery.md#security-scans-and-findings) | Planned |

### Test reports

| Capability | Design note | Specified in | Status |
|---|---|---|---|
| A step uploads test results in a common format, and the Flight shows each test with its history | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| Coverage is read from a report and shown as a trend, with a threshold a pipeline can enforce | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| A test that fails and passes on the same commit is marked flaky and can be quarantined with an expiry | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
| A failed test links to the log lines of its attempt | - | [Delivery: Test reports](../../architecture/pipelines/delivery.md#test-reports) | Planned |
