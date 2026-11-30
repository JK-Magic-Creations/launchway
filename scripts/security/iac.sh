#!/bin/sh
# Infrastructure-as-code scans: the Helm charts are rendered with each example's values, then
#   kubeconform  checks every object against the Kubernetes schemas (strict: no unknown field),
#   kube-linter  checks workload practice (probes, limits, security context, RBAC),
#   trivy config checks misconfigurations (fails on HIGH and CRITICAL, with the exceptions in
#                quality/trivy-ignore.yaml, each with a reason and an expiry date),
#   hadolint     lints the Dockerfile.
# The Pod Security "restricted" check is a Go test (internal/config/chart_security_test.go).
#
#   scripts/security/iac.sh [render|trivy|hadolint]
#
# With no argument all of it runs, with Trivy and hadolint in containers (CONTAINER, default podman). One stage alone
# is what the product's own pipeline runs, each in the image of its tool: `render` (helm, kubeconform, kube-linter; it
# leaves the rendered charts in IAC_RENDERED), then `trivy` (reads IAC_RENDERED) and `hadolint`, which run the tool
# found on PATH (IAC_DIRECT=1) and need no container tool.

set -eu
# Nothing here may ask a person for a username, password or passphrase, or read or
# write a developer's own Git configuration (see docs/development/quality-gates.md). A
# workspace owned by another user, as a Runner step finds it, stays usable: safe.directory
# comes from the environment, so the home's own .gitconfig is not needed for it.
unset SSH_ASKPASS
export GIT_ASKPASS=/bin/false GIT_TERMINAL_PROMPT=0 SSH_ASKPASS_REQUIRE=never GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory GIT_CONFIG_VALUE_0='*'
. "$(dirname "$0")/lib.sh"
cd "$ROOT"
stage="${1:-all}"
case "$stage" in all | render | trivy | hadolint) ;; *) echo "iac: unknown stage '$stage' (render, trivy or hadolint)" >&2; exit 2 ;; esac
out="$(mktemp -d)"; chmod 755 "$out"; trap 'rm -rf "$out"' EXIT
rendered="${IAC_RENDERED:-$out/rendered}"

if [ "$stage" = all ] || [ "$stage" = render ]; then
  command -v helm >/dev/null 2>&1 || { echo "iac: needs helm" >&2; exit 2; }
  rm -rf "$rendered"; mkdir -p "$rendered"
  scripts/charts-sync.sh --check
  helm template t deploy/helm/launchway --set externalURL=https://launchway.example.com > "$rendered/server-default.yaml"
  helm template t deploy/helm/launchway --set externalURL=https://launchway.example.com --set ingress.enabled=true \
    --set httpRoute.enabled=true --set httpRoute.parentRefs[0].name=gateway > "$rendered/server-published.yaml"
  helm template t deploy/helm/launchway -f deploy/helm/launchway/examples/ha.yaml > "$rendered/server-ha.yaml"
  helm template t deploy/helm/launchway-runner -f deploy/helm/launchway-runner/examples/remote.yaml \
    -f deploy/helm/launchway-runner/examples/networkpolicy.yaml > "$rendered/runner-remote.yaml"
  helm template t deploy/helm/launchway-runner -f deploy/helm/launchway-runner/examples/deploy-runner.yaml > "$rendered/runner-deploy.yaml"

  echo "== kubeconform"
  go run "$KUBECONFORM" -strict -summary -kubernetes-version "${KUBE_VERSION:-1.34.0}" -ignore-missing-schemas "$rendered" deploy/buildkit/buildkitd.yaml
  echo "== kube-linter"
  go run "$KUBE_LINTER" lint "$rendered"
fi

if [ "$stage" = all ] || [ "$stage" = trivy ]; then
  echo "== trivy config (HIGH and CRITICAL fail)"
  [ -d "$rendered" ] || { echo "iac: no rendered charts in $rendered; run the render stage first" >&2; exit 2; }
  cache="${TRIVY_CACHE_DIR:-$HOME/.cache/launchway-trivy}"; mkdir -p "$cache"
  scan="$out/scan"; mkdir "$scan"; cp "$rendered"/*.yaml "$scan"/
  cp deploy/buildkit/buildkitd.yaml "$scan/buildkitd.yaml"
  cp Dockerfile "$scan/Dockerfile"
  trivy_log="$out/trivy.log"
  trivy_rc=0
  if [ -n "${IAC_DIRECT:-}" ]; then
    trivy config --cache-dir "$cache" --skip-version-check --skip-check-update "$scan" --severity HIGH,CRITICAL --exit-code 1 \
      --ignorefile "$ROOT/quality/trivy-ignore.yaml" --quiet > "$trivy_log" 2>&1 || trivy_rc=$?
  else
    $CONTAINER run --rm --security-opt label=disable -v "$scan:/work:ro" -v "$ROOT/quality/trivy-ignore.yaml:/ignore.yaml:ro" -v "$cache:/root/.cache" \
      "$TRIVY_IMAGE" config --skip-version-check --skip-check-update /work --severity HIGH,CRITICAL --exit-code 1 --ignorefile /ignore.yaml --quiet > "$trivy_log" 2>&1 || trivy_rc=$?
  fi
  cat "$trivy_log"
  [ "$trivy_rc" -eq 0 ] || exit "$trivy_rc"
  if grep -Eq '[[:space:]](ERROR|FATAL)[[:space:]]' "$trivy_log"; then
    echo "iac: trivy reported errors of its own (above), so the scan is not trusted" >&2
    exit 1
  fi
fi

if [ "$stage" = all ] || [ "$stage" = hadolint ]; then
  echo "== hadolint"
  if [ -n "${IAC_DIRECT:-}" ]; then
    hadolint --config "$ROOT/.hadolint.yaml" --failure-threshold warning - < Dockerfile
  else
    $CONTAINER run --rm --security-opt label=disable -i -v "$ROOT/.hadolint.yaml:/hadolint.yaml:ro" "$HADOLINT_IMAGE" hadolint --config /hadolint.yaml --failure-threshold warning - < Dockerfile
  fi
fi
echo "iac: ${stage} passed"
