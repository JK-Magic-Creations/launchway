package pipelines_test

import (
	"context"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// reach is which of a few refs of a repository whose default branch is main the granted secrets can reach, without their prefixes.
func (w *flightWorld) reach(t *testing.T, repository uuid.UUID) string {
	t.Helper()
	var got map[string]bool
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		_, got, err = pipelines.SecretsReach(ctx, u, repository, "main", []string{"refs/heads/main", "refs/heads/live", "refs/heads/topic", "refs/tags/main", "refs/tags/v1"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return strings.Join(slices.Sorted(maps.Keys(got)), " ")
}

// Secrets reach the default branch and the refs named for them, from the moment something is granted, and until nothing is. What can be
// brought back with no new decision counts: a pipeline that is archived or in the trash, and a grant no pipeline uses yet.
func TestSecretsReachTheRefsTheStepsAreGivenThemOn(t *testing.T) {
	w := newFlightWorld(t)
	repo, other := w.repository("repo"), w.repository("other")
	is := func(what, want string) {
		t.Helper()
		if got := w.reach(t, repo); got != want {
			t.Errorf("%s: %q, want %q", what, got, want)
		}
	}
	p := w.linked(t, "p", repo)
	w.setSecretRefs(t, p, []string{"refs/heads/live", "refs/tags/v*"})
	is("nothing is granted", "")
	w.mustGrantUse(t, pipelines.UseGit, "vault", "apps/git/*", pipelines.GrantToPipeline, p.ID)
	is("the credential to clone with is granted, which no step is given", "")
	w.mustGrant(t, "vault", "k", pipelines.GrantToPipeline, w.linked(t, "elsewhere", other).ID)
	is("a pipeline of another repository is granted one", "")
	g := w.mustGrant(t, "vault", "k", pipelines.GrantToPipeline, p.ID)
	const all = "refs/heads/live refs/heads/main refs/tags/v1"
	is("the pipeline is granted one", all)
	yes := true
	p = w.change(t, w.found(t, "p"), pipelines.Change{Archived: &yes})
	is("the pipeline is archived", all)
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.records.Trash(ctx, u, p.ID, p.Version)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	is("the pipeline is in the trash", all)
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.records.RevokeGrant(ctx, u, g.ID) }); err != nil {
		t.Fatal(err)
	}
	is("the grant is taken away", "")
	if _, err := w.grantNew(t, pipelines.NewGrant{Store: "vault", Key: "k", TargetKind: pipelines.GrantToRepository, TargetID: repo, DefinitionPaths: []string{"nobody.yaml"}}); err != nil {
		t.Fatal(err)
	}
	is("the repository is granted one for a file no pipeline reads", "refs/heads/main")
}

func (w *flightWorld) found(t *testing.T, name string) (p pipelines.Pipeline) {
	t.Helper()
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		p, err = w.records.Find(ctx, u, name)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return p
}
