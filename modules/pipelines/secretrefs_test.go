package pipelines_test

import (
	"context"
	"maps"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// Which refs may use secrets is asked of every pipeline linked to the repository, archived ones and those in the trash included, by the
// same reading of a pattern as the hand-out of the secrets: a star, and two, stay within one part of the name.
func TestTheRefsThatMayUseSecretsAreThoseOfEveryPipelineThatCanComeToRun(t *testing.T) {
	w := newFlightWorld(t)
	repo, other := w.repository("repo"), w.repository("other")
	first := w.linked(t, "first", repo)
	w.setSecretRefs(t, first, []string{"refs/heads/release/**", "refs/tags/v*"})
	archived := w.linked(t, "archived", repo)
	w.setSecretRefs(t, archived, []string{"refs/heads/old", "refs/heads/release/*"})
	trashed := w.linked(t, "trashed", repo)
	w.setSecretRefs(t, trashed, []string{"refs/heads/gone"})
	elsewhere := w.linked(t, "elsewhere", other)
	w.setSecretRefs(t, elsewhere, []string{"refs/heads/*"})
	yes := true
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		if _, err := w.records.Update(ctx, u, archived.ID, archived.Version+1, pipelines.Change{Archived: &yes}); err != nil {
			return err
		}
		_, err := w.records.Trash(ctx, u, trashed.ID, trashed.Version+1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	asked := []string{"refs/heads/main", "refs/tags/main", "refs/heads/release/1", "refs/heads/release/1/2", "refs/heads/release", "refs/tags/v2", "refs/heads/v2", "refs/heads/old", "refs/heads/gone", "refs/heads/topic"}
	among := func(repository uuid.UUID) (got map[string]string) {
		if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
			got, _, err = pipelines.SecretsReach(ctx, u, repository, "main", asked)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return got
	}
	want := map[string]string{"refs/heads/release/1": "first", "refs/tags/v2": "first", "refs/heads/old": "archived", "refs/heads/gone": "trashed", "refs/heads/main": "first"}
	if got := among(repo); !maps.Equal(got, want) {
		t.Errorf("the refs %v, want %v", got, want)
	}
	if got := among(uuid.New()); len(got) != 0 {
		t.Errorf("a repository no pipeline is linked to: %v", got)
	}
}
