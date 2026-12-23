package pipelines_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// A grant covers a key by whole segments. A key with an empty, "." or ".." segment is covered by no grant, since a Station's store
// resolves it to another key; a prefix is not matched by a longer name that starts with the same letters; and an exact grant covers
// the key and not what is under it.
func TestAGrantCoversWholeSegmentsOfAPlainKeyOnly(t *testing.T) {
	w := newFlightWorld(t)
	made := w.pipeline(t, w.a, "p")
	for name, c := range map[string]struct {
		grant, ref string
		covered    bool
	}{
		"a key under the prefix":          {"prod/*", "prod/db", true},
		"a key deep under the prefix":     {"prod/*", "prod/eu/db", true},
		"a parent segment":                {"prod/*", "prod/../shared/db", false},
		"an empty segment":                {"prod/*", "prod//x", false},
		"a dot segment":                   {"prod/*", "prod/./x", false},
		"a longer first segment":          {"prod/*", "prod-other/x", false},
		"a trailing slash":                {"prod/*", "prod/", false},
		"the prefix with no key":          {"prod/*", "prod", false},
		"the exact key":                   {"prod/db", "prod/db", true},
		"the exact key and what is under": {"prod/db", "prod/db/x", false},
		"the exact key and its prefix":    {"prod/db", "prod", false},
		"an exact key that climbs":        {"prod/db", "prod/x/../db", false},
		"a deeper prefix":                 {"prod/eu/*", "prod/eu/db", true},
		"a deeper prefix and a sibling":   {"prod/eu/*", "prod/us/db", false},
	} {
		g, err := w.grant(t, "vault", c.grant, "", pipelines.GrantToPipeline, made.ID)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := pipelines.GrantCovers(g, pipelines.SecretRef{Store: "vault", Key: c.ref}); got != c.covered {
			t.Errorf("%s: %q covers %q is %v, want %v", name, c.grant, c.ref, got, c.covered)
		}
		if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.records.RevokeGrant(ctx, u, g.ID) }); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"prod/../*", "prod//x", "./x", "prod/./x", "prod/", "/prod", "prod/../x", "../*", "prod//*"} {
		if _, err := w.grant(t, "vault", key, "", pipelines.GrantToPipeline, made.ID); !errors.Is(err, pipelines.ErrInvalid) {
			t.Errorf("a grant of the key %q: %v", key, err)
		}
	}
}

// pushRead has a push to the repository start the Flights of its linked pipelines and has a Station read the definition at the pushed
// commit for each of the n of them, then reads the step of each: the work each step is given, by the id of its Flight.
func (w *flightWorld) pushRead(t *testing.T, repo uuid.UUID, source string, n int) map[uuid.UUID]pipelines.StepWork {
	t.Helper()
	if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false)); err != nil {
		t.Fatal(err)
	}
	for range n {
		item, fence := w.fix.ClaimQueued(t, w.station)
		r := readResult(fence, source)
		r.Commit, r.RefKind = pushB, pipelines.RefCommit
		if _, err := w.report(t, item, r); err != nil {
			t.Fatal(err)
		}
	}
	out := map[uuid.UUID]pipelines.StepWork{}
	for range n {
		h := w.take(t)
		out[h.work.FlightID] = h.work
	}
	return out
}

const payTokenSource = "defaults: {image: 'registry.example/tool:1'}\non: {push: {}}\nsteps:\n  deploy: {run: make, secrets: {TOKEN: {store: vault, key: apps/pay/robot}}}\n"

// linkedAt links a pipeline to a repository with a definition path of its own.
func (w *flightWorld) linkedAt(t *testing.T, name string, repository uuid.UUID, definition string) error {
	t.Helper()
	in := pipe(name)
	in.PoolID, in.RepositoryID, in.DefinitionPath = w.pool, repository, definition
	in.RepositoryURL = "https://git.example.com/flights-a/" + w.repos.names[repository] + ".git"
	in.Credential = keys.SecretRef{} // the link alone is what is asked about
	return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.records.Create(ctx, u, in)
		return err
	})
}

// A grant to a repository covers the pipelines whose definition paths it names, and not a pipeline a developer links later with another; "any pipeline of the repository" is a choice made out loud, and the entry shows it.
func TestAGrantToARepositoryIsNotPickedUpByAPipelineLinkedLater(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "first", repo)
	g := w.mustGrant(t, "vault", "apps/pay/*", pipelines.GrantToRepository, repo)
	if g.AnyPipeline || len(g.DefinitionPaths) != 1 || g.DefinitionPaths[0] != ".launchway/pipeline.yaml" {
		t.Fatalf("the grant: %+v", g)
	}
	if err := w.linkedAt(t, "later", repo, ".launchway/later.yaml"); err != nil {
		t.Fatal(err)
	}
	got := w.pushRead(t, repo, payTokenSource, 2)
	byName := map[string]pipelines.StepWork{}
	for _, name := range []string{"first", "later"} {
		byName[name] = got[w.flightsOf(t, name)[0].ID]
	}
	if len(byName["first"].Secrets) != 1 || byName["first"].SecretsWithheld != "" {
		t.Errorf("the pipeline the grant named: %+v", byName["first"])
	}
	if len(byName["later"].Secrets) != 0 || byName["later"].SecretsWithheld != pipelines.WithheldNoGrant {
		t.Errorf("the pipeline linked later: %+v", byName["later"])
	}
	// Any pipeline of the repository is its own grant, which says so in the trail.
	wide, err := w.grantNew(t, pipelines.NewGrant{Store: "vault", Key: "apps/any/*", Use: pipelines.UseSecret, TargetKind: pipelines.GrantToRepository, TargetID: repo, AnyPipeline: true})
	if err != nil || !wide.AnyPipeline || len(wide.DefinitionPaths) != 0 {
		t.Fatalf("the grant to any pipeline: %+v %v", wide, err)
	}
	w.checkGrantTrail(t)
}

// checkGrantTrail checks that the entries of the first two grants show what each covers: the paths, and any pipeline.
func (w *flightWorld) checkGrantTrail(t *testing.T) {
	t.Helper()
	rows := w.entriesOf(pipelines.KindSecretGranted)
	if last := string(rows[len(rows)-1].Facts); !strings.Contains(last, `"any_pipeline":true`) {
		t.Errorf("the trail does not show the choice: %s", last)
	}
	if first := string(rows[0].Facts); !strings.Contains(first, `"any_pipeline":false`) || !strings.Contains(first, ".launchway/pipeline.yaml") {
		t.Errorf("the trail does not show the paths: %s", first)
	}
}

// A grant to a repository may name the definition paths it covers, and can not name both them and any pipeline.
func TestAGrantToARepositoryNamesItsDefinitionPathsOrAnyPipeline(t *testing.T) {
	w := newFlightWorld(t)
	repo, seen := w.repository("repo"), w.pipeline(t, w.a, "p")
	for name, in := range map[string]pipelines.NewGrant{
		"the paths and any":            {Store: "vault", Key: "k", TargetKind: pipelines.GrantToRepository, TargetID: repo, AnyPipeline: true, DefinitionPaths: []string{"a.yaml"}},
		"a path that climbs":           {Store: "vault", Key: "k", TargetKind: pipelines.GrantToRepository, TargetID: repo, DefinitionPaths: []string{"../a.yaml"}},
		"paths on a pipeline's grant":  {Store: "vault", Key: "k", TargetKind: pipelines.GrantToPipeline, TargetID: seen.ID, DefinitionPaths: []string{"a.yaml"}},
		"any pipeline on a pipeline's": {Store: "vault", Key: "k", TargetKind: pipelines.GrantToPipeline, TargetID: uuid.New(), AnyPipeline: true},
		"a use that is not one":        {Store: "vault", Key: "k", Use: "write", TargetKind: pipelines.GrantToRepository, TargetID: repo, AnyPipeline: true},
		"neither paths nor any":        {Store: "vault", Key: "k", TargetKind: pipelines.GrantToRepository, TargetID: repo},
		"a pipeline that was not seen": {Store: "vault", Key: "k", TargetKind: pipelines.GrantToPipeline, TargetID: seen.ID},
		"a pipeline seen in part":      {Store: "vault", Key: "k", TargetKind: pipelines.GrantToPipeline, TargetID: seen.ID, Seen: pipelines.PipelineSource{RepositoryURL: seen.RepositoryURL}},
		"what was seen of a pipeline":  {Store: "vault", Key: "k", TargetKind: pipelines.GrantToRepository, TargetID: repo, AnyPipeline: true, Seen: pipelines.PipelineSource{DefinitionPath: "a.yaml"}},
	} {
		if _, err := w.grantNew(t, in); !errors.Is(err, pipelines.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	g, err := w.grantNew(t, pipelines.NewGrant{Store: "vault", Key: "k", TargetKind: pipelines.GrantToRepository, TargetID: repo, DefinitionPaths: []string{"ci/one.yaml"}})
	if err != nil || len(g.DefinitionPaths) != 1 || g.DefinitionPaths[0] != "ci/one.yaml" {
		t.Errorf("the grant: %+v %v", g, err)
	}
}

// Linking a new pipeline to a repository that has grants needs pipelines.credentials; a repository with none does not, and neither does a
// pipeline that is linked to nothing and names no credential.
func TestLinkingAPipelineToARepositoryWithGrantsNeedsTheRight(t *testing.T) {
	w := newFlightWorld(t)
	withGrants, without := w.repository("granted"), w.repository("plain")
	w.mustGrant(t, "vault", "apps/*", pipelines.GrantToRepository, withGrants)
	w.auth.denied[pipelines.PermissionCredentials] = true
	if err := w.linkedAt(t, "p1", withGrants, ".launchway/p1.yaml"); !errors.Is(err, pipelines.ErrNeedsCredentials) {
		t.Errorf("a link to a repository with grants, without the right: %v", err)
	}
	if err := w.linkedAt(t, "p2", without, ".launchway/p2.yaml"); err != nil {
		t.Errorf("a link to a repository with no grants: %v", err)
	}
	delete(w.auth.denied, pipelines.PermissionCredentials)
	if err := w.linkedAt(t, "p3", withGrants, ".launchway/p3.yaml"); err != nil {
		t.Errorf("a link to a repository with grants, with it: %v", err)
	}
}

// The credential that clones a repository is covered by a grant of the use git: with none the pipeline's step and plan are given no
// credential and told no_grant; a grant of the use secret does not cover it, and a grant of the use git covers no secret of a step. A
// pipeline linked to nothing cannot name a credential without pipelines.credentials.
func TestTheCloneCredentialIsGivenOnlyByAGrantOfTheUseGit(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	made := w.linked(t, "p", repo) // names the credential vault apps/git/robot
	w.mustGrantUse(t, pipelines.UseSecret, "vault", "apps/git/*", pipelines.GrantToPipeline, made.ID)
	got := w.pushRead(t, repo, payTokenSource, 1)[w.flightsOf(t, "p")[0].ID]
	if got.Credential != nil || got.CredentialWithheld != pipelines.WithheldNoGrant {
		t.Errorf("the step work with a grant of the wrong use: %+v", got)
	}
	// The plan work of a new Flight is told the same, and a grant of the use git gives the credential.
	w.mustStart(t, w.a, "p", "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	var plan pipelines.PlanWork
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (e error) {
		plan, e = w.flights.HeldPlan(ctx, u, item, fence)
		return e
	}); err != nil || plan.Credential != nil || plan.CredentialWithheld != pipelines.WithheldNoGrant {
		t.Errorf("the plan work: %+v %v", plan, err)
	}
	// What the Flight keeps of the failed read names the grant to give, not a refusal of the Git server.
	if _, err := w.report(t, item, pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeAccessRefused}); err != nil {
		t.Fatal(err)
	}
	said, err := json.Marshal(w.flightsOf(t, "p"))
	if err != nil || !strings.Contains(string(said), `no grant of it covers the pipeline`) || !strings.Contains(string(said), "vault/apps/git/robot") {
		t.Errorf("the problem of the Flight: %s %v", said, err)
	}
	w.mustStart(t, w.a, "p", "")
	w.mustGrantUse(t, pipelines.UseGit, "vault", "apps/git/robot", pipelines.GrantToPipeline, made.ID)
	item, fence = w.fix.ClaimQueued(t, w.station)
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (e error) {
		plan, e = w.flights.HeldPlan(ctx, u, item, fence)
		return e
	}); err != nil || plan.Credential == nil || plan.CredentialWithheld != "" {
		t.Errorf("the plan work after a grant of the use git: %+v %v", plan, err)
	}
}

func TestAPipelineLinkedToNothingNamesACredentialOnlyWithTheRight(t *testing.T) {
	w := newFlightWorld(t)
	w.auth.denied[pipelines.PermissionCredentials] = true
	in := pipe("loose")
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { _, err := w.records.Create(ctx, u, in); return err }); !errors.Is(err, pipelines.ErrNeedsCredentials) {
		t.Errorf("a credential on a pipeline linked to nothing, without the right: %v", err)
	}
	in.Credential = pipelines.SecretRef{}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { _, err := w.records.Create(ctx, u, in); return err }); err != nil {
		t.Errorf("a pipeline with no credential: %v", err)
	}
}

// A pipeline whose address is no longer the repository's own (the repository was renamed, and the old name may be taken by another) is
// treated as linked to nothing when a step is read: no secret and no credential is given, and it is told unlinked.
func TestARenamedRepositoryWithholdsWhatAGrantGaveThePipeline(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	made := w.linked(t, "p", repo)
	w.mustGrant(t, "vault", "apps/*", pipelines.GrantToRepository, repo)
	w.mustGrantUse(t, pipelines.UseGit, "vault", "apps/git/*", pipelines.GrantToPipeline, made.ID)
	if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false)); err != nil {
		t.Fatal(err)
	}
	item, fence := w.fix.ClaimQueued(t, w.station)
	r := readResult(fence, payTokenSource)
	r.Commit, r.RefKind = pushB, pipelines.RefCommit
	if _, err := w.report(t, item, r); err != nil {
		t.Fatal(err)
	}
	w.repos.names[repo] = "renamed"
	h := w.take(t)
	if len(h.work.Secrets) != 0 || h.work.SecretsWithheld != pipelines.WithheldUnlinked || h.work.Credential != nil {
		t.Errorf("the step of a pipeline whose repository was renamed: %+v", h.work)
	}
}

// The secrets withheld from a step are recorded once for the attempt: the step is read once, and a read again is refused and records nothing.
func TestSecretsWithheldAreRecordedOncePerAttempt(t *testing.T) {
	w := newFlightWorld(t)
	_, repo := w.planPush(t, "p", payTokenSource)
	_ = repo
	h := w.take(t)
	if h.work.SecretsWithheld != pipelines.WithheldNoGrant || len(w.entriesOf(pipelines.KindSecretWithheld)) != 1 {
		t.Fatalf("the first read: %+v, %d entries", h.work, len(w.entriesOf(pipelines.KindSecretWithheld)))
	}
	for range 3 {
		err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
			_, e := w.flights.HeldStep(ctx, u, h.item, h.fence)
			return e
		})
		if err == nil {
			t.Fatal("a step was read twice")
		}
	}
	if n := len(w.entriesOf(pipelines.KindSecretWithheld)); n != 1 {
		t.Errorf("%d entries for one attempt", n)
	}
}

// signalRemoved is the job of the signal that a repository was removed for good.
func (w *flightWorld) signalRemoved(t *testing.T, repo uuid.UUID) {
	t.Helper()
	inner, err := json.Marshal(map[string]any{"repository": repo})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(module.SignalBody{Version: 1, Signal: pipelines.SignalRemoved, ID: repo, Payload: inner})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.units.Do(actortest.Job(t.Context(), pipelines.JobUnlink, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error { return pipelines.Unlink(ctx, u, raw) }); err != nil {
		t.Fatal(err)
	}
}

func (w *flightWorld) grantsHeld(t *testing.T) []pipelines.Grant {
	t.Helper()
	var out []pipelines.Grant
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (e error) {
		out, e = w.records.ListGrants(ctx, u, uuid.Nil, 100)
		return e
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// A repository removed for good takes its grants with it, each recorded as revoked with its place given back; a trashed pipeline keeps its
// grants, which are listed and not made, and a restore gets them back; a pipeline purged takes its grants with it.
func TestRemovingATargetRemovesItsGrantsAndAGrantIsNotMadeToATrashedPipeline(t *testing.T) {
	w := newFlightWorld(t)
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingMaxSecretGrants, "3"); err != nil {
		t.Fatal(err)
	}
	repo := w.repository("repo")
	made := w.linked(t, "p", repo)
	w.mustGrant(t, "vault", "apps/*", pipelines.GrantToRepository, repo)
	w.mustGrant(t, "vault", "apps/two", pipelines.GrantToRepository, repo)
	w.mustGrant(t, "vault", "apps/own", pipelines.GrantToPipeline, made.ID)
	if _, err := w.grant(t, "vault", "apps/more", "", pipelines.GrantToPipeline, made.ID); !errors.Is(err, pipelines.ErrGrantLimit) {
		t.Fatalf("the limit: %v", err)
	}
	w.signalRemoved(t, repo)
	if held := w.grantsHeld(t); len(held) != 1 || held[0].TargetKind != pipelines.GrantToPipeline {
		t.Fatalf("the grants after the repository was removed: %+v", held)
	}
	if rows := w.entriesOf(pipelines.KindSecretRevoked); len(rows) != 2 {
		t.Errorf("the entries of what was taken away: %d", len(rows))
	}
	// Two places were given back: two more grants fit and a third does not.
	w.mustGrant(t, "vault", "apps/b1", pipelines.GrantToPipeline, made.ID)
	w.mustGrant(t, "vault", "apps/b2", pipelines.GrantToPipeline, made.ID)
	if _, err := w.grant(t, "vault", "apps/b3", "", pipelines.GrantToPipeline, made.ID); !errors.Is(err, pipelines.ErrGrantLimit) {
		t.Errorf("the places given back: %v", err)
	}
	w.checkTrashKeepsGrants(t, made)
	for i := range 3 {
		w.mustGrant(t, "vault", fmt.Sprintf("apps/c%d", i), pipelines.GrantToRepository, w.repository(fmt.Sprintf("r%d", i)))
	}
}

// checkTrashKeepsGrants trashes the pipeline: its grants stay, listed, and none is made to it; a restore gets them back, and a purge takes
// them away with their places.
func (w *flightWorld) checkTrashKeepsGrants(t *testing.T, made pipelines.Pipeline) {
	t.Helper()
	var trashed pipelines.Pipeline
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (e error) {
		live, e := w.records.Find(ctx, u, "p")
		if e != nil {
			return e
		}
		trashed, e = w.records.Trash(ctx, u, made.ID, live.Version)
		return e
	}); err != nil {
		t.Fatal(err)
	}
	if n := len(w.grantsHeld(t)); n != 3 {
		t.Errorf("the grants of a trashed pipeline: %d", n)
	}
	if _, err := w.grant(t, "vault", "apps/trashed", "", pipelines.GrantToPipeline, made.ID); !errors.Is(err, pipelines.ErrNotFound) {
		t.Errorf("a grant to a trashed pipeline: %v", err)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, e := w.records.Restore(ctx, u, made.ID, trashed.Version)
		return e
	}); err != nil {
		t.Fatal(err)
	}
	if n := len(w.grantsHeld(t)); n != 3 {
		t.Errorf("the grants after a restore: %d", n)
	}
	// A purge takes the grants with it, and their places.
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		live, e := w.records.Find(ctx, u, "p")
		if e != nil {
			return e
		}
		again, e := w.records.Trash(ctx, u, made.ID, live.Version)
		if e != nil {
			return e
		}
		return w.records.Purge(ctx, u, made.ID, again.Version, "p")
	}); err != nil {
		t.Fatal(err)
	}
	if n := len(w.grantsHeld(t)); n != 0 {
		t.Errorf("the grants after a purge: %d", n)
	}
}

// Grants made at once take the last place once: with one place left, ten grants in parallel leave exactly one.
func TestConcurrentGrantsTakeTheLastPlaceOnce(t *testing.T) {
	w := newFlightWorld(t)
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingMaxSecretGrants, "2"); err != nil {
		t.Fatal(err)
	}
	made := w.pipeline(t, w.a, "p")
	w.mustGrant(t, "vault", "apps/held", pipelines.GrantToPipeline, made.ID)
	const racers = 10
	errs := make(chan error, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := w.grant(t, "vault", fmt.Sprintf("apps/racer-%d", i), "", pipelines.GrantToPipeline, made.ID)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	var won, refused int
	for err := range errs {
		switch {
		case err == nil:
			won++
		case errors.Is(err, pipelines.ErrGrantLimit):
			refused++
		default:
			t.Errorf("a grant failed for another reason: %v", err)
		}
	}
	if won != 1 || refused != racers-1 || len(w.grantsHeld(t)) != 2 {
		t.Errorf("%d won, %d refused, %d held", won, refused, len(w.grantsHeld(t)))
	}
}
