package module_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/examplemodule"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// plain is a module made of a manifest and a start a test gives it.
type plain struct {
	man   module.Manifest
	start func(ctx context.Context, kit *module.Kit) error
}

func (p plain) Manifest() module.Manifest { return p.man }

func (p plain) Start(ctx context.Context, kit *module.Kit) error {
	if p.start == nil {
		return nil
	}
	return p.start(ctx, kit)
}

func named(name string, needs ...string) plain {
	return plain{man: module.Manifest{Name: name, Explain: "A module of a test.", Needs: needs}}
}

func with(name string, change func(m *module.Manifest)) plain {
	p := named(name)
	change(&p.man)
	return p
}

// noteGraph is the node kind a module that declares the kind of resource "note" must also declare.
func noteGraph() graph.Decl {
	return graph.Decl{Nodes: []graph.NodeKind{{Name: "notes.note", Explain: "A note."}}}
}

type noErase struct{}

func (noErase) Refuse(context.Context, *work.Unit) error           { return nil }
func (noErase) Erase(context.Context, *work.Erasure) (bool, error) { return true, nil }

func migrationsOf(files ...string) *module.Migrations {
	fsys := fstest.MapFS{}
	for _, f := range files {
		fsys["migrations/"+f] = &fstest.MapFile{Data: []byte("SELECT 1;\n")}
	}
	return &module.Migrations{FS: fsys}
}

func deps() module.Deps { return moduletest.Deps() }

// refusedManifests are sets of modules the kernel refuses, each named for what is wrong with it.
func refusedManifests() map[string][]module.Module {
	return map[string][]module.Module{
		"a bad name":                 {named("Notes")},
		"a one-letter name":          {named("n")},
		"the kernel's name":          {named("blob")},
		"no explanation":             {with("notes", func(m *module.Manifest) { m.Explain = " " })},
		"a name twice":               {named("notes"), named("notes")},
		"a need that is not loaded":  {named("notes", "billing")},
		"a module that needs itself": {named("notes", "notes")},
		"needs in a cycle":           {named("notes", "billing"), named("billing", "notes")},
		"another's kind of entry":    {with("notes", func(m *module.Manifest) { m.Records = []entry.Spec{{Kind: "billing.paid", Explain: "x"}} })},
		"a kind of entry twice": {with("notes", func(m *module.Manifest) {
			m.Records = []entry.Spec{{Kind: "notes.a", Explain: "x"}, {Kind: "notes.a", Explain: "x"}}
		})},
		"another's kind of job": {with("notes", func(m *module.Manifest) { m.Jobs = []module.JobKind{{Kind: "billing.run", Explain: "x"}} })},
		"a kind of job twice": {with("notes", func(m *module.Manifest) {
			m.Jobs = []module.JobKind{{Kind: "notes.a", Explain: "x"}, {Kind: "notes.a", Explain: "x"}}
		})},
		"a kind of job unexplained": {with("notes", func(m *module.Manifest) { m.Jobs = []module.JobKind{{Kind: "notes.a"}} })},
		"another's kind of object": {with("notes", func(m *module.Manifest) {
			m.Blobs = []blob.KindDecl{{Kind: "billing-pdf", Class: blob.ClassPublic}}
			m.Participant = noErase{}
		})},
		"an unsealed personal object": {with("notes", func(m *module.Manifest) {
			m.Blobs = []blob.KindDecl{{Kind: "notes-pdf", Class: blob.ClassPersonal}}
			m.Participant = noErase{}
		})},
		"objects and no part in erase": {with("notes", func(m *module.Manifest) { m.Blobs = []blob.KindDecl{{Kind: "notes-pdf", Class: blob.ClassPublic}} })},
		"tables and no part in erase":  {with("notes", func(m *module.Manifest) { m.Migrations = migrationsOf("0001_notes.sql") })},
		"a kind of resource badly named": {with("notes", func(m *module.Manifest) {
			m.Resources = []projects.KindDecl{{Name: "Note", Explain: "x"}}
		})},
		"a kind of resource twice": {with("notes", func(m *module.Manifest) {
			m.Resources = []projects.KindDecl{{Name: "note", Explain: "x"}, {Name: "note", Explain: "y"}}
		})},
		"a kind of resource unexplained": {with("notes", func(m *module.Manifest) { m.Resources = []projects.KindDecl{{Name: "note"}} })},
		"a gap in the migrations": {with("notes", func(m *module.Manifest) {
			m.Migrations = migrationsOf("0001_a.sql", "0003_c.sql")
			m.Participant = noErase{}
		})},
		"a stray file in migrations": {with("notes", func(m *module.Manifest) {
			m.Migrations = migrationsOf("0001_a.sql", "readme.md")
			m.Participant = noErase{}
		})},
		"no migrations at all": {with("notes", func(m *module.Manifest) { m.Migrations = migrationsOf(); m.Participant = noErase{} })},
		"a setting badly named": {with("notes", func(m *module.Manifest) {
			m.Settings = []module.Setting{{Name: "Max", Explain: "x", Class: blob.ClassPublic}}
		})},
		"a setting with no class":         {with("notes", func(m *module.Manifest) { m.Settings = []module.Setting{{Name: "max", Explain: "x"}} })},
		"bookkeeping with no tables":      {with("notes", func(m *module.Manifest) { m.Bookkeeping = []work.Bookkeeping{{Table: "notes.reads", Reason: "x"}} })},
		"a decision no contract declares": {with("notes", func(m *module.Manifest) { m.Decisions = []string{"notes.publish"} })},
		"bookkeeping of another schema": {with("notes", func(m *module.Manifest) {
			m.Migrations, m.Participant = migrationsOf("0001_a.sql"), noErase{}
			m.Bookkeeping = []work.Bookkeeping{{Table: "billing.reads", Reason: "x"}}
		})},
		"bookkeeping with no reason": {with("notes", func(m *module.Manifest) {
			m.Migrations, m.Participant = migrationsOf("0001_a.sql"), noErase{}
			m.Bookkeeping = []work.Bookkeeping{{Table: "notes.reads"}}
		})},
		"a health check twice": {with("notes", func(m *module.Manifest) { m.Health = []string{"db", "db"} })},
		"a contract that collides": {
			with("notes", func(m *module.Manifest) { m.Contract = examplemodule.Module{}.Manifest().Contract }),
			examplemodule.Module{},
		},
		"a nil module": {nil},
	}
}

// The kernel reads every manifest before anything runs, and refuses one it cannot hold the module to: names, needs, kinds,
// migrations, settings, bookkeeping, health checks, the part in deletion, and the contract merged with the others.
func TestLoadRefusesAManifestItCannotHoldTheModuleTo(t *testing.T) {
	for name, mods := range refusedManifests() {
		if _, err := module.Load(mods...); !errors.Is(err, module.ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := module.Load(examplemodule.Module{}, named("notes")); err != nil {
		t.Errorf("a set the kernel holds: %v", err)
	}
}

// The modules start in one order on every server: each after what it needs, and otherwise by name; they erase in the reverse.
func TestTheOrderOfStartIsFixedAndErasureIsItsReverse(t *testing.T) {
	erasing := func(p plain) plain { p.man.Participant = noErase{}; return p }
	mods := []module.Module{erasing(named("zeta")), named("alpha", "zeta"), erasing(named("mid")), examplemodule.Module{Needs: []string{"mid"}}}
	set, err := module.Load(mods...)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(set.Names(), ","); got != "mid,example,zeta,alpha" {
		t.Errorf("the order of start: %s", got)
	}
	slices.Reverse(mods)
	again, err := module.Load(mods...)
	if err != nil || !slices.Equal(again.Names(), set.Names()) {
		t.Errorf("another order of the list gives %v, %v", again.Names(), err)
	}
	var erase []string
	for _, p := range set.Participants(clock.NewFake(time.Now())) {
		erase = append(erase, p.Name())
	}
	if !slices.Equal(erase, []string{"zeta", "example", "mid"}) {
		t.Errorf("the participants: %v", erase)
	}
}

// A module binds a handler for everything it declares and nothing else: a kind of job or health check left without one, a
// handler of something not declared, a kind in the other form, a start that fails or runs out of time, and a binding after the
// start are each refused, and the server does not start.
func TestStartRefusesWhatWasDeclaredAndNotBoundAndTheOtherWayRound(t *testing.T) {
	job := func(context.Context, *work.Unit, []byte) error { return nil }
	declared := func(m *module.Manifest) {
		m.Jobs = []module.JobKind{{Kind: "notes.tidy", Explain: "x"}}
		m.Health = []string{"db"}
	}
	healthy := func(context.Context) error { return nil }
	var kept *module.Kit
	cases := map[string]plain{
		"a kind with no handler":       {man: with("notes", declared).man, start: func(_ context.Context, k *module.Kit) error { return k.Health("db", healthy) }},
		"a health check with no check": {man: with("notes", declared).man, start: func(_ context.Context, k *module.Kit) error { return k.Job("notes.tidy", job, jobs.KindOptions{}) }},
		"a kind not declared": {man: named("notes").man, start: func(_ context.Context, k *module.Kit) error {
			return k.Job("notes.other", job, jobs.KindOptions{})
		}},
		"a kind in the other form": {man: with("notes", declared).man, start: func(_ context.Context, k *module.Kit) error {
			return k.JobLong("notes.tidy", func(context.Context, work.Ref, []byte) (jobs.Record, error) { return nil, nil }, jobs.KindOptions{})
		}},
		"a health check not declared": {man: named("notes").man, start: func(_ context.Context, k *module.Kit) error { return k.Health("db", healthy) }},
		"a start that fails":          {man: named("notes").man, start: func(context.Context, *module.Kit) error { return errors.New("no") }},
		"resources and no register of them": {man: with("notes", func(m *module.Manifest) {
			m.Resources = []projects.KindDecl{{Name: "note", Explain: "A note."}}
			m.Graph = noteGraph()
		}).man},
		"a start that runs out of time": {man: named("notes").man, start: func(ctx context.Context, _ *module.Kit) error {
			<-ctx.Done()
			return nil
		}},
	}
	for name, m := range cases {
		set, err := module.Load(m)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		d := deps()
		d.StartBudget = time.Millisecond
		if _, err = set.Start(t.Context(), d); !errors.Is(err, module.ErrStart) {
			t.Errorf("%s: %v", name, err)
		}
	}
	keep := plain{man: with("notes", declared).man, start: func(_ context.Context, k *module.Kit) error {
		kept = k
		return errors.Join(k.Job("notes.tidy", job, jobs.KindOptions{}), k.Health("db", healthy))
	}}
	set, err := module.Load(keep)
	if err != nil {
		t.Fatal(err)
	}
	started, err := set.Start(t.Context(), deps())
	if err != nil {
		t.Fatal(err)
	}
	if err = kept.Health("late", healthy); !errors.Is(err, module.ErrStart) {
		t.Errorf("a binding after the start: %v", err)
	}
	if ready := started.Ready(); len(ready) != 1 || ready[0].Name != "notes/db" {
		t.Errorf("the checks of readiness: %+v", ready)
	}
}

// A module serves only the operations of its own part of the contract: a handler it binds for another module's operation, or
// under another module's name, does not reach the server.
func TestAModuleCannotServeAnotherModulesOperation(t *testing.T) {
	thief := plain{man: named("thief").man, start: func(_ context.Context, k *module.Kit) error {
		return api.HandleOrg(api.RegistryFor(k.API(), "example"), "exampleAddNote", func(context.Context, *api.OrgCall, examplemodule.NoteRequest) (examplemodule.Note, error) {
			return examplemodule.Note{}, nil
		})
	}}
	set, err := module.Load(thief)
	if err != nil {
		t.Fatal(err)
	}
	started, err := set.Start(t.Context(), deps())
	if err != nil {
		t.Fatal(err)
	}
	if err = started.API()[0].Register(api.NewRegistry()); !errors.Is(err, api.ErrRegistry) {
		t.Errorf("a handler bound under another module's name: %v", err)
	}
}

// What the kernel builds from the set: the kinds of entry, the bookkeeping (the kernel's and the modules'), the kinds of object
// and the parts of the contract.
func TestTheSetGivesTheKernelWhatTheModulesDeclare(t *testing.T) {
	set, err := module.Load(examplemodule.Module{}, with("notes", func(m *module.Manifest) {
		m.Resources = []projects.KindDecl{{Name: "note", Explain: "A note."}}
		m.Graph = noteGraph()
	}))
	if err != nil {
		t.Fatal(err)
	}
	reg := entry.NewRegistry()
	if err = set.DeclareKinds(reg); err != nil {
		t.Fatal(err)
	}
	if _, ok := reg.Lookup("example.note_added"); !ok {
		t.Error("the example module's kind of entry is not declared")
	}
	var kept []string
	for _, b := range set.Bookkeeping() {
		kept = append(kept, b.Table)
	}
	if !slices.Contains(kept, "kernel.jobs") || !slices.Contains(kept, "example.reads") {
		t.Errorf("the bookkeeping: %v", kept)
	}
	if kinds := set.BlobKinds(); len(kinds) != 1 || kinds[0].Kind != examplemodule.KindAttachment {
		t.Errorf("the kinds of object: %+v", kinds)
	}
	if kinds := set.ResourceKinds(); len(kinds) != 1 || len(kinds["notes"]) != 1 || kinds["notes"][0].Name != "note" {
		t.Errorf("the kinds of resource: %+v", kinds)
	}
	if frags := set.Fragments(); len(frags) != 1 || frags[0].Name != "example" {
		t.Errorf("the parts of the contract: %+v", frags)
	}
	if mans := set.Manifests(); len(mans) != 2 {
		t.Errorf("the manifests: %d", len(mans))
	}
}

// A module that declares kinds of resource is given the register, through which it places them in Projects.
func TestAModuleWithResourcesIsGivenTheRegister(t *testing.T) {
	svc, err := projects.New(projects.Config{Recorder: recordtest.Memory(), Clock: clock.NewFake(time.Now())})
	if err != nil {
		t.Fatal(err)
	}
	var got *projects.Units
	m := plain{man: with("notes", func(m *module.Manifest) {
		m.Resources = []projects.KindDecl{{Name: "note", Explain: "A note."}}
		m.Graph = noteGraph()
	}).man,
		start: func(_ context.Context, k *module.Kit) error {
			got = k.Projects()
			return nil
		}}
	set, err := module.Load(m)
	if err != nil {
		t.Fatal(err)
	}
	d := deps()
	d.Projects = svc.Units()
	d.Graph = graphOf(t, set)
	if _, err = set.Start(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	if got != d.Projects {
		t.Error("the module was not given the register")
	}
}

// The kinds of station item a module declares are its own, well formed, declared once and explained: the queue takes them as they are.
func TestLoadRefusesAStationItemItCannotHold(t *testing.T) {
	cases := map[string][]module.Module{
		"another's kind of station item":    {with("notes", func(m *module.Manifest) { m.Items = []module.ItemKind{{Kind: "billing.run", Explain: "x"}} })},
		"a kind of station item not a code": {with("notes", func(m *module.Manifest) { m.Items = []module.ItemKind{{Kind: "notes.Run", Explain: "x"}} })},
		"a kind of station item twice": {with("notes", func(m *module.Manifest) {
			m.Items = []module.ItemKind{{Kind: "notes.run", Explain: "x"}, {Kind: "notes.run", Explain: "x"}}
		})},
		"a kind of station item unexplained": {with("notes", func(m *module.Manifest) { m.Items = []module.ItemKind{{Kind: "notes.run"}} })},
	}
	for name, mods := range cases {
		if _, err := module.Load(mods...); !errors.Is(err, module.ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A kind of station item names a lost job the module declares, and no other: Load refuses one that names a kind of job the module does
// not declare, and one that names a kind another module declares.
func TestLoadRefusesALostJobTheModuleDoesNotDeclare(t *testing.T) {
	item := func(on string) func(m *module.Manifest) {
		return func(m *module.Manifest) {
			m.Items = []module.ItemKind{{Kind: "notes.run", Explain: "x", OnLost: on}}
		}
	}
	declaresBilling := func(m *module.Manifest) {
		m.Jobs = []module.JobKind{{Kind: "billing.run", Explain: "x"}}
	}
	cases := map[string][]module.Module{
		"a lost job the module does not declare": {with("notes", item("notes.lost"))},
		"a lost job another module declares": {
			with("notes", item("billing.run")),
			with("billing", declaresBilling),
		},
	}
	for name, mods := range cases {
		if _, err := module.Load(mods...); !errors.Is(err, module.ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A lost job the module declares is accepted, and the set names it for the kind of item it belongs to; an item with no lost job names none.
func TestTheSetGivesTheLostJobOfEachItemKind(t *testing.T) {
	set, err := module.Load(with("notes", func(m *module.Manifest) {
		m.Jobs = []module.JobKind{{Kind: "notes.lost", Explain: "x"}}
		m.Items = []module.ItemKind{{Kind: "notes.run", Explain: "x", OnLost: "notes.lost"}, {Kind: "notes.plain", Explain: "x"}}
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := set.LostHandlers(); len(got) != 1 || got["notes.run"] != "notes.lost" {
		t.Fatalf("the lost handlers: %v", got)
	}
}

// The kinds of station item a module declares are the queue's, each with its module's name; a module declares none by default.
func TestTheSetGivesTheQueueTheItemKindsOfEachModule(t *testing.T) {
	set, err := module.Load(with("notes", func(m *module.Manifest) { m.Items = []module.ItemKind{{Kind: "notes.run", Explain: "x"}} }), named("billing"))
	if err != nil {
		t.Fatal(err)
	}
	if got := set.ItemKinds(); len(got) != 1 || got["notes.run"] != "notes" {
		t.Fatalf("the item kinds: %v", got)
	}
}

// The objects a Station may write for an item are a module's own declaration, held to its shape: a name that is a code and unique for the
// kind, a kind of stored object the module declares, and an integer setting of the module that bounds it. Load refuses anything else, and the
// set gives the queue the writes of each kind, with the module that owns the kind.
func TestLoadHoldsTheObjectsAStationMayWriteToTheirShape(t *testing.T) {
	declared := func(m *module.Manifest, writes ...module.Write) {
		m.Blobs = []blob.KindDecl{{Kind: m.Name + "-log", Class: blob.ClassOperational, LifetimeDays: 30}}
		m.Settings = []module.Setting{
			{Name: "max_log", Explain: "The most a log holds.", Class: blob.ClassOperational, Type: module.SettingInt, Default: "10", Min: 1, Max: 100, Organization: true},
			{Name: "label", Explain: "A label.", Class: blob.ClassOperational, Type: module.SettingText, Default: "x", Max: 10},
		}
		m.Items = []module.ItemKind{{Kind: m.Name + ".run", Explain: "x", Writes: writes}}
		m.Participant = noErase{}
	}
	good := module.Write{Name: "log", BlobKind: "notes-log", Growing: true, MaxBytesSetting: "max_log"}
	cases := map[string]module.Write{
		"a name that is not a code":          {Name: "Log", BlobKind: "notes-log", MaxBytesSetting: "max_log"},
		"a name that is empty":               {Name: "", BlobKind: "notes-log", MaxBytesSetting: "max_log"},
		"a kind the module does not declare": {Name: "log", BlobKind: "notes-other", MaxBytesSetting: "max_log"},
		"a setting that is not there":        {Name: "log", BlobKind: "notes-log", MaxBytesSetting: "missing"},
		"a setting that is not a number":     {Name: "log", BlobKind: "notes-log", MaxBytesSetting: "label"},
	}
	for name, w := range cases {
		if _, err := module.Load(with("notes", func(m *module.Manifest) { declared(m, w) })); !errors.Is(err, module.ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := module.Load(with("notes", func(m *module.Manifest) { declared(m, good, good) })); !errors.Is(err, module.ErrManifest) {
		t.Errorf("a name twice: %v", err)
	}
	set, err := module.Load(with("notes", func(m *module.Manifest) { declared(m, good) }))
	if err != nil {
		t.Fatal(err)
	}
	if got := set.ItemWrites()["notes.run"]["log"]; got.Module != "notes" || got.BlobKind != "notes-log" || !got.Growing || got.MaxBytesSetting != "max_log" {
		t.Errorf("the writes of the kind: %+v", got)
	}
	if got := set.ItemWrites(); len(got) != 1 {
		t.Errorf("the kinds with writes: %v", got)
	}
}
