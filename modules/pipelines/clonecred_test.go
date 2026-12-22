package pipelines_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// heldPlanOf reads the plan item as the Station does.
func (w *flightWorld) heldPlanOf(t *testing.T, item uuid.UUID, fence int64) pipelines.PlanWork {
	t.Helper()
	var got pipelines.PlanWork
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (err error) {
		got, err = w.flights.HeldPlan(ctx, u, item, fence)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return got
}

// reads is what the kernel's verifier, the one the Git door asks, says a credential reads in the scope's Organization.
func (w *flightWorld) reads(t *testing.T, scope tenancy.Scope, text string) (stations.ReadGrant, error) {
	t.Helper()
	var grant stations.ReadGrant
	err := wall.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		var verr error
		grant, verr = w.fix.Queue.VerifyRead(ctx, tx, scope, text)
		return verr
	})
	return grant, err
}

// hostedPlanItem starts a Flight of a pipeline linked to a hosted repository and has the Station claim and read its plan item.
func (w *flightWorld) hostedPlanItem(t *testing.T) (repo uuid.UUID, item uuid.UUID, fence int64, got pipelines.PlanWork) {
	t.Helper()
	repo = w.repository("repo")
	w.linked0(t, "p", repo)
	w.mustStart(t, w.a, "p", "")
	item, fence = w.fix.ClaimQueued(t, w.station)
	return repo, item, fence, w.heldPlanOf(t, item, fence)
}

// linked0 is linked for a pipeline that names no credential.
func (w *flightWorld) linked0(t *testing.T, name string, repository uuid.UUID) pipelines.Pipeline {
	t.Helper()
	in := pipe(name)
	in.Credential = keys.SecretRef{}
	in.PoolID, in.RepositoryID = w.pool, repository
	in.RepositoryURL = "https://git.example.com/flights-a/" + w.repos.names[repository] + ".git"
	return w.createPlain(t, w.a, in)
}

// The plan item of a Flight of a hosted repository carries a credential that reads that one repository, bound to the Station that holds
// the item, and the trail says it was given for the Flight without ever holding it. Another Organization's verifier refuses it, and it dies
// with the item.
func TestAHostedRepositorysPlanWorkCarriesACredentialForThatRepositoryOnlyWhileTheItemIsHeld(t *testing.T) {
	w := newFlightWorld(t)
	repo, item, fence, got := w.hostedPlanItem(t)
	if got.CloneToken == "" || got.Credential != nil {
		t.Fatalf("the plan work of a hosted repository: %+v", got)
	}
	grant, err := w.reads(t, w.a, got.CloneToken)
	if err != nil || grant.Repository != repo || grant.Station != w.station.ID || grant.Item != item {
		t.Fatalf("what the credential reads: %+v %v", grant, err)
	}
	if _, err = w.reads(t, w.b, got.CloneToken); !errors.Is(err, stations.ErrReadRefused) {
		t.Errorf("the other Organization: %v", err)
	}
	w.entriesNameTheReadAndNeverHoldIt(t, got.CloneToken, repo, item)
	if _, err = w.report(t, item, readResult(fence, threeSteps)); err != nil {
		t.Fatal(err)
	}
	if _, err = w.reads(t, w.a, got.CloneToken); !errors.Is(err, stations.ErrReadRefused) {
		t.Errorf("after the item finished: %v", err)
	}
}

// The credential ends with the lease: past it the verifier refuses, and the item a second Station takes gives a credential of its own while
// the first one stays dead.
func TestTheCredentialOfAHeldItemEndsWithTheLeaseAndIsNotTheNextHoldersOne(t *testing.T) {
	w := newFlightWorld(t)
	_, item, _, got := w.hostedPlanItem(t)
	w.clk.Advance(24 * time.Hour)
	w.fix.Advance(24 * time.Hour)
	if _, err := w.reads(t, w.a, got.CloneToken); !errors.Is(err, stations.ErrReadRefused) {
		t.Fatalf("after the lease: %v", err)
	}
	second := w.fix.JoinPool(t, w.pool)
	again, fence := w.fix.ClaimQueued(t, second)
	if again != item {
		t.Fatalf("the second Station claimed %v, not the item %v", again, item)
	}
	if _, err := w.reads(t, w.a, got.CloneToken); !errors.Is(err, stations.ErrReadRefused) {
		t.Errorf("the first Station's credential after the item moved: %v", err)
	}
	// The first Station no longer holds the item, so it is given no credential.
	err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		_, e := w.flights.HeldPlan(ctx, u, item, fence)
		return e
	})
	if err == nil {
		t.Error("a Station that does not hold the item read it")
	}
}

// A step item carries its own credential, which dies when the step ends; the plan's does not serve the step.
func TestAStepOfAHostedRepositoryCarriesItsOwnCredential(t *testing.T) {
	w := newFlightWorld(t)
	repo, planItem, planFence, plan := w.hostedPlanItem(t)
	if _, err := w.report(t, planItem, readResult(planFence, "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n")); err != nil {
		t.Fatal(err)
	}
	h := w.take(t)
	if h.work.CloneToken == "" || h.work.CloneToken == plan.CloneToken {
		t.Fatalf("the step's credential: %+v", h.work)
	}
	if grant, err := w.reads(t, w.a, h.work.CloneToken); err != nil || grant.Repository != repo || grant.Item != h.item {
		t.Fatalf("what it reads: %+v %v", grant, err)
	}
	w.mustEnd(t, h, okResult(h))
	if _, err := w.reads(t, w.a, h.work.CloneToken); !errors.Is(err, stations.ErrReadRefused) {
		t.Errorf("after the step ended: %v", err)
	}
}

// No credential is made where the installation does not host the repository the pipeline reads, where the pipeline names its own, and for a
// step that clones nothing.
func TestNoCredentialIsMadeWhereTheRunHasNoUseForOne(t *testing.T) {
	steps := "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n"
	for name, c := range map[string]struct {
		make   func(t *testing.T, w *flightWorld)
		source string
		plan   bool
	}{
		"a pipeline linked to nothing": {func(t *testing.T, w *flightWorld) {
			in := pipe("p")
			in.Credential, in.PoolID = keys.SecretRef{}, w.pool
			w.createPlain(t, w.a, in)
		}, steps, true},
		"a repository no longer at the address": {func(t *testing.T, w *flightWorld) {
			repo := w.repository("repo")
			w.linked0(t, "p", repo)
			w.repos.names[repo] = "renamed"
		}, steps, true},
		"a pipeline with a credential of its own": {func(t *testing.T, w *flightWorld) { w.linked(t, "p", w.repository("repo")) }, steps, true},
		"a step that clones nothing": {func(t *testing.T, w *flightWorld) { w.linked0(t, "p", w.repository("repo")) },
			"checkout: false\n" + steps, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFlightWorld(t)
			c.make(t, w)
			w.mustStart(t, w.a, "p", "")
			item, fence := w.fix.ClaimQueued(t, w.station)
			got := w.heldPlanOf(t, item, fence)
			if c.plan && got.CloneToken != "" {
				t.Errorf("the plan work was given a credential: %+v", got)
			}
			if _, err := w.report(t, item, readResult(fence, c.source)); err != nil {
				t.Fatal(err)
			}
			if h := w.take(t); h.work.CloneToken != "" {
				t.Errorf("the step work was given a credential: %+v", h.work)
			}
		})
	}
}

// entriesNameTheReadAndNeverHoldIt checks the trail: one entry says what was given, to which Station, and no entry holds the text.
func (w *flightWorld) entriesNameTheReadAndNeverHoldIt(t *testing.T, text string, repo, item uuid.UUID) {
	t.Helper()
	entries := w.entriesOf(pipelines.KindCloneCredential)
	if len(entries) != 1 {
		t.Fatalf("the entries of the credential: %+v", entries)
	}
	for _, want := range []string{repo.String(), item.String(), w.station.ID.String()} {
		if !strings.Contains(string(entries[0].Facts), want) {
			t.Errorf("the entry does not name %s: %s", want, entries[0].Facts)
		}
	}
	for _, e := range w.rec.Entries() {
		if strings.Contains(string(e.Facts), text) || strings.Contains(string(e.Facts), "lwj_") {
			t.Errorf("an entry holds the credential: %s", e.Kind)
		}
	}
}
