package pipelines_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// One who holds every permission but pipelines.credentials (a person's agent, among others) makes and changes pipelines, and brings none to a
// secret it did not have, by any of the ways there are; each of the ways is open to one who holds it.
func TestWhateverBringsAPipelineToASecretNeedsTheRight(t *testing.T) {
	other := keys.SecretRef{Store: "vault", Key: "apps/git/other", Field: "token"}
	for name, c := range map[string]struct {
		change func(granted uuid.UUID) pipelines.Change
		bare   bool   // the pipeline names no credential
		linked string // the repository the pipeline is linked to before, empty for none
		own    bool   // the pipeline itself has a grant
		needs  bool
	}{
		"another credential":           {func(uuid.UUID) pipelines.Change { return pipelines.Change{Credential: &other} }, false, "plain", false, true},
		"no credential":                {func(uuid.UUID) pipelines.Change { return pipelines.Change{Credential: &keys.SecretRef{}} }, false, "plain", false, false},
		"other refs":                   {func(uuid.UUID) pipelines.Change { return pipelines.Change{SecretRefs: &[]string{"refs/heads/next"}} }, false, "plain", false, true},
		"another file, with no grants": {func(uuid.UUID) pipelines.Change { return pipelines.Change{DefinitionPath: ptr("ci/b.yaml")} }, true, "plain", false, false},
		"another file, read with a credential": {func(uuid.UUID) pipelines.Change {
			return pipelines.Change{DefinitionPath: ptr("config/production.env")}
		}, false, "", false, true},
		"the same file, read with a credential": {func(uuid.UUID) pipelines.Change {
			return pipelines.Change{DefinitionPath: ptr(".launchway/pipeline.yaml")}
		}, false, "", false, false},
		"another file of a repository with grants": {func(uuid.UUID) pipelines.Change { return pipelines.Change{DefinitionPath: ptr("ci/b.yaml")} }, true, "granted", false, true},
		"a link to a repository with grants": {func(id uuid.UUID) pipelines.Change {
			return pipelines.Change{RepositoryID: &id, RepositoryURL: ptr("https://git.example.com/flights-a/granted.git")}
		}, false, "", false, true},
		"a link that wakes the grants of the pipeline": {func(id uuid.UUID) pipelines.Change {
			return pipelines.Change{RepositoryID: &id, RepositoryURL: ptr("https://git.example.com/flights-a/plain.git")}
		}, false, "", true, true},
		"what has nothing to do with secrets": {func(uuid.UUID) pipelines.Change { return pipelines.Change{Archived: ptr(true)} }, false, "granted", true, false},
		"a link taken off":                    {func(uuid.UUID) pipelines.Change { return pipelines.Change{RepositoryID: ptr(uuid.Nil)} }, false, "granted", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFlightWorld(t)
			repos := map[string]uuid.UUID{"granted": w.repository("granted"), "plain": w.repository("plain")}
			w.mustGrant(t, "vault", "apps/*", pipelines.GrantToRepository, repos["granted"])
			var p pipelines.Pipeline
			if c.linked != "" {
				p = w.linked(t, "p", repos[c.linked])
			} else {
				p = w.createPlain(t, w.a, pipe("p"))
			}
			if c.bare {
				p = w.change(t, p, pipelines.Change{Credential: &keys.SecretRef{}})
			}
			if c.own {
				w.mustGrant(t, "vault", "apps/own", pipelines.GrantToPipeline, p.ID)
			}
			target := repos["granted"]
			if c.own && c.linked == "" {
				target = repos["plain"]
			}
			var proof pipelines.Proof
			update := func() error {
				return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
					change := c.change(target)
					change.Proof = proof
					_, err := w.records.Update(ctx, u, p.ID, p.Version, change)
					return err
				})
			}
			w.auth.denied[pipelines.PermissionCredentials] = true
			err := update()
			if c.needs != errors.Is(err, pipelines.ErrNeedsCredentials) || !c.needs && err != nil {
				t.Fatalf("without the right: %v, needs it: %v", err, c.needs)
			}
			if c.needs {
				delete(w.auth.denied, pipelines.PermissionCredentials)
				if err = update(); !errors.Is(err, pipelines.ErrNeedsProof) {
					t.Errorf("with the right and no proof: %v", err)
				}
				proof = proved
				if err = update(); err != nil {
					t.Errorf("with the right and a proof: %v", err)
				}
			}
		})
	}
}
