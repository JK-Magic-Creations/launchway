package blob_test

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/examplemodule"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

type doorAuthn func(context.Context, string) (api.Principal, error)

func (f doorAuthn) AuthenticateTransport(ctx context.Context, header string) (api.Principal, error) {
	return f(ctx, header)
}

type allowAll struct{}

func (allowAll) Authorize(context.Context, api.AuthzRequest) error { return nil }

// uploadDoor is the example module's protocol door in a blob world: the module's uploads go through the door, the module's forms and the
// kernel's, as a registry's would. Two callers: one of the first Organization and one bound to the second.
type uploadDoor struct {
	t      *testing.T
	w      *testWorld
	door   http.Handler
	person uuid.UUID
	other  uuid.UUID
}

func newUploadDoor(t *testing.T) *uploadDoor {
	t.Helper()
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) {
		c.Kinds = append(c.Kinds, blob.KindDecl{Kind: examplemodule.KindAttachment, Class: blob.ClassCustomerContent, Encrypted: true, LifetimeFrom: blob.LifetimeFromCreated, UndoSeconds: 900})
	}})
	w.PlaceAll(w.A, FSStore)
	w.PlaceAll(w.B, FSStore)
	d := &uploadDoor{t: t, w: w, person: w.Person, other: uuid.New()}
	if _, err := w.Svc.SetPlacement(w.Ctx(), w.A, blob.Placement{Kind: examplemodule.KindAttachment, Store: FSStore, SealMode: blob.SealHosted}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Svc.SetPlacement(w.Ctx(), w.B, blob.Placement{Kind: examplemodule.KindAttachment, Store: FSStore, SealMode: blob.SealHosted}); err != nil {
		t.Fatal(err)
	}
	decl := examplemodule.NotesProtocol(module.NewBlobs(w.Svc.Units(), w.Svc.UploadUnits(), nil))
	door, err := api.NewProtocol(api.ProtocolConfig{
		Module: "example", ProtocolDecl: decl, Organizations: api.CellOrganizations(w.Cell),
		Authenticator: doorAuthn(func(_ context.Context, header string) (api.Principal, error) {
			switch header {
			case "Bearer acme":
				return api.Principal{ID: d.person, Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.New()}, nil
			case "Bearer globex":
				return api.Principal{ID: d.other, Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.New(), Organization: w.B.Organization().ID().String()}, nil
			}
			return api.Principal{}, api.ErrUnauthenticated
		}),
		Authorizer: allowAll{}, Recorder: w.Ledger, Units: wall.Checker(t, w.Cell), Clock: w.Clock,
		Reserved: func(word string) bool { return word == "v2" },
	})
	if err != nil {
		t.Fatal(err)
	}
	d.door = door
	return d
}

func (d *uploadDoor) do(method, target, token string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	d.t.Helper()
	req := httptest.NewRequestWithContext(d.t.Context(), method, "http://registry.example.com"+target, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res := httptest.NewRecorder()
	d.door.ServeHTTP(res, req)
	return res
}

// start makes an upload through the door and says where it is and which lease the writer holds.
func (d *uploadDoor) start(org, token string) (path, lease string) {
	d.t.Helper()
	res := d.do(http.MethodPost, "/v2/"+org+"/uploads", token, nil, nil)
	if res.Code != http.StatusAccepted || res.Header().Get("Location") == "" {
		d.t.Fatalf("start an upload: %d %q", res.Code, res.Body.String())
	}
	return res.Header().Get("Location"), res.Header().Get(examplemodule.HeaderLease)
}

func (d *uploadDoor) part(path, token, lease string, offset int64, body []byte) *httptest.ResponseRecorder {
	d.t.Helper()
	return d.do(http.MethodPatch, path, token, body, map[string]string{examplemodule.HeaderLease: lease, examplemodule.HeaderOffset: strconv.FormatInt(offset, 10)})
}

func (d *uploadDoor) commit(path, token, lease string, size int64, digest []byte) *httptest.ResponseRecorder {
	d.t.Helper()
	return d.do(http.MethodPut, path, token, nil, map[string]string{examplemodule.HeaderLease: lease, examplemodule.HeaderSize: strconv.FormatInt(size, 10), examplemodule.HeaderDigest: hex.EncodeToString(digest)})
}

func TestAnUploadSentThroughTheDoorIsCommittedUnderItsDigestReadBackInRangesAndRecordedInTheCallersName(t *testing.T) {
	d := newUploadDoor(t)
	data := content(2000)
	path, lease := d.start("blob-a", "acme")
	if res := d.part(path, "acme", lease, 0, data[:700]); res.Code != http.StatusAccepted || res.Header().Get(examplemodule.HeaderReceived) != "700" {
		t.Fatalf("the first part: %d, holds %q", res.Code, res.Header().Get(examplemodule.HeaderReceived))
	}
	// A client that lost the answer and sends again from where it believes the upload stands is told where it stands.
	if res := d.part(path, "acme", lease, 300, data[300:900]); res.Code != http.StatusRequestedRangeNotSatisfiable || res.Header().Get(examplemodule.HeaderReceived) != "700" {
		t.Errorf("a part at the wrong offset: %d, holds %q, want 416 and 700", res.Code, res.Header().Get(examplemodule.HeaderReceived))
	}
	if res := d.part(path, "acme", lease, 700, data[700:]); res.Code != http.StatusAccepted || res.Header().Get(examplemodule.HeaderReceived) != "2000" {
		t.Fatalf("the second part: %d, holds %q", res.Code, res.Header().Get(examplemodule.HeaderReceived))
	}
	if res := d.commit(path, "acme", lease, 2000, sum(data)); res.Code != http.StatusCreated {
		t.Fatalf("the commit: %d %q", res.Code, res.Body.String())
	}
	res := d.do(http.MethodGet, path+"/content", "acme", nil, map[string]string{examplemodule.HeaderOffset: "100", examplemodule.HeaderSize: "50"})
	if res.Code != http.StatusOK || !bytes.Equal(res.Body.Bytes(), data[100:150]) {
		t.Errorf("the range read back: %d, %d bytes, equal %v", res.Code, res.Body.Len(), bytes.Equal(res.Body.Bytes(), data[100:150]))
	}
	d.checkTheLedgerNamesTheCaller()
}

// checkTheLedgerNamesTheCaller holds the entries of the upload's start and commit to the caller of the request, and to the routes that made them.
func (d *uploadDoor) checkTheLedgerNamesTheCaller() {
	d.t.Helper()
	routes := map[entry.Kind]string{}
	for _, e := range d.w.Ledger.Entries(d.t, d.w.A) {
		if e.Kind != blob.KindGrowingStarted && e.Kind != blob.KindGrowingCommitted {
			continue
		}
		routes[e.Kind] = e.Operation
		if e.Actor.Ref != d.person || e.Actor.Kind != entry.ActorPerson || e.Request == "" {
			d.t.Errorf("the entry %s names %+v (request %q), want the caller of the request", e.Kind, e.Actor, e.Request)
		}
	}
	if routes[blob.KindGrowingStarted] != "protocol/example/uploads.start" || routes[blob.KindGrowingCommitted] != "protocol/example/uploads.write" {
		d.t.Errorf("the entries came of the routes %v, want the start and the commit", routes)
	}
}

func TestAnUploadCommittedUnderAWrongDigestThroughTheDoorKeepsNothing(t *testing.T) {
	d := newUploadDoor(t)
	data := content(900)
	path, lease := d.start("blob-a", "acme")
	if res := d.part(path, "acme", lease, 0, data); res.Code != http.StatusAccepted {
		t.Fatalf("the part: %d", res.Code)
	}
	if res := d.commit(path, "acme", lease, 900, sum([]byte("something else"))); res.Code != http.StatusBadRequest {
		t.Errorf("a commit under a wrong digest: %d, want 400", res.Code)
	}
	for name, res := range map[string]*httptest.ResponseRecorder{
		"a part after the refusal": d.part(path, "acme", lease, 900, data[:10]),
		"a read":                   d.do(http.MethodGet, path+"/content", "acme", nil, nil),
		"a commit again":           d.commit(path, "acme", lease, 900, sum(data)),
	} {
		if res.Code != http.StatusNotFound {
			t.Errorf("%s of an upload that was refused: %d, want 404", name, res.Code)
		}
	}
	abandoned := 0
	for _, e := range d.w.Ledger.Entries(t, d.w.A) {
		if e.Kind == blob.KindGrowingAbandoned && e.Actor.Ref == d.person {
			abandoned++
		}
	}
	if abandoned != 1 {
		t.Errorf("%d entries of the upload given up in the caller's name, want 1", abandoned)
	}
}

func TestAnotherOrganizationsTokenCannotTouchAnUploadByItsId(t *testing.T) {
	d := newUploadDoor(t)
	path, lease := d.start("blob-a", "acme")
	id := path[strings.LastIndex(path, "/")+1:]
	for name, res := range map[string]*httptest.ResponseRecorder{
		"its own Organization's address":               d.part("/v2/blob-b/uploads/"+id, "globex", lease, 0, []byte("x")),
		"the first Organization's address":             d.part(path, "globex", lease, 0, []byte("x")),
		"a commit at its own Organization":             d.commit("/v2/blob-b/uploads/"+id, "globex", lease, 1, sum([]byte("x"))),
		"a read at its own Organization":               d.do(http.MethodGet, "/v2/blob-b/uploads/"+id+"/content", "globex", nil, nil),
		"a read of a made-up id at its own":            d.do(http.MethodGet, "/v2/blob-b/uploads/"+uuid.NewString()+"/content", "globex", nil, nil),
		"the first Organization's token at the second": d.part("/v2/blob-b/uploads/"+id, "acme", lease, 0, []byte("x")),
	} {
		if res.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want the answer for an upload that is not there", name, res.Code)
		}
	}
	// The upload is as it was: its writer goes on.
	if res := d.part(path, "acme", lease, 0, []byte("kept")); res.Code != http.StatusAccepted || res.Header().Get(examplemodule.HeaderReceived) != "4" {
		t.Errorf("the writer after the others tried: %d, holds %q", res.Code, res.Header().Get(examplemodule.HeaderReceived))
	}
}

// peekDoor is a door with one route that is public to read, whose handler resumes an upload in the only unit such a route has and then
// tries every form that would change it.
func (d *uploadDoor) peekDoor(tried map[string]error) http.Handler {
	d.t.Helper()
	blobs := module.NewBlobs(d.w.Svc.Units(), d.w.Svc.UploadUnits(), nil)
	door, err := api.NewProtocol(api.ProtocolConfig{
		Module: "example",
		ProtocolDecl: api.ProtocolDecl{Prefix: "/v2", Refuse: func(rw http.ResponseWriter, _ *http.Request, ref api.ProtocolRefusal) { rw.WriteHeader(ref.Status) },
			Routes: []api.ProtocolRoute{{Name: "peek", Pattern: "{org}/peek/{id}", Methods: []string{http.MethodPatch}, Anonymous: true, MaxBody: 64}},
			Handle: func(rw http.ResponseWriter, r *http.Request, call *api.ProtocolCall) {
				var up blob.Upload
				if err := call.Read(r.Context(), func(ctx context.Context, u *work.Unit) (rerr error) {
					up, rerr = blobs.Upload(ctx, u, uuid.MustParse(call.Param("id")))
					return rerr
				}); err != nil {
					call.Fail(rw, r, err)
					return
				}
				_, tried["Stream"] = up.Stream(r.Context(), blob.StreamParams{Token: 1, Body: r.Body, Max: 1 << 10})
				_, tried["Commit"] = up.Commit(r.Context(), 1, 0, sum(nil))
				tried["Abandon"] = up.Abandon(r.Context(), 1)
				_, _, tried["TakeLease"] = up.TakeLease(r.Context())
				rw.WriteHeader(http.StatusOK)
			}},
		Organizations: api.CellOrganizations(d.w.Cell),
		Authenticator: doorAuthn(func(context.Context, string) (api.Principal, error) {
			return api.Principal{ID: d.person, Kind: entry.ActorPerson, Via: entry.ViaToken, TokenRef: uuid.New()}, nil
		}),
		Authorizer: allowAll{}, Recorder: d.w.Ledger, Units: wall.Checker(d.t, d.w.Cell), Clock: d.w.Clock,
		Reserved: func(word string) bool { return word == "v2" },
	})
	if err != nil {
		d.t.Fatal(err)
	}
	return door
}

func TestACallerOnARoutePublicToReadCannotChangeAnUploadWhoseIdItKnows(t *testing.T) {
	d := newUploadDoor(t)
	path, lease := d.start("blob-a", "acme")
	id := path[strings.LastIndex(path, "/")+1:]
	tried := map[string]error{}
	kept := d.door
	d.door = d.peekDoor(tried)
	if res := d.do(http.MethodPatch, "/v2/blob-a/peek/"+id, "any", []byte("intruder"), nil); res.Code != http.StatusOK {
		t.Fatalf("the look: %d", res.Code)
	}
	for _, form := range []string{"Stream", "Commit", "Abandon", "TakeLease"} {
		if !errors.Is(tried[form], blob.ErrCaller) {
			t.Errorf("%s from a route public to read: %v, want ErrCaller", form, tried[form])
		}
	}
	d.door = kept
	if res := d.part(path, "acme", lease, 0, []byte("kept")); res.Code != http.StatusAccepted || res.Header().Get(examplemodule.HeaderReceived) != "4" {
		t.Errorf("the writer afterwards: %d, holds %q, want the upload as it was", res.Code, res.Header().Get(examplemodule.HeaderReceived))
	}
}
