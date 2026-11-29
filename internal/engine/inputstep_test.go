package engine

import (
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

const asking = `
pipeline: ask
steps:
  build: {image: x, run: b}
  ask:
    kind: input
    needs: build
    message: Which version?
    approvers: { users: [sam] }
    timeout: 1h
    on_timeout: default
    inputs:
      version: { type: string, pattern: '^v[0-9]+$', default: v1 }
  ship: {image: x, run: s, needs: ask}
`

func toInput(t *testing.T, e *Engine, pipe string) string {
	t.Helper()
	id := create(t, e, pipe, onMain)
	ok(t, e, take(t, e), nil)
	want(t, statuses(t, e, id), "run", "running", "build", "succeeded", "ask", "waiting", "ship", "pending")
	return id
}

func TestInputStepAnswered(t *testing.T) {
	e, clk := newEngine(t)
	id := toInput(t, e, asking)
	none(t, e) // an input step is never handed to a runner
	if as, err := e.Approvals(); err != nil || len(as) != 1 || as[0].Kind != pipeline.KindInput || as[0].Ask == nil || as[0].Message != "Which version?" {
		t.Fatalf("the waiting list: %+v %v", as, err)
	}
	if _, err := e.Answer(e.LiveScope(), id, "ask", Decider{Actor: "eve"}, map[string]string{"version": "v2"}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("someone the step does not name: %v", err)
	}
	var ie pipeline.InputErrors
	if _, err := e.Answer(e.LiveScope(), id, "ask", Decider{Actor: "sam"}, map[string]string{"version": "latest"}); !errors.As(err, &ie) || ie["version"] == "" {
		t.Fatalf("an answer that does not match its pattern: %v", err)
	}
	if err := e.Decide(e.LiveScope(), id, "ask", true, "sam", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("an input step is not decided: %v", err)
	}
	clk.Add(time.Minute)
	got, err := e.Answer(e.LiveScope(), id, "ask", Decider{Actor: "sam"}, map[string]string{"version": "v7"})
	if err != nil || got.Answers["version"] != "v7" {
		t.Fatalf("answer: %+v %v", got, err)
	}
	want(t, statuses(t, e, id), "run", "running", "ask", "succeeded", "ship", "queued")
	s := stepOf(t, e, id, "ask")
	if s.Outputs["version"] != "v7" || s.DecidedBy != "sam" {
		t.Fatalf("outputs %+v", s)
	}
	if _, err := e.Answer(e.LiveScope(), id, "ask", Decider{Actor: "sam"}, map[string]string{"version": "v8"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("answered twice: %v", err)
	}
}

func TestInputStepDefaultsOnTimeout(t *testing.T) {
	e, clk := newEngine(t)
	id := toInput(t, e, asking)
	clk.Add(2 * time.Hour)
	e.expireWaits()
	s := stepOf(t, e, id, "ask")
	if s.Status != StepSucceeded || s.Outputs["version"] != "v1" || s.DecidedBy != InputDefaultActor {
		t.Fatalf("after the deadline: %+v", s)
	}
}

func TestInputStepFailsOnTimeoutByDefault(t *testing.T) {
	e, clk := newEngine(t)
	id := toInput(t, e, `
pipeline: ask
steps:
  build: {image: x, run: b}
  ask:
    kind: input
    needs: build
    message: Which?
    timeout: 1h
    inputs:
      version: { type: string, default: v1 }
  ship: {image: x, run: s, needs: ask}
`)
	clk.Add(2 * time.Hour)
	e.expireWaits()
	if s := stepOf(t, e, id, "ask"); s.Status != StepFailed {
		t.Fatalf("after the deadline: %+v", s)
	}
}

func TestInputStepStarterMayNotAnswerAGate(t *testing.T) {
	no := false
	clk := &clock{t: time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)}
	e, err := Open(Options{Database: testdb.New(t), LeaseTTL: ttl, Now: clk.Now, AllowSelfApproval: &no})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	id := toInput(t, e, `
pipeline: ask
steps:
  build: {image: x, run: b}
  ask:
    kind: input
    needs: build
    message: Which?
    approvers: { users: [dana, sam] }
    inputs:
      version: { type: string, default: v1 }
  ship: {image: x, run: s, needs: ask}
`)
	if _, err := e.Answer(e.LiveScope(), id, "ask", Decider{Actor: "dana"}, nil); !errors.Is(err, ErrForbidden) {
		t.Fatalf("the person who started the Flight answered a gated step: %v", err)
	}
	if _, err := e.Answer(e.LiveScope(), id, "ask", Decider{Actor: "sam"}, nil); err != nil {
		t.Fatal(err)
	}
}
