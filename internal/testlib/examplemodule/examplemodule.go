// Package examplemodule is the example module of the kernel's tests: a real module, small, that declares every field of a
// manifest and binds a handler for everything it declares. Its tables and queries are those of the wall suite's example (package
// example). It is test code: no product imports it.
package examplemodule

import (
	"context"
	_ "embed"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strconv"
	"time"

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
		kit.Protocol(NotesProtocol(kit.Blobs())),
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
// any unit, an answer in the module's own format and a challenge for a caller who sent no credential. Its uploads are a client's bytes
// sent in parts and read back in ranges through the kernel's forms (blobs), which a server without blob storage does not give (nil):
// the upload routes then answer that they are not implemented.
func NotesProtocol(blobs *module.Blobs) api.ProtocolDecl {
	n := notes{blobs: blobs}
	return api.ProtocolDecl{Prefix: ProtocolPrefix, Handle: n.serve, Refuse: refuseNotes, Routes: []api.ProtocolRoute{
		{Name: "notes.version", Pattern: "", Methods: []string{http.MethodGet}, Anonymous: true},
		{Name: "notes.add", Pattern: "{org}/notes", Methods: []string{http.MethodPost}, MaxBody: 4096, Permission: PermissionWrite},
		{Name: "notes.get", Pattern: "{org}/notes/{id}", Methods: []string{http.MethodGet}, Permission: PermissionRead},
		{Name: "uploads.start", Pattern: "{org}/uploads", Methods: []string{http.MethodPost}, Permission: PermissionWrite},
		{Name: "uploads.write", Pattern: "{org}/uploads/{id}", Methods: []string{http.MethodPatch, http.MethodPut}, MaxBody: MaxUpload, MaxDuration: uploadDuration, Permission: PermissionWrite},
		{Name: "uploads.read", Pattern: "{org}/uploads/{id}/content", Methods: []string{http.MethodGet}, Permission: PermissionRead},
	}}
}

// uploadDuration is the longest a request that carries an upload's bytes may run. A route with large bodies sets its own, long, and
// relies on the door's least rate to cut one that stalls.
const uploadDuration = 4 * time.Hour

// MaxUpload is the most bytes of an upload, and of one request's body.
const MaxUpload = 1 << 20

type notes struct{ blobs *module.Blobs }

func (n notes) serve(w http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
	switch call.Route() {
	case "notes.version":
		w.WriteHeader(http.StatusOK)
	case "notes.add":
		n.add(w, r, call)
	case "notes.get":
		n.get(w, r, call)
	default:
		if n.blobs == nil {
			call.Refuse(w, r, api.RefusedInternal)
			return
		}
		n.upload(w, r, call)
	}
}

func (notes) add(w http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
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
}

func (notes) get(w http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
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

// Upload headers: the lease a writer holds, where it believes the upload stands, and what it declares at the commit.
const (
	HeaderLease  = "X-Upload-Lease"
	HeaderOffset = "X-Upload-Offset"
	HeaderDigest = "X-Upload-Digest"
	HeaderSize   = "X-Upload-Size"
	// HeaderReceived is how many bytes the upload holds, said in every answer about one.
	HeaderReceived = "X-Upload-Received"
)

// upload serves the routes of an upload: a unit decides, the bytes move after it, and the forms of the kernel name the caller. A part
// and a commit change the upload, so they resume it in a unit that may change things, which the door gives only to a caller who holds
// the permission to write; a read of the content takes a read-only unit.
func (n notes) upload(w http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
	switch call.Route() {
	case "uploads.start":
		n.start(w, r, call)
		return
	}
	id, err := uuid.Parse(call.Param("id"))
	if err != nil {
		call.Refuse(w, r, api.RefusedNotFound)
		return
	}
	var up blob.Upload
	var read blob.Read
	if call.Route() == "uploads.read" {
		err = call.Read(r.Context(), func(ctx context.Context, u *work.Unit) (rerr error) {
			read, rerr = n.blobs.Read(ctx, u, id)
			return rerr
		})
	} else {
		err = call.Write(r.Context(), PermissionWrite, func(ctx context.Context, u *work.Unit) (werr error) {
			up, werr = n.blobs.Upload(ctx, u, id)
			return werr
		})
	}
	if err != nil {
		n.fail(w, r, call, err)
		return
	}
	switch r.Method {
	case http.MethodPatch:
		nums, ok := numbers(w, r, call, HeaderLease, HeaderOffset)
		if !ok {
			return
		}
		token, offset := nums[0], nums[1]
		got, serr := up.Stream(r.Context(), blob.StreamParams{Token: token, Offset: offset, Body: r.Body, Max: MaxUpload, Segment: 300})
		w.Header().Set(HeaderReceived, strconv.FormatInt(got.Received, 10))
		if serr != nil {
			n.fail(w, r, call, serr)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	case http.MethodPut:
		nums, ok := numbers(w, r, call, HeaderLease, HeaderSize)
		if !ok {
			return
		}
		token, size := nums[0], nums[1]
		want, derr := hex.DecodeString(r.Header.Get(HeaderDigest))
		if derr != nil {
			call.Refuse(w, r, api.RefusedBadRequest)
			return
		}
		if _, cerr := up.Commit(r.Context(), token, size, want); cerr != nil {
			n.fail(w, r, call, cerr)
			return
		}
		w.WriteHeader(http.StatusCreated)
	default:
		n.serveRange(w, r, call, read)
	}
}

// numbers reads headers that carry whole numbers (an absent one is 0), and refuses the request when one is not a number.
func numbers(w http.ResponseWriter, r *http.Request, call *api.ProtocolCall, names ...string) ([]int64, bool) {
	out := make([]int64, len(names))
	for i, name := range names {
		v := r.Header.Get(name)
		if v == "" {
			continue
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			call.Refuse(w, r, api.RefusedBadRequest)
			return nil, false
		}
		out[i] = n
	}
	return out, true
}

func (notes) serveRange(w http.ResponseWriter, r *http.Request, call *api.ProtocolCall, read blob.Read) {
	nums, ok := numbers(w, r, call, HeaderOffset)
	if !ok {
		return
	}
	offset, length := nums[0], int64(-1)
	if r.Header.Get(HeaderSize) != "" {
		sized, ok := numbers(w, r, call, HeaderSize)
		if !ok {
			return
		}
		length = sized[0]
	}
	rc, _, err := read.Open(r.Context(), offset, length)
	if err != nil {
		call.Fail(w, r, err)
		return
	}
	_, err = io.Copy(w, rc)
	if cerr := errors.Join(err, rc.Close()); cerr != nil {
		call.Fail(w, r, cerr)
	}
}

func (n notes) start(w http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
	var st blob.UploadStart
	if err := call.Write(r.Context(), PermissionWrite, func(ctx context.Context, u *work.Unit) (werr error) {
		st, werr = n.blobs.StartUpload(ctx, u, KindAttachment, uuid.New())
		return werr
	}); err != nil {
		n.fail(w, r, call, err)
		return
	}
	up, lease, err := st.Create(r.Context())
	if err != nil {
		n.fail(w, r, call, err)
		return
	}
	w.Header().Set("Location", ProtocolPrefix+"/"+call.Param("org")+"/uploads/"+up.ID().String())
	w.Header().Set(HeaderLease, strconv.FormatInt(lease.Token, 10))
	w.WriteHeader(http.StatusAccepted)
}

// fail answers what an upload form refused in the way the module speaks: where the upload stands for a part at the wrong place, a
// refusal of the digest as bad, and the rest as the door's own answers.
func (notes) fail(w http.ResponseWriter, r *http.Request, call *api.ProtocolCall, err error) {
	var at *blob.OffsetError
	switch {
	case errors.As(err, &at):
		w.Header().Set(HeaderReceived, strconv.FormatInt(at.Received, 10))
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
	case errors.Is(err, blob.ErrNotFound):
		call.Refuse(w, r, api.RefusedNotFound)
	case errors.Is(err, blob.ErrIntegrity):
		call.Refuse(w, r, api.RefusedBadRequest)
	case errors.Is(err, blob.ErrBusy):
		call.Refuse(w, r, api.RefusedUnavailable)
	default:
		call.Fail(w, r, err)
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
