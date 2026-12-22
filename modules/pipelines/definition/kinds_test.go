package definition

import (
	"slices"
	"strings"
	"testing"
)

// refuses parses src and wants a problem with the code, the key path and a part of the message. Positions of the
// kinds are held by the golden files of the refused fixtures.
func refuses(t *testing.T, src string, code Code, path, msg string) {
	t.Helper()
	r := openText(src)
	if !slices.ContainsFunc(r.Problems, func(p Problem) bool {
		return p.Severity == SeverityError && p.Code == code && p.Path == path && strings.Contains(p.Message+" "+p.Suggestion, msg)
	}) {
		t.Errorf("want %s at %s containing %q, got:\n%s", code, path, msg, r.Problems.Format([]byte(src)))
	}
}

const deployStep = `  d:
    kind: deploy
    needs: build
    environment: prod
    argocd:
      application: shop
      write_back: { repo: gitops, branch: main, changes: [{ file: a.yaml, image: team/shop, tag: { run: short_sha } }] }
    rollout: { name: shop, namespace: shop }
`

func withKinds(steps string) string { return deployHead + steps }

func TestKindsAreChecked(t *testing.T) {
	cases := []struct {
		name string
		src  string
		code Code
		path string
		msg  string
	}{
		{"a kind that does not exist", withKinds("  x:\n    kind: banana\n"), CodeValue, "steps.x.kind", "not a kind of step"},
		{"a kind that is not supported yet", withKinds("  x:\n    kind: rollout\n"), CodeNotYet, "steps.x.kind", "rollout"},
		{"a kind as a list", withKinds("  x:\n    kind: [deploy]\n"), CodeType, "steps.x.kind", "name of a kind"},
		{"a run in an approval", withKinds("  x:\n    kind: approval\n    message: ok\n    run: x\n"), CodeUnknownKey, "steps.x.run", "not a key of an approval step"},
		{"approval without a message", withKinds("  x:\n    kind: approval\n"), CodeRequired, "steps.x.message", "needs message"},
		{"approval names a step that is no deploy", withKinds("  x:\n    kind: approval\n    message: ok\n    needs: build\n    deployment: build\n"), CodeValue, "steps.x.deployment", "not a deploy step"},
		{"approval names a deploy it does not need", withKinds(deployStep + "  x:\n    kind: approval\n    message: ok\n    deployment: d\n"), CodeValue, "steps.x.deployment", "add it to needs"},
		{"approval names nothing", withKinds("  x:\n    kind: approval\n    message: ok\n    deployment: ghost\n"), CodeNeedsUnknown, "steps.x.deployment", "no step has that name"},
		{"approvers with nobody", withKinds("  x:\n    kind: approval\n    message: ok\n    approvers: { count: 2 }\n"), CodeRequired, "steps.x.approvers", "neither users nor groups"},
		{"approvers count over the users", withKinds("  x:\n    kind: approval\n    message: ok\n    approvers: { users: [a], count: 2 }\n"), CodeValue, "steps.x.approvers.count", "only 1 users"},
		{"rollback without a deployment", withKinds("  x:\n    kind: rollback\n"), CodeRequired, "steps.x.deployment", "needs deployment"},
		{"two rollbacks of one deploy", withKinds(deployStep + "  r1:\n    kind: rollback\n    needs: d\n    deployment: d\n  r2:\n    kind: rollback\n    needs: d\n    deployment: d\n"), CodeDuplicateKey, "steps.r2.deployment", "at most one roll back"},
		{"abort_first without a rollout", withKinds(strings.Replace(deployStep, "    rollout: { name: shop, namespace: shop }\n", "", 1) + "  r:\n    kind: rollback\n    needs: d\n    deployment: d\n    abort_first: true\n"), CodeValue, "steps.r.abort_first", "needs a rollout"},
		{"image that pushes without tags", withKinds("  i:\n    kind: image\n"), CodeRequired, "steps.i.tags", "needs tags"},
		{"image platforms repeated", withKinds("  i:\n    kind: image\n    push: false\n    platforms: [linux/amd64, linux/amd64]\n"), CodeValue, "steps.i.platforms[1]", "listed twice"},
		{"image platform wrong", withKinds("  i:\n    kind: image\n    push: false\n    platforms: [amd64]\n"), CodeValue, "steps.i.platforms[0]", "linux/amd64"},
		{"image context leaves the workspace", withKinds("  i:\n    kind: image\n    push: false\n    context: ../x\n"), CodeValue, "steps.i.context", "inside the workspace"},
		{"image build arg name", withKinds("  i:\n    kind: image\n    push: false\n    build_args: { 1A: x }\n"), CodeValue, "steps.i.build_args.1A", "not a valid name"},
		{"image build secret as text", withKinds("  i:\n    kind: image\n    push: false\n    secrets: [{ id: a, secret: hunter2 }]\n"), CodeInlineSecret, "steps.i.secrets[0].secret", "never a value"},
		{"image build secret ids repeat", withKinds("  i:\n    kind: image\n    push: false\n    secrets: [{ id: a, secret: { store: kube, key: k } }, { id: a, secret: { store: kube, key: k } }]\n"), CodeDuplicateKey, "steps.i.secrets", "used twice"},
		{"image scan enforce without fail_on", withKinds("  i:\n    kind: image\n    push: false\n    scan: { mode: enforce }\n"), CodeRequired, "steps.i.scan.fail_on", "needs fail_on"},
		{"image fetch not yet", withKinds("  i:\n    kind: image\n    push: false\n    fetch: []\n"), CodeNotYet, "steps.i.fetch", "not supported yet"},
		{"image tag as a list", withKinds("  i:\n    kind: image\n    tags: [{ repository: a, tag: [x] }]\n"), CodeType, "steps.i.tags[0].tag", "must be a mapping"},
		{"image tag from a bad output", withKinds("  i:\n    kind: image\n    tags: [{ repository: a, tag: { output: nodot } }]\n"), CodeValue, "steps.i.tags[0].tag.output", "write step.key"},
		{"image tag from a fact that does not exist", withKinds("  i:\n    kind: image\n    tags: [{ repository: a, tag: { run: moon } }]\n"), CodeValue, "steps.i.tags[0].tag.run", "not a fact about the Flight"},
		{"deploy without an environment", withKinds(strings.Replace(deployStep, "    environment: prod\n", "", 1)), CodeRequired, "steps.d.environment", "needs environment"},
		{"deploy without argocd", withKinds("  d:\n    kind: deploy\n    environment: prod\n"), CodeRequired, "steps.d.argocd", "needs argocd"},
		{"deploy fleet not yet", withKinds("  d:\n    kind: deploy\n    environment: prod\n    fleet: {}\n"), CodeNotYet, "steps.d.fleet", "fleet"},
		{"deploy on_cancel abort without a rollout", withKinds(strings.Replace(deployStep, "    rollout: { name: shop, namespace: shop }\n", "    on_cancel: abort\n", 1)), CodeValue, "steps.d.on_cancel", "needs a rollout"},
		{"deploy address not http", withKinds(deployStep + "    address: ftp://x.example/\n"), CodeValue, "steps.d.address", "not an http or https address"},
		{"deploy address with a user", withKinds(deployStep + "    address: https://u@x.example/\n"), CodeValue, "steps.d.address", "without a user name"},
		{"deploy environment as input", withKinds(strings.Replace(deployStep, "environment: prod", "environment: { input: 'Bad Name' }", 1)), CodeValue, "steps.d.environment.input", "not an input name"},
		{"deploy environment name", withKinds(strings.Replace(deployStep, "environment: prod", "environment: Prod", 1)), CodeValue, "steps.d.environment", "not an environment name"},
		{"two deploys of one place", withKinds(deployStep + strings.Replace(deployStep, "  d:", "  e:", 1)), CodeValue, "steps.e", "not ordered"},
		{"a change of an image and a path", withKinds(strings.Replace(deployStep, "tag: { run: short_sha }", "tag: { run: short_sha }, set: a.b, value: x", 1)), CodeValue, "steps.d.argocd.write_back.changes[0]", "not both"},
		{"a change of an image without a tag", withKinds(strings.Replace(deployStep, ", tag: { run: short_sha }", "", 1)), CodeRequired, "steps.d.argocd.write_back.changes[0]", "needs a tag, a digest or both"},
		{"a change of a path without a value", withKinds(strings.Replace(deployStep, "image: team/shop, tag: { run: short_sha }", "set: a.b", 1)), CodeRequired, "steps.d.argocd.write_back.changes[0]", "needs value"},
		{"a change file leaves the repository", withKinds(strings.Replace(deployStep, "file: a.yaml", "file: ../a.yaml", 1)), CodeValue, "steps.d.argocd.write_back.changes[0].file", "inside the workspace"},
		{"write back without changes", withKinds(strings.Replace(deployStep, "changes: [{ file: a.yaml, image: team/shop, tag: { run: short_sha } }]", "changes: []", 1)), CodeRequired, "steps.d.argocd.write_back.changes", "at least 1"},
		{"rollout paused with pauses", withKinds(strings.Replace(deployStep, "{ name: shop, namespace: shop }", "{ name: shop, namespace: shop, until: paused, pauses: promote }", 1)), CodeValue, "steps.d.rollout.pauses", "does not go with"},
		{"verify with no target", withKinds("  v:\n    kind: verify\n    metrics: [{ name: a, source: p, query: q }]\n"), CodeValue, "steps.v", "names its deployment"},
		{"verify with an environment and no service", withKinds("  v:\n    kind: verify\n    environment: prod\n    metrics: [{ name: a, source: p, query: q }]\n"), CodeValue, "steps.v", "names its deployment"},
		{"verify with nothing to judge", withKinds(deployStep + "  v:\n    kind: verify\n    needs: d\n    deployment: d\n"), CodeRequired, "steps.v", "needs metrics or logs"},
		{"verify window not whole intervals", withKinds("  v:\n    kind: verify\n    environment: prod\n    service: shop\n    duration: 100s\n    interval: 30s\n    metrics: [{ name: a, source: p, query: q }]\n"), CodeValue, "steps.v.duration", "whole number of intervals"},
		{"verify interval too short", withKinds("  v:\n    kind: verify\n    environment: prod\n    service: shop\n    interval: 5s\n    metrics: [{ name: a, source: p, query: q }]\n"), CodeValue, "steps.v.interval", "from 10s"},
		{"verify too many intervals", withKinds("  v:\n    kind: verify\n    environment: prod\n    service: shop\n    duration: 6h\n    interval: 10s\n    metrics: [{ name: a, source: p, query: q }]\n"), CodeValue, "steps.v.interval", "120 intervals"},
		{"verify names repeated", withKinds("  v:\n    kind: verify\n    environment: prod\n    service: shop\n    metrics: [{ name: a, source: p, query: q }]\n    logs: [{ name: a, source: l, query: q }]\n"), CodeDuplicateKey, "steps.v", "used twice"},
		{"verify metric with two sources of data", withKinds("  v:\n    kind: verify\n    environment: prod\n    service: shop\n    metrics: [{ name: a, source: p, query: q, statement: s }]\n"), CodeValue, "steps.v.metrics[0]", "exactly one of"},
		{"verify metric min above max", withKinds("  v:\n    kind: verify\n    environment: prod\n    service: shop\n    metrics: [{ name: a, source: p, query: q, min: 2, max: 1 }]\n"), CodeValue, "steps.v.metrics[0].min", "above max"},
		{"verify metric stable_query without query", withKinds("  v:\n    kind: verify\n    environment: prod\n    service: shop\n    metrics: [{ name: a, source: p, statement: s, stable_query: q }]\n"), CodeValue, "steps.v.metrics[0].stable_query", "goes with query"},
		{"verify check with a user in the url", withKinds("  v:\n    kind: verify\n    environment: prod\n    service: shop\n    metrics: [{ name: a, source: c, check: { url: 'http://u@h:80/' } }]\n"), CodeValue, "steps.v.metrics[0].check.url", "no user name"},
		{"verify check with an Authorization header", withKinds("  v:\n    kind: verify\n    environment: prod\n    service: shop\n    metrics: [{ name: a, source: c, check: { url: 'http://h:80/', headers: { Authorization: x } } }]\n"), CodeValue, "steps.v.metrics[0].check.headers.Authorization", "secret_headers"},
		{"verify check insecure tls", withKinds("  v:\n    kind: verify\n    environment: prod\n    service: shop\n    metrics: [{ name: a, source: c, check: { url: 'https://h/', insecure_tls: true } }]\n"), CodeNotYet, "steps.v.metrics[0].check.insecure_tls", "never turned off"},
		{"verify check latency over the timeout", withKinds("  v:\n    kind: verify\n    environment: prod\n    service: shop\n    metrics: [{ name: a, source: c, check: { url: 'http://h/', max_latency: 9s } }]\n"), CodeValue, "steps.v.metrics[0].check.max_latency", "longer than timeout"},
		{"verify on_fail rollback without a rollback step", withKinds(deployStep + "  v:\n    kind: verify\n    needs: d\n    deployment: d\n    on_fail: rollback\n    metrics: [{ name: a, source: p, query: q }]\n"), CodeValue, "steps.v.on_fail", "roll back step"},
		{"verify param that is not a fact", withKinds("  v:\n    kind: verify\n    environment: prod\n    service: shop\n    params: { ns: { deployment: moon } }\n    metrics: [{ name: a, source: p, query: q }]\n"), CodeValue, "steps.v.params.ns.deployment", "not a fact of a deployment"},
		{"verify model not yet", withKinds("  v:\n    kind: verify\n    environment: prod\n    service: shop\n    model: m\n    metrics: [{ name: a, source: p, query: q }]\n"), CodeNotYet, "steps.v.model", "model"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { refuses(t, c.src, c.code, c.path, c.msg) })
	}
}

func TestASyncResourceOfAnUncommonKindNeedsItsGroup(t *testing.T) {
	src := withKinds(strings.Replace(deployStep, "      write_back:", "      sync: { resources: [{ kind: Widget, name: w }] }\n      write_back:", 1))
	refuses(t, src, CodeRequired, "steps.d.argocd.sync.resources[0].group", "needs its API group")
	ok := withKinds(strings.Replace(deployStep, "      write_back:", "      sync: { resources: [{ kind: Widget, name: w, group: example.dev }] }\n      write_back:", 1))
	if r := openText(ok); r.Definition == nil {
		t.Fatalf("got %v", r.Problems)
	}
}

// everyOtherKind is a step of each kind beside the deploy step.
const everyOtherKind = `  scan:
    kind: image
    needs: build
    description: Build and push
    timeout: 45m
    retry: 2
    on_failure: continue
    context: docker
    platforms: linux/amd64
    build_args: { GIT_SHA: { run: sha }, NAME: shop }
    tags:
      - { registry: harbor, repository: team/shop, tag: { run: short_sha } }
      - { repository: team/shop, tag: latest }
    cache: { registry: harbor, repository: team/cache }
    push: true
    sbom: true
    provenance: true
    sign: true
    scan: { mode: enforce, fail_on: high }
  v:
    kind: verify
    needs: d
    deployment: d
    delay: 1m
    duration: 2m
    interval: 30s
    baseline: false
    on_fail: rollback
    params: { ns: { deployment: namespace }, sha: { run: sha } }
    metrics:
      - { name: errors, source: prometheus, query: up, max: 0.01, fail_fast: { max: 0.2 }, direction: higher-is-worse }
      - { name: health, source: probe, check: { url: 'http://api.shop:8080/health', status: [200, 2xx], success: 0.95 } }
    logs: [{ name: app, source: loki, query: '{app="shop"}' }]
  rb:
    kind: rollback
    needs: v
    deployment: d
    abort_first: true
  ok:
    kind: approval
    needs: build
    message: Ship it?
    approvers: { groups: [owners], users: [alice, bob], count: 2 }
`

func TestKindStepsAreNormalized(t *testing.T) {
	src := withKinds(deployStep + everyOtherKind)
	r := openText(src)
	if r.Definition == nil || len(r.Problems) != 0 {
		t.Fatalf("got %v", r.Problems)
	}
	if r.Definition.Schema != heldSchema {
		t.Errorf("schema %d", r.Definition.Schema)
	}
	by := map[string]Step{}
	for _, s := range r.Definition.Steps {
		by[s.Name] = s
	}
	imageStepIsNormalized(t, by["scan"])
	deliveryStepsAreNormalized(t, by)
}

func imageStepIsNormalized(t *testing.T, scan Step) {
	t.Helper()
	if scan.Kind != KindImage || scan.Image.Ref != "" || scan.Run != "" || scan.Retry == nil || scan.OnFailure != "continue" || scan.TimeoutSeconds != 2700 {
		t.Errorf("an image step: %+v", scan)
	}
	if _, kept := scan.Body["push"]; kept {
		t.Errorf("push: true is the default and is not kept: %v", scan.Body)
	}
	if !boolValue(scan.Body["sign"]) || scan.Body["context"] != "docker" {
		t.Errorf("image body: %v", scan.Body)
	}
}

func deliveryStepsAreNormalized(t *testing.T, by map[string]Step) {
	t.Helper()
	v := by["v"].Body
	if v["baseline"] != 0 || v["on_fail"] != "rollback" || v["delay"] != 60 || v["duration"] != 120 || v["interval"] != 30 {
		t.Errorf("verify body: %v", v)
	}
	d := by["d"].Body
	if d["on_cancel"] != nil || d["environment"] != "prod" {
		t.Errorf("deploy body: %v", d)
	}
	if mapValue(by["ok"].Body["approvers"])["count"] != 2 || !boolValue(by["rb"].Body["abort_first"]) {
		t.Errorf("approval and rollback: %v %v", by["ok"].Body, by["rb"].Body)
	}
}
