package moduletest_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/examplemodule"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The helper loads and starts the modules as the server does, and hands what a module's start needs.
func TestModulesAreLoadedAndStartedAsTheServerDoes(t *testing.T) {
	started := moduletest.Start(t, examplemodule.Module{})
	if names := started.Set.Names(); len(names) != 1 || names[0] != "example" || started.Jobs == nil || len(started.API()) != 1 {
		t.Errorf("started %v", names)
	}
	if d := moduletest.Deps(); d.Jobs == nil || d.Clock == nil || d.Logger == nil {
		t.Errorf("the deps: %+v", d)
	}
}

// A module's migrations are read twice: by module.Load when the server loads the manifest, and by the data layer's runner when
// it applies them. The two take the same names of files, so a module the manifest accepts is one the runner can apply, and the
// other way round: the plain form, the one that runs outside a transaction and the index built partition by partition.
func TestTheManifestTakesTheFilesTheRunnerTakes(t *testing.T) {
	names := []string{
		"0001_notes.sql", "0001_notes.notx.sql", "0001_notes.partitioned.sql", "0001_a1_b2.sql",
		"0001_Notes.sql", "0001_notes.txt", "1_notes.sql", "0001_.sql", "0001_1notes.sql", "0001_notes.other.sql", "notes.sql",
	}
	// The body of each file is one of the kernel's own: the runner reads a partitioned file's index, so it must be one.
	plain, err := os.ReadFile(filepath.Join(testlib.Root(t), "kernel", "data", "migrations", "0002_organizations.sql"))
	if err != nil {
		t.Fatal(err)
	}
	partitioned, err := os.ReadFile(filepath.Join(testlib.Root(t), "kernel", "data", "migrations", "0022_record_entries_by_time.partitioned.sql"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		body := plain
		if strings.Contains(name, ".partitioned.") {
			body = partitioned
		}
		fsys := fstest.MapFS{"migrations/" + name: &fstest.MapFile{Data: body}}
		_, runnerErr := data.Load(data.Source{Name: "notes", FS: fsys})
		_, loadErr := module.Load(manifest{module.Manifest{
			Name: "notes", Explain: "A module of a test.", Migrations: &module.Migrations{FS: fsys}, Participant: noErase{},
		}})
		if (runnerErr == nil) != (loadErr == nil) {
			t.Errorf("%s: the runner says %v, the manifest's check says %v", name, runnerErr, loadErr)
		}
	}
}

type manifest struct{ man module.Manifest }

func (m manifest) Manifest() module.Manifest              { return m.man }
func (manifest) Start(context.Context, *module.Kit) error { return nil }

type noErase struct{}

func (noErase) Refuse(context.Context, *work.Unit) error           { return nil }
func (noErase) Erase(context.Context, *work.Erasure) (bool, error) { return true, nil }

// The helper that returns the error is how a test shows what the kernel refuses: a manifest it will not load, and a module that does
// not start; and a module that declares kinds of the graph is started with the graph that holds them.
func TestTryReturnsWhatTheKernelRefuses(t *testing.T) {
	if _, err := moduletest.Try(t.Context(), manifest{module.Manifest{Name: "Bad"}}); err == nil {
		t.Error("a manifest that is not allowed was loaded")
	}
	failing := starting{manifest{module.Manifest{Name: "notes", Explain: "A module of a test."}}}
	if _, err := moduletest.Try(t.Context(), failing); err == nil {
		t.Error("a module whose start fails was started")
	}
	kinds := manifest{module.Manifest{Name: "notes", Explain: "A module of a test.", Graph: graph.Decl{Nodes: []graph.NodeKind{{Name: "notes.note", Explain: "A note."}}}}}
	if _, err := moduletest.Try(t.Context(), kinds); err != nil {
		t.Errorf("a module that declares graph kinds: %v", err)
	}
}

// starting is a module whose start fails.
type starting struct{ manifest }

func (starting) Start(context.Context, *module.Kit) error { return context.Canceled }
