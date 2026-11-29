package engine

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/policy"
)

const onlyPushPolicy = `policies:
  - name: only-push-to-main
    mode: enforce
    scope: { environments: [shop-prod] }
    rules:
      refs: { branches: [main], events: [push] }
`

const eventsPipeline = `pipeline: shop
steps:
  build:
    image: x
    run: build
  deploy-prod:
    kind: deploy
    needs: build
    environment: shop-prod
    version: { output: build.tag }
    timeout: 10m
    argocd:
      application: shop
      write_back:
        repo: gitops
        branch: main
        changes:
          - { file: apps/shop.yaml, image: team/shop, tag: { output: build.tag } }
  deploy-dev:
    kind: deploy
    needs: build
    environment: shop-dev
    version: { output: build.tag }
    timeout: 10m
    argocd:
      application: shop-dev
      write_back:
        repo: gitops
        branch: main
        changes:
          - { file: apps/shop-dev.yaml, image: team/shop, tag: { output: build.tag } }
`

var shopEnvs = []Environment{
	{Name: "shop-prod", Target: "cluster-a", Projects: []string{"shop"}},
	{Name: "shop-dev", Target: "cluster-a", Projects: []string{"shop"}},
}

// startEvent starts a Flight of the pipeline with the trigger and runs its
// build, so the deploy steps are judged.
func startEvent(t *testing.T, e *Engine, tr Trigger, fire *Firing, del *Delivery) string {
	t.Helper()
	return startEventOf(t, e, eventsPipeline, tr, fire, del)
}

func startEventOf(t *testing.T, e *Engine, pipe string, tr Trigger, fire *Firing, del *Delivery) string {
	t.Helper()
	tr.SHA, tr.Actor = strings.Repeat("a", 40), "dana"
	r, err := e.CreateRun(e.LiveScope(), NewRun{Project: "shop", Pipeline: parse(t, pipe), Source: gitSource, Trigger: tr, Fire: fire, Delivery: del})
	if err != nil {
		t.Fatal(err)
	}
	ok(t, e, take(t, e), map[string]string{"tag": "1.0"})
	return r.ID
}

// eventVerdict says whether the event rule let the deploy step of a Flight pass.
func eventVerdict(t *testing.T, e *Engine, id, step string) (blocked bool) {
	t.Helper()
	s := stepViewOf(t, e, id, step)
	if s.Status == StepFailed {
		if !s.PolicyBlocked || !strings.Contains(s.Error, "rule refs") {
			t.Fatalf("%s failed for another reason: %q", step, s.Error)
		}
		return true
	}
	return false
}

// (A pull-request or draft Flight never reaches the rule: its deploy steps are
// refused before any policy is judged.)

// A policy's refs rule with events says which events may deploy to the
// environments it covers, whatever the pipeline file says.
func TestRefsEventsRuleJudgesTheDeploy(t *testing.T) {
	push := Trigger{Event: "push", Ref: "refs/heads/main", Branch: "main"}
	for _, c := range []struct {
		name    string
		tr      Trigger
		fire    *Firing
		del     *Delivery
		blocked bool
	}{
		{"a push to main", push, nil, nil, false},
		{"a push to another branch", Trigger{Event: "push", Ref: "refs/heads/dev", Branch: "dev"}, nil, nil, true},
		{"a push of a tag", Trigger{Event: "push", Ref: "refs/tags/v1", Tag: "v1"}, nil, nil, true},
		{"a manual Flight on main", Trigger{Event: "manual", Ref: "refs/heads/main", Branch: "main"}, nil, nil, true},
		// A deploy (result) trigger and a replay start manual Flights.
		{"a deploy trigger on main", Trigger{Event: "manual", Ref: "refs/heads/main", Branch: "main", Message: "after deploy"}, nil, nil, true},
		{"a webhook on main", Trigger{Event: "webhook", Ref: "refs/heads/main", Branch: "main"}, nil, &Delivery{Hook: "h", Key: "k1"}, true},
		{"a schedule on main", Trigger{Event: "schedule", Ref: "refs/heads/main", Branch: "main"}, &Firing{Key: "nightly", At: 1}, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			e, _, _ := newPolicyEngine(t, shopEnvs, onlyPushPolicy)
			id := startEvent(t, e, c.tr, c.fire, c.del)
			if got := eventVerdict(t, e, id, "deploy-prod"); got != c.blocked {
				t.Fatalf("blocked %v, want %v: %+v", got, c.blocked, stepViewOf(t, e, id, "deploy-prod"))
			}
			// The other environment is not judged by this policy.
			if eventVerdict(t, e, id, "deploy-dev") {
				t.Fatal("a policy scoped to shop-prod judged shop-dev")
			}
			if c.blocked {
				var d *PolicyDecision
				for _, x := range decisions(t, e, id) {
					if x.Point == policy.PointDeploy && x.Step == "deploy-prod" {
						d = &x
					}
				}
				if d == nil || d.Policies[0].Rules[0].Rule != policy.RuleRefs || !strings.Contains(d.Policies[0].Rules[0].Found, "started by "+c.tr.Event) {
					t.Fatalf("%+v", d)
				}
			}
		})
	}
}

// A re-run keeps the trigger of the Flight it repeats, so the rule judges
// the original event: a re-run of a push to main passes, a re-run of a
// manual Flight is refused again.
func TestRefsEventsRuleOnARerun(t *testing.T) {
	for _, c := range []struct {
		event   string
		blocked bool
	}{{"push", false}, {"manual", true}} {
		e, _, _ := newPolicyEngine(t, shopEnvs, onlyPushPolicy)
		// Only the production deploy step: the Flight ends when it is canceled.
		prodOnly := eventsPipeline[:strings.Index(eventsPipeline, "  deploy-dev:")]
		id := startEventOf(t, e, prodOnly, Trigger{Event: c.event, Ref: "refs/heads/main", Branch: "main"}, nil, nil)
		d, _ := e.GetRun(id)
		for d.Status == RunRunning || d.Status == RunQueued {
			if err := e.Cancel(e.LiveScope(), id, "dana"); err != nil {
				t.Fatal(err)
			}
			d, _ = e.GetRun(id)
		}
		re, err := e.Rerun(e.LiveScope(), RerunRequest{Run: id, From: "deploy-prod", Actor: "ada"})
		if err != nil {
			t.Fatal(err)
		}
		if got := stepViewOf(t, e, re.ID, "deploy-prod"); (got.Status == StepFailed) != c.blocked {
			t.Fatalf("%s: re-run deploy-prod %s %q", c.event, got.Status, got.Error)
		}
	}
}

// A Launch that waited for the environment's lock is judged by the policies when it gets the lock, as one that found it free
// is: the rule that refuses a manual Flight refuses it then, and no deployment is opened for it.
func TestAWaiterForTheLockIsJudgedWhenItGetsIt(t *testing.T) {
	e, _, _ := newPolicyEngine(t, shopEnvs, onlyPushPolicy)
	prodOnly := eventsPipeline[:strings.Index(eventsPipeline, "  deploy-dev:")]
	a := startEventOf(t, e, prodOnly, Trigger{Event: "push", Ref: "refs/heads/main", Branch: "main"}, nil, nil)
	b := startEventOf(t, e, prodOnly, Trigger{Event: "manual", Ref: "refs/heads/main", Branch: "main"}, nil, nil)
	if v := stepViewOf(t, e, a, "deploy-prod"); v.Status == StepFailed {
		t.Fatalf("the push to main was refused: %q", v.Error)
	}
	if v := stepViewOf(t, e, b, "deploy-prod"); v.Status != StepWaitingS || v.WaitKind != WaitLock {
		t.Fatalf("the manual Flight is not waiting for the lock: %s %q", v.Status, v.WaitKind)
	}
	// The holder ends and the lock is handed on.
	d, _ := e.GetRun(a)
	for d.Status == RunRunning || d.Status == RunQueued {
		if err := e.Cancel(e.LiveScope(), a, "dana"); err != nil {
			t.Fatal(err)
		}
		d, _ = e.GetRun(a)
	}
	e.dispatchLocks()
	if !eventVerdict(t, e, b, "deploy-prod") {
		t.Fatalf("a waiter that got the lock was not judged: %+v", stepViewOf(t, e, b, "deploy-prod"))
	}
}
