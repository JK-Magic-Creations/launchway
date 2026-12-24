package projectsfix_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/projectsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Tie leaves two Projects each other's parent, which is what the part itself never writes; a tree without children has only its tops.
func TestTieMakesTwoProjectsEachOthersParent(t *testing.T) {
	cell, url := wall.NewCellAt(t)
	scope := wall.NewOrganization(t, cell, "tied")
	org := scope.Organization().ID()
	at := time.Date(2027, 5, 6, 0, 0, 0, 0, time.UTC)
	tree := projectsfix.WriteTree(t, url, org, projectsfix.Tree{Tops: 2}, at)
	first, second := projectsfix.IDOf(tree.Top, 0), projectsfix.IDOf(tree.Top, 1)
	svc, err := projects.New(projects.Config{Recorder: recordtest.Memory(), Clock: clock.NewFake(at)})
	if err != nil {
		t.Fatal(err)
	}
	parent := func(id uuid.UUID) (p uuid.UUID) {
		t.Helper()
		if err := wall.InOrg(t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
			got, err := svc.Get(ctx, tx, scope, id)
			p = got.Parent
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if a, b := parent(first), parent(second); a != uuid.Nil || b != uuid.Nil {
		t.Fatalf("two tops have the parents %v and %v", a, b)
	}
	projectsfix.Tie(t, url, org, first, second)
	if a, b := parent(first), parent(second); a != second || b != first {
		t.Errorf("tied, their parents are %v and %v", a, b)
	}
}
