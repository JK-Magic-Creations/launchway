// Package examplemodule is the example module of the kernel's tests: a real module, small, that declares every field of a
// manifest and binds a handler for everything it declares. Its tables and queries are those of the wall suite's example (package
// example). It is test code: no product imports it.
package examplemodule

import (
	"context"
	_ "embed"
	"errors"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

//go:embed contract.yaml
var contractYAML []byte

// The names the module declares.
const (
	// KindTidy is the kind of job that reads every note once (and so counts a read of each).
	KindTidy = "example.tidy"
	// KindAttachment is the kind of stored object a note may hold.
	KindAttachment = "example-attachment"
	// HealthNotes is the module's health check.
	HealthNotes = "notes"
	// eraseBatch is how many rows of each table one call of Erase removes.
	eraseBatch = 500
)

// Module is the example module. Needs names the modules it needs; Healthy is its health check's answer (nil is healthy).
type Module struct {
	Needs   []string
	Healthy func(ctx context.Context) error
	// Placing, when set, makes the module also keep a kind of resource that lives in a Project (a note), with a node of the software
	// graph of the same name: the module then needs the register of Projects and the graph at its start. Start hands it the kit.
	Placing *Placing
}

// ResourceNote is the kind of resource the module keeps when it is asked to place notes (Module.Placing).
const ResourceNote = "note"

// Placing is how a test reaches what the module does with its kit once it has started: it writes the node of a note in the software
// graph, and places the note in a Project, in the unit of work it is given, as a module does and by the names of the module surface
// alone.
type Placing struct{ kit *module.Kit }

// PlaceNote writes the module's node of the note (keyed by its id) and then places the note in the Project, in the unit's
// transaction: the register refuses a placement whose node was not written first.
func (p *Placing) PlaceNote(ctx context.Context, u *work.Unit, project, id uuid.UUID, body string) error {
	if p == nil || p.kit == nil {
		return errors.New("examplemodule: the module has not started")
	}
	node := module.GraphNode{Ref: module.GraphRef{Kind: projects.FullKind(example.Name, ResourceNote), Key: id.String()},
		Props: map[string]any{"body": body}, How: module.GraphObserved}
	if _, err := p.kit.Graph().WriteIn(ctx, u, module.GraphBatch{Nodes: []module.GraphNode{node}}); err != nil {
		return err
	}
	_, err := p.kit.Projects().PlaceIn(ctx, u, ResourceNote, id, project, projects.VisibilityOrganization)
	return err
}

// Manifest declares every part of the module.
func (m Module) Manifest() module.Manifest {
	mig := example.Migrations()
	var resources []projects.KindDecl
	var graphKinds module.GraphDecl
	if m.Placing != nil {
		resources = []projects.KindDecl{{Name: ResourceNote, Explain: "A note placed in a Project."}}
		graphKinds = module.GraphDecl{Nodes: []module.GraphNodeKind{{Name: projects.FullKind(example.Name, ResourceNote), Explain: "A note of an Organization, by its id.",
			Props: []module.GraphProp{{Name: "body", Type: module.GraphString, Max: 200}}}}}
	}
	return module.Manifest{
		Resources:  resources,
		Graph:      graphKinds,
		Name:       example.Name,
		Explain:    "Keeps short notes for an Organization; the example every kernel test of modules uses.",
		Needs:      m.Needs,
		Migrations: &module.Migrations{FS: mig.FS, Dir: mig.Dir},
		Contract:   contractYAML,
		Records:    example.Kinds(),
		Jobs:       []module.JobKind{{Kind: KindTidy, Explain: "Reads every note of the Organization once."}},
		Blobs:      []blob.KindDecl{{Kind: KindAttachment, Class: blob.ClassOperational, LifetimeDays: 30}},
		Settings: []module.Setting{{
			Name: "max_notes", Explain: "How many notes the Organization may keep.", Class: blob.ClassOperational,
			Type: module.SettingInt, Default: "1000", Min: 0, Max: 100000, Organization: true,
		}},
		Bookkeeping: []work.Bookkeeping{
			{Table: "example.reads", Reason: "a count of reads, which changes on every read and is no change of a note"},
		},
		Participant: participant{},
		Health:      []string{HealthNotes},
	}
}

// Start binds a handler for every operation, kind of job and health check the manifest declares.
func (m Module) Start(_ context.Context, kit *module.Kit) error {
	if m.Placing != nil {
		m.Placing.kit = kit
	}
	healthy := m.Healthy
	if healthy == nil {
		healthy = func(context.Context) error { return nil }
	}
	return errors.Join(
		api.HandleOrg(kit.API(), "exampleAddNote", addNote),
		kit.Job(KindTidy, tidy, jobs.KindOptions{}),
		kit.Health(HealthNotes, healthy),
	)
}

// NoteRequest is the body of exampleAddNote.
type NoteRequest struct {
	Body string `json:"body"`
}

// Note is a note as the API shows it.
type Note struct {
	ID   string `json:"id"`
	Body string `json:"body"`
}

func addNote(ctx context.Context, call *api.OrgCall, in NoteRequest) (Note, error) {
	n, err := example.Add(ctx, call.Unit, in.Body)
	if err != nil {
		return Note{}, err
	}
	return Note{ID: n.ID.String(), Body: n.Body}, nil
}

// tidy reads every note of the job's Organization once, a page at a time: each read is counted (bookkeeping), and nothing is
// recorded.
func tidy(ctx context.Context, u *work.Unit, _ []byte) error {
	after := uuid.Nil
	for {
		page, err := example.List(ctx, u, after, 100)
		if err != nil || len(page) == 0 {
			return err
		}
		for _, n := range page {
			if _, err = example.Get(ctx, u, n.ID); err != nil {
				return err
			}
		}
		after = page[len(page)-1].ID
	}
}

// participant is the module's part in the deletion of an Organization: it never refuses, and erases the notes and their counts.
type participant struct{}

func (participant) Refuse(context.Context, *work.Unit) error { return nil }

func (participant) Erase(ctx context.Context, e *work.Erasure) (bool, error) {
	return example.Erase(ctx, e, eraseBatch)
}
