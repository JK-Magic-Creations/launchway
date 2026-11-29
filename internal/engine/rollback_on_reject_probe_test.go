package engine

import (
	"strings"
	"testing"
	"time"
)

// These tests probe how a step that says when: { upstream: failed } behaves
// when the steps it needs did not run, were rejected, timed out or were
// canceled. They pin the CURRENT behaviour; cases whose names end in
// _SuspectedDefect describe behaviour that contradicts what the docs promise
// for a rollback-style step ("a roll back ... runs if and only if its
// deployment was opened").
//
// docs/reference/pipeline.md (when.upstream): "`failed` (at least one failed,
// was cancelled, or was not run because of a failure)". The deciding code is
// upstreamGate in triggers.go, which counts every dependency that was skipped
// with SkipKind "upstream" as a failure, so a rejection, which makes the
// deploy step skip with kind "upstream", reads as a failure to the step after
// it. The dedicated kind: rollback (advanceRollback, rollback.go) also needs
// the deployment to have been opened, so it does not have the problem.

// plainRollback is the shape the project pipeline has, with plain script
// steps standing in for the deploy so only the upstream rule is exercised.
const plainRollback = `
pipeline: demo
steps:
  build: {image: x, run: b}
  approve:
    kind: approval
    needs: build
    message: Deploy to production?
  deploy: {image: x, run: d, needs: approve}
  rollback: {image: x, run: undo, needs: deploy, when: {upstream: failed}}
`

// toApprovalOf runs build of src and leaves the approval waiting.
func toApprovalOf(t *testing.T, e *Engine, src string) string {
	t.Helper()
	id := create(t, e, src, onMain)
	ok(t, e, take(t, e), nil)
	want(t, statuses(t, e, id), "build", "succeeded", "approve", "waiting")
	return id
}

// Case 1: the deploy ran and failed, so the rollback runs. Matches the docs.
func TestUpstreamFailedRollback_DeployFailedRunsRollback(t *testing.T) {
	e, _ := newEngine(t)
	id := toApprovalOf(t, e, plainRollback)
	if err := e.Decide(e.LiveScope(), id, "approve", true, "sam", ""); err != nil {
		t.Fatal(err)
	}
	fail(t, e, take(t, e)) // deploy
	want(t, statuses(t, e, id), "deploy", "failed", "rollback", "queued")
}

// Case 2: the deploy succeeded, so the rollback is skipped. Matches the docs.
func TestUpstreamFailedRollback_DeploySucceededSkipsRollback(t *testing.T) {
	e, _ := newEngine(t)
	id := toApprovalOf(t, e, plainRollback)
	if err := e.Decide(e.LiveScope(), id, "approve", true, "sam", ""); err != nil {
		t.Fatal(err)
	}
	ok(t, e, take(t, e), nil) // deploy
	want(t, statuses(t, e, id), "deploy", "succeeded", "rollback", "skipped", "run", "succeeded")
	if s := stepOf(t, e, id, "rollback"); s.SkipKind != "condition" {
		t.Fatalf("%+v", s)
	}
}

// Case 3: the approval was rejected, so the deploy never ran, yet the
// rollback is queued. SUSPECTED DEFECT: the docs say "not run because of a
// failure", and a rejection is a failure of the approval, so the letter of
// the sentence holds, but nothing was deployed and nothing needs rolling back.
func TestUpstreamFailedRollback_RunsRollbackAfterRejection_SuspectedDefect(t *testing.T) {
	e, _ := newEngine(t)
	id := toApprovalOf(t, e, plainRollback)
	if err := e.Decide(e.LiveScope(), id, "approve", false, "dana", "not today"); err != nil {
		t.Fatal(err)
	}
	want(t, statuses(t, e, id), "approve", "failed", "deploy", "skipped", "rollback", "queued")
	if s := stepOf(t, e, id, "deploy"); s.SkipKind != "upstream" {
		t.Fatalf("%+v", s)
	}
}

// Case 4: the approval timed out. Same path as a rejection. SUSPECTED DEFECT.
func TestUpstreamFailedRollback_RunsRollbackAfterApprovalTimeout_SuspectedDefect(t *testing.T) {
	e, clk := newEngine(t)
	id := toApprovalOf(t, e, plainRollback)
	clk.Add(24*time.Hour + time.Second)
	e.expireWaits()
	want(t, statuses(t, e, id), "approve", "failed", "deploy", "skipped", "rollback", "queued")
}

// Case 5: the deploy was skipped by its own when (a condition), so the
// rollback is skipped. Correct: a condition skip is not a failure.
func TestUpstreamFailedRollback_DeploySkippedByConditionSkipsRollback(t *testing.T) {
	e, _ := newEngine(t)
	src := `
pipeline: demo
steps:
  build: {image: x, run: b}
  approve: {kind: approval, needs: build, message: "Deploy now"}
  deploy: {image: x, run: d, needs: approve, when: {branch: release}}
  rollback: {image: x, run: undo, needs: deploy, when: {upstream: failed}}
`
	id := toApprovalOf(t, e, src)
	if err := e.Decide(e.LiveScope(), id, "approve", true, "sam", ""); err != nil {
		t.Fatal(err)
	}
	want(t, statuses(t, e, id), "approve", "succeeded", "deploy", "skipped", "rollback", "skipped", "run", "succeeded")
	if s := stepOf(t, e, id, "deploy"); s.SkipKind != "condition" {
		t.Fatalf("%+v", s)
	}
}

// Case 6: the Flight was canceled while waiting at the approval. Everything
// not started is canceled, including the rollback, because cancellation
// cancels pending steps before the gate is asked. Correct.
func TestUpstreamFailedRollback_CancelAtApprovalCancelsRollback(t *testing.T) {
	e, _ := newEngine(t)
	id := toApprovalOf(t, e, plainRollback)
	if err := e.Cancel(e.LiveScope(), id, "ann"); err != nil {
		t.Fatal(err)
	}
	want(t, statuses(t, e, id), "run", "canceled", "approve", "canceled", "deploy", "canceled", "rollback", "canceled")
}

// Case 7: a step before the approval failed, so the approval and deploy never
// ran. SUSPECTED DEFECT, as case 3: the rollback is queued.
func TestUpstreamFailedRollback_RunsRollbackAfterEarlierFailure_SuspectedDefect(t *testing.T) {
	e, _ := newEngine(t)
	id := create(t, e, plainRollback, onMain)
	fail(t, e, take(t, e)) // build
	want(t, statuses(t, e, id), "build", "failed", "approve", "skipped", "deploy", "skipped", "rollback", "queued")
}

// ---- the dedicated kind: rollback ----
//
// advanceRollback (rollback.go) runs only if the deployment was opened, so
// none of the cases below can start a revert, whatever the steps before it
// did. These use the real deploy kind, as the project's own pipeline does.

const gatedShop = `pipeline: shop
steps:
  build:
    image: x
    run: build
  approve:
    kind: approval
    needs: build
    message: Deploy to production
  deploy-prod:
    kind: deploy
    needs: [build, approve]
    environment: prod
    version: { output: build.tag }
    timeout: 10m
    argocd:
      application: shop
      write_back:
        repo: gitops
        branch: main
        changes:
          - { file: apps/shop.yaml, image: team/shop, tag: { output: build.tag } }
    rollout: { name: shop, namespace: shop }
  rollback-prod:
    kind: rollback
    deployment: deploy-prod
    needs: [deploy-prod]
`

// toShopApproval builds run 1 of gatedShop and leaves the approval waiting.
func toShopApproval(t *testing.T, e *Engine, src string) string {
	t.Helper()
	id := createShop(t, e, src, 1)
	build(t, e, id, "1.0.0")
	want(t, statuses(t, e, id), "build", "succeeded", "approve", "waiting")
	return id
}

// neverDeployed checks the rollback step ended as not needed and nothing
// waits for a deploy runner.
func neverDeployed(t *testing.T, e *Engine, id string) {
	t.Helper()
	if s := stepOf(t, e, id, "rollback-prod"); s.Status != StepSkippedS || s.SkipKind != SkipNotNeeded || s.Error != "its deployment was never made" {
		t.Fatalf("rollback-prod %+v", s)
	}
	noDeploy(t, e, deployer)
}

// Case 3 with kind: rollback: rejection does not roll back. Correct.
func TestRollbackKind_RejectedApprovalDoesNotRollBack(t *testing.T) {
	e, _ := newDeployEngine(t, prodEnv)
	id := toShopApproval(t, e, gatedShop)
	if err := e.Decide(e.LiveScope(), id, "approve", false, "dana", "no"); err != nil {
		t.Fatal(err)
	}
	want(t, statuses(t, e, id), "run", "failed", "approve", "failed", "deploy-prod", "skipped", "rollback-prod", "skipped")
	neverDeployed(t, e, id)
}

// Case 4 with kind: rollback.
func TestRollbackKind_ApprovalTimeoutDoesNotRollBack(t *testing.T) {
	e, clk := newDeployEngine(t, prodEnv)
	id := toShopApproval(t, e, gatedShop)
	clk.Add(24*time.Hour + time.Second)
	e.expireWaits()
	want(t, statuses(t, e, id), "approve", "failed", "deploy-prod", "skipped", "rollback-prod", "skipped")
	neverDeployed(t, e, id)
}

// Case 6 with kind: rollback.
func TestRollbackKind_CancelAtApprovalDoesNotRollBack(t *testing.T) {
	e, _ := newDeployEngine(t, prodEnv)
	id := toShopApproval(t, e, gatedShop)
	if err := e.Cancel(e.LiveScope(), id, "ann"); err != nil {
		t.Fatal(err)
	}
	want(t, statuses(t, e, id), "run", "canceled", "approve", "canceled", "deploy-prod", "canceled", "rollback-prod", "canceled")
	noDeploy(t, e, deployer)
}

// Case 7 with kind: rollback.
func TestRollbackKind_EarlierFailureDoesNotRollBack(t *testing.T) {
	e, _ := newDeployEngine(t, prodEnv)
	id := createShop(t, e, gatedShop, 1)
	fail(t, e, take(t, e)) // build
	want(t, statuses(t, e, id), "build", "failed", "approve", "skipped", "deploy-prod", "skipped", "rollback-prod", "skipped")
	neverDeployed(t, e, id)
}

// Case 5 with kind: rollback: the deploy skipped by its own when.
func TestRollbackKind_DeploySkippedByConditionDoesNotRollBack(t *testing.T) {
	e, _ := newDeployEngine(t, prodEnv)
	src := gatedShop
	src = replaceOnce(t, src, "    needs: [build, approve]\n", "    needs: [build, approve]\n    when: { branch: release }\n")
	id := toShopApproval(t, e, src)
	if err := e.Decide(e.LiveScope(), id, "approve", true, "sam", ""); err != nil {
		t.Fatal(err)
	}
	want(t, statuses(t, e, id), "approve", "succeeded", "deploy-prod", "skipped", "rollback-prod", "skipped")
	neverDeployed(t, e, id)
}

func replaceOnce(t *testing.T, s, old, repl string) string {
	t.Helper()
	i := strings.Index(s, old)
	if i < 0 {
		t.Fatalf("%q not found", old)
	}
	return s[:i] + repl + s[i+len(old):]
}
