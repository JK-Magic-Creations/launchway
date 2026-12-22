package pipelines_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

func (w *flightWorld) change(t *testing.T, p pipelines.Pipeline, c pipelines.Change) pipelines.Pipeline {
	t.Helper()
	var out pipelines.Pipeline
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.records.Update(ctx, u, p.ID, p.Version, c)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// planWork starts a Flight and reads its plan as the Station that claims it.
func (w *flightWorld) planWork(t *testing.T, name string) pipelines.PlanWork {
	t.Helper()
	w.mustStart(t, w.a, name, "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	var plan pipelines.PlanWork
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (err error) {
		plan, err = w.flights.HeldPlan(ctx, u, item, fence)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return plan
}

// clearings are the changes the ledger says took a credential off.
func (w *flightWorld) clearings() []string {
	var out []string
	for _, e := range w.entriesOf(pipelines.KindChanged) {
		if _, by, ok := strings.Cut(string(e.Facts), `"cleared_by":"`); ok {
			out = append(out, by[:strings.Index(by, `"`)])
		}
	}
	return out
}

// A credential is named for the place the pipeline reads from. A change of the address, however small, takes it off, so that a grant made
// for one place never sends it to another, and the Station that reads the next plan is given the new address and no credential.
func TestAChangeOfTheAddressTakesTheCredentialOff(t *testing.T) {
	const was = "https://git.example.com/acme/shop.git"
	for name, to := range map[string]string{
		"the host": "https://git.example.net/acme/shop.git", "the path": "https://git.example.com/other/shop.git", "the port": "https://git.example.com:8443/acme/shop.git",
		"the end of the path": "https://git.example.com/acme/shop",
	} {
		t.Run(name, func(t *testing.T) {
			w := newFlightWorld(t)
			in := pipe("shop")
			in.RepositoryURL, in.PoolID = was, w.pool
			made := w.createPlain(t, w.a, in)
			w.mustGrantUse(t, pipelines.UseGit, "vault", "apps/git/*", pipelines.GrantToPipeline, made.ID)
			if got := w.planWork(t, "shop"); got.Credential == nil {
				t.Fatalf("the credential is not given before the change: %+v", got)
			}
			if got := w.change(t, made, pipelines.Change{RepositoryURL: ptr(was), DefaultBranch: ptr("release")}); got.Credential != made.Credential {
				t.Errorf("another change took the credential off: %+v", got)
			} else {
				made = got
			}
			if got := w.change(t, made, pipelines.Change{RepositoryURL: &to}); got.Credential != (keys.SecretRef{}) || got.RepositoryURL != to {
				t.Errorf("the pipeline after the change: %+v", got)
			}
			if got := w.planWork(t, "shop"); got.RepositoryURL != to || got.Credential != nil {
				t.Errorf("the Station is sent to %s with the credential %+v", got.RepositoryURL, got.Credential)
			}
			if got := w.clearings(); !slices.Equal(got, []string{"repository_url"}) {
				t.Errorf("the ledger: %v", got)
			}
		})
	}
}

// The link is part of the place: taking it off takes the credential off, and so does the removal of the repository for good, whose name
// another repository may take. A credential given in the change itself stays.
func TestAChangeOfTheLinkTakesTheCredentialOff(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	unlinked, removed, renamed := w.linked(t, "unlinked", repo), w.linked(t, "removed", repo), w.linked(t, "renamed", repo)
	if got := w.change(t, unlinked, pipelines.Change{RepositoryID: ptr(uuid.Nil)}); got.Credential != (keys.SecretRef{}) {
		t.Errorf("a pipeline that is no longer linked keeps %+v", got.Credential)
	}
	if got := w.change(t, renamed, pipelines.Change{RepositoryID: ptr(uuid.Nil), Credential: &renamed.Credential}); got.Credential != renamed.Credential {
		t.Errorf("a change that names the credential: %+v", got.Credential)
	}
	w.signalRemoved(t, repo)
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		got, err := w.records.Find(ctx, u, removed.Name)
		if err == nil && (got.Credential != (keys.SecretRef{}) || got.RepositoryID != uuid.Nil) {
			t.Errorf("the pipeline of a removed repository: %+v", got)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got := w.clearings(); !slices.Equal(got, []string{"repository", "repository"}) {
		t.Errorf("the ledger: %v", got)
	}
}

// The repository of a pipeline may be gone from the Git module before the pipeline is told: no credential is sent to its address then.
func TestThePipelineOfARepositoryThatIsGoneIsGivenNoCredential(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	made := w.linked(t, "p", repo)
	w.mustGrantUse(t, pipelines.UseGit, "vault", "apps/git/*", pipelines.GrantToPipeline, made.ID)
	if got := w.planWork(t, "p"); got.Credential == nil {
		t.Fatalf("before: %+v", got)
	}
	delete(w.repos.names, repo)
	if got := w.planWork(t, "p"); got.Credential != nil || got.CredentialWithheld != pipelines.WithheldUnlinked {
		t.Errorf("after: %+v", got)
	}
}

// The answer of the change says that the credential was taken off, and of any other change does not.
func TestTheAnswerSaysTheCredentialWasTakenOff(t *testing.T) {
	s := newServer(t)
	created := s.call(t, "POST", "", payments)
	other := s.call(t, "PATCH", "/payments", `{"default_branch":"release"}`, "If-Match", created.etag)
	if other.status != 200 || other.body["credential"] == nil || other.body["credential_cleared"] != nil {
		t.Fatalf("another change: %d %v", other.status, other.body)
	}
	got := s.call(t, "PATCH", "/payments", `{"repository_url":"https://git.example.net/acme/payments.git"}`, "If-Match", other.etag)
	if cleared, ok := got.body["credential_cleared"].(bool); !ok || got.status != 200 || got.body["credential"] != nil || !cleared {
		t.Errorf("a change of the address: %d %v", got.status, got.body)
	}
}
