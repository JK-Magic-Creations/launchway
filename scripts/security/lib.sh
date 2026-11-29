#!/bin/sh
# Shared settings for the security scans (make security). Each scanner runs from a container at a
# pinned version, or with `go run` at a pinned version, so nothing is installed on the machine and
# nothing is bundled into Launchway. See docs/security/how-launchway-is-scanned.md.
# Licenses of the scanners are recorded in docs/security/how-launchway-is-scanned.md.
# Nothing here may ask a person for a username, password or passphrase, or read or
# write a developer's own Git configuration (see docs/development/quality-gates.md). A
# workspace owned by another user, as a Runner step finds it, stays usable: safe.directory
# comes from the environment, so the home's own .gitconfig is not needed for it.
unset SSH_ASKPASS
export GIT_ASKPASS=/bin/false GIT_TERMINAL_PROMPT=0 SSH_ASKPASS_REQUIRE=never GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory GIT_CONFIG_VALUE_0='*'
CONTAINER="${CONTAINER:-podman}"
GITLEAKS_MODULE='github.com/zricethezav/gitleaks/v8@v8.30.1'  # the version GITLEAKS_IMAGE is, for GITLEAKS_RUNNER=go
GITLEAKS_IMAGE='ghcr.io/gitleaks/gitleaks:v8.30.1@sha256:b109bc5f8f76a38196a3e413704fc5b9e3c32360bce4e4b603bd6f45b3721dbb'
TRIVY_IMAGE='ghcr.io/aquasecurity/trivy:0.76.2@sha256:8f6bb947dbc528902e11f2f5be52f7b519f6a39d5d148f41166f2040499768fb'
HADOLINT_IMAGE='ghcr.io/hadolint/hadolint:v2.15.1-alpine@sha256:a1d49ae1a4e83c1dbad26b8c1ad7588c8bd1e04f4866b34ad3cac50335198552'
ZAP_IMAGE='ghcr.io/zaproxy/zaproxy:2.17.0@sha256:9624669db72f54d86c4b46a7064518bd9bf79d8c61a4c31befa9923489f328af'
OSV_SCANNER='github.com/google/osv-scanner/v2/cmd/osv-scanner@v2.7.1'
KUBECONFORM='github.com/yannh/kubeconform/cmd/kubeconform@v0.8.0'
KUBE_LINTER='golang.stackrox.io/kube-linter/cmd/kube-linter@v0.8.3'
SCORECARD='github.com/ossf/scorecard/v5@v5.7.0'
ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
export ROOT
