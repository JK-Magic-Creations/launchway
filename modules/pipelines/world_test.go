package pipelines_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

var person = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60")

// world is the module loaded in a cell with two Organizations, each with its own pipelines and its own setting.
type world struct {
	r     *pipelines.Records
	cell  *wall.Cell
	a, b  tenancy.Scope
	rec   *recordtest.MemoryRecorder
	units worktest.Units
}

func newWorld(t *testing.T) *world {
	t.Helper()
	started := moduletest.Start(t, pipelines.Module{}, gitStub{})
	man := pipelines.Module{}.Manifest()
	cell, _ := wall.NewCellWith(t, wall.Pool{Settings: started.Set},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))
	rec := recordtest.Memory()
	if err := started.Set.DeclareKinds(rec.Registry()); err != nil {
		t.Fatal(err)
	}
	return &world{
		r: pipelines.New(started.Set.Settings(pipelines.Name)).WithAuthorizer(&fakeAuth{denied: map[string]bool{}}), cell: cell,
		a: wall.NewOrganization(t, cell, "pipelines-a"), b: wall.NewOrganization(t, cell, "pipelines-b"), rec: rec,
		units: worktest.Units{Module: man.Name, Recorder: rec, Checker: wall.Checker(t, cell)},
	}
}

// do runs fn in a unit of the module for the Organization of scope, as a person.
func (w *world) do(t *testing.T, scope tenancy.Scope, readOnly bool, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	return w.units.Do(actortest.User(t.Context(), person, uuid.New()), scope, readOnly, fn)
}

func (w *world) create(t *testing.T, scope tenancy.Scope, in pipelines.NewPipeline) (pipelines.Pipeline, error) {
	t.Helper()
	var p pipelines.Pipeline
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		p, err = w.r.Create(ctx, u, in)
		return err
	})
	return p, err
}

// pipe is a pipeline a repository's address names, with a reference to its credential.
func pipe(name string) pipelines.NewPipeline {
	return pipelines.NewPipeline{
		Name: name, RepositoryURL: "https://git.example.com/acme/" + name + ".git",
		Credential: keys.SecretRef{Store: "vault", Key: "apps/git/robot", Field: "token"},
		Proof:      proved,
	}
}

// proved is the proof of one who used a passkey a moment ago.
func proved() error { return nil }

func (w *world) mustCreate(t *testing.T, scope tenancy.Scope, in pipelines.NewPipeline) pipelines.Pipeline {
	t.Helper()
	p, err := w.create(t, scope, in)
	if err != nil {
		t.Fatalf("create %s: %v", in.Name, err)
	}
	return p
}

func (w *world) kinds() []string {
	var out []string
	for _, r := range w.rec.Entries() {
		out = append(out, string(r.Kind))
	}
	return out
}
