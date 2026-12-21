// Package examplemodule is the example module of the kernel's tests: a real module, small, that declares every field of a
// manifest and binds a handler for everything it declares. Its tables and queries are those of the wall suite's example (package
// example). It is test code: no product imports it.
package examplemodule

import (
	"context"
	_ "embed"
	"errors"
	"io"
	"net/http"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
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
}

// Manifest declares every part of the module.
func (m Module) Manifest() module.Manifest {
	mig := example.Migrations()
	return module.Manifest{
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
	healthy := m.Healthy
	if healthy == nil {
		healthy = func(context.Context) error { return nil }
	}
	return errors.Join(
		api.HandleOrg(kit.API(), "exampleAddNote", addNote),
		kit.Protocol(NotesProtocol()),
		kit.Job(KindTidy, tidy, jobs.KindOptions{}),
		kit.Health(HealthNotes, healthy),
	)
}

// The permissions the module's routes ask of a caller.
const (
	PermissionRead  = "example.read"
	PermissionWrite = "example.write"
)

// ProtocolPrefix is the prefix of the module's protocol door.
const ProtocolPrefix = "/v2"

// NotesProtocol is the module's protocol door: a raw protocol of notes under /v2/<organization>/notes, with a body that is read outside
// any unit, an answer in the module's own format and a challenge for a caller who sent no credential.
func NotesProtocol() api.ProtocolDecl {
	return api.ProtocolDecl{Prefix: ProtocolPrefix, Handle: serveNotes, Refuse: refuseNotes, Routes: []api.ProtocolRoute{
		{Name: "notes.version", Pattern: "", Methods: []string{http.MethodGet}, Anonymous: true},
		{Name: "notes.add", Pattern: "{org}/notes", Methods: []string{http.MethodPost}, MaxBody: 4096, Permission: PermissionWrite},
		{Name: "notes.get", Pattern: "{org}/notes/{id}", Methods: []string{http.MethodGet}, Permission: PermissionRead},
	}}
}

func serveNotes(w http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
	switch call.Route() {
	case "notes.version":
		w.WriteHeader(http.StatusOK)
	case "notes.add":
		body, err := io.ReadAll(r.Body)
		if err != nil {
			call.Fail(w, r, err)
			return
		}
		var n example.Note
		if err = call.Write(r.Context(), PermissionWrite, func(ctx context.Context, u *work.Unit) (werr error) {
			n, werr = example.Add(ctx, u, string(body))
			return werr
		}); err != nil {
			call.Fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusCreated)
		if _, err = io.WriteString(w, n.ID.String()); err != nil {
			call.Fail(w, r, err)
		}
	case "notes.get":
		id, err := uuid.Parse(call.Param("id"))
		if err != nil {
			call.Refuse(w, r, api.RefusedNotFound)
			return
		}
		var n example.Note
		if err = call.Read(r.Context(), func(ctx context.Context, u *work.Unit) (rerr error) {
			n, rerr = example.Get(ctx, u, id)
			return rerr
		}); err != nil {
			call.Refuse(w, r, api.RefusedNotFound)
			return
		}
		if _, err = io.WriteString(w, n.Body); err != nil {
			call.Fail(w, r, err)
		}
	}
}

func refuseNotes(w http.ResponseWriter, _ *http.Request, ref api.ProtocolRefusal) {
	if ref.Kind == api.RefusedUnauthenticated || (ref.Kind == api.RefusedNotFound && ref.Anonymous) {
		w.Header().Set("WWW-Authenticate", `Bearer realm="https://example.com/v2/token"`)
	}
	w.WriteHeader(ref.Status)
	if _, err := io.WriteString(w, `{"errors":[{"code":"`+string(ref.Kind)+`"}]}`); err != nil {
		return // the client is gone: there is nobody to tell
	}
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
