package examplemodule_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/examplemodule"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/filesystem"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// later hands what the blob part enqueues to the queue, which is made after the part that fills its registry.
type later struct{ q *jobs.Queue }

func (l *later) Enqueue(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string, payload any, opts ...jobs.Option) (jobs.JobID, error) {
	return l.q.Enqueue(ctx, tx, scope, kind, payload, opts...)
}

// lateBlob is the blob part's participant in a deletion, for a cell that is made before the part is.
type lateBlob struct{ s *blob.Service }

func (*lateBlob) Name() string { return blob.ParticipantName }

func (l *lateBlob) Refuse(ctx context.Context, scope tenancy.Scope) error {
	return l.s.DeletionParticipant().Refuse(ctx, scope)
}

func (l *lateBlob) Erase(ctx context.Context, e *tenancy.Erasure) (bool, error) {
	return l.s.DeletionParticipant().Erase(ctx, e)
}

// blobsOf is a blob part over a directory of the test, as a server makes one for the module's kind of object.
func blobsOf(t *testing.T, w *world, part *lateBlob) *module.Blobs {
	t.Helper()
	fs, err := filesystem.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stores, err := blob.NewStores(blob.StoreSpec{ID: "disk", Region: "here", Store: fs})
	if err != nil {
		t.Fatal(err)
	}
	if err = blob.DeclareKinds(w.rec.Registry()); err != nil {
		t.Fatal(err)
	}
	clk := clock.NewFake(time.Now())
	queue := &later{}
	svc, err := blob.New(&blob.Config{Stores: stores, DefaultStore: "disk", Cell: w.cell, Keys: w.keys, Recorder: w.rec, Clock: clk, Queue: queue,
		Kinds: append(blob.DefaultKinds(), blob.KindDecl{Kind: examplemodule.KindAttachment, Class: blob.ClassCustomerContent, Encrypted: true, LifetimeFrom: blob.LifetimeFromCreated, UndoSeconds: 900})})
	if err != nil {
		t.Fatal(err)
	}
	reg := operate.NewRegistry()
	if err = svc.Register(jobs.RegistryOf(reg)); err != nil {
		t.Fatal(err)
	}
	q, err := operate.NewQueue(operate.Config{Cell: w.cell, Registry: reg, Clock: clk, StateClock: clk, Crypt: w.keys, Recorder: w.rec, Units: w.units})
	if err != nil {
		t.Fatal(err)
	}
	queue.q, part.s = jobs.QueueOf(q), svc
	if _, err = svc.CheckStores(t.Context()); err != nil {
		t.Fatal(err)
	}
	return module.NewBlobs(svc.Units(), svc.UploadUnits(), nil)
}

// uploader is a client of the module's upload routes.
type uploader func(method, path string, headers map[string]string, body string) *httptest.ResponseRecorder

func uploaderOf(t *testing.T, w *world, blobs *module.Blobs) uploader {
	t.Helper()
	door, err := api.NewProtocol(api.ProtocolConfig{Module: "example", ProtocolDecl: examplemodule.NotesProtocol(blobs), Organizations: api.CellOrganizations(w.cell),
		Authenticator: protocolAnyone{}, Authorizer: everything{}, Recorder: w.rec, Units: w.units, Clock: clock.NewFake(time.Now()), Reserved: admin.CannotBeSlug})
	if err != nil {
		t.Fatal(err)
	}
	return func(method, path string, headers map[string]string, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(t.Context(), method, "https://registry.example.com"+path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer x")
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		res := httptest.NewRecorder()
		door.ServeHTTP(res, req)
		return res
	}
}

// begin starts an upload and says where it is and which lease its writer holds.
func (do uploader) begin(t *testing.T) (path, lease string) {
	t.Helper()
	res := do(http.MethodPost, "/v2/acme/uploads", nil, "")
	if res.Code != http.StatusAccepted || res.Header().Get("Location") == "" {
		t.Fatalf("start an upload: %d %q", res.Code, res.Body.String())
	}
	return res.Header().Get("Location"), res.Header().Get(examplemodule.HeaderLease)
}

func digestOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// The module's upload routes take a body in parts and commit it only under its own digest: a part at the wrong place says where the
// upload stands, and what was committed reads back whole and in ranges.
func TestTheExampleModulesUploadsAreTakenInPartsCommittedUnderTheirDigestAndReadBack(t *testing.T) {
	part := &lateBlob{}
	w := newWorld(t, part)
	do := uploaderOf(t, w, blobsOf(t, w, part))
	path, lease := do.begin(t)
	send := func(offset, body string) *httptest.ResponseRecorder {
		return do(http.MethodPatch, path, map[string]string{examplemodule.HeaderLease: lease, examplemodule.HeaderOffset: offset}, body)
	}
	data := strings.Repeat("abcdefgh", 100)
	if res := send("0", data[:500]); res.Code != http.StatusAccepted || res.Header().Get(examplemodule.HeaderReceived) != "500" {
		t.Fatalf("the first part: %d, holds %q", res.Code, res.Header().Get(examplemodule.HeaderReceived))
	}
	if res := send("100", data[100:]); res.Code != http.StatusRequestedRangeNotSatisfiable || res.Header().Get(examplemodule.HeaderReceived) != "500" {
		t.Errorf("a part at the wrong place: %d, holds %q", res.Code, res.Header().Get(examplemodule.HeaderReceived))
	}
	if res := send("500", data[500:]); res.Code != http.StatusAccepted {
		t.Fatalf("the second part: %d", res.Code)
	}
	commit := map[string]string{examplemodule.HeaderLease: lease, examplemodule.HeaderSize: strconv.Itoa(len(data)), examplemodule.HeaderDigest: digestOf(data)}
	if res := do(http.MethodPut, path, commit, ""); res.Code != http.StatusCreated {
		t.Fatalf("the commit: %d %q", res.Code, res.Body.String())
	}
	for name, c := range map[string]struct {
		headers map[string]string
		want    string
	}{
		"whole":   {nil, data},
		"a range": {map[string]string{examplemodule.HeaderOffset: "10", examplemodule.HeaderSize: "20"}, data[10:30]},
	} {
		if res := do(http.MethodGet, path+"/content", c.headers, ""); res.Code != http.StatusOK || res.Body.String() != c.want {
			t.Errorf("%s: %d, %d bytes", name, res.Code, res.Body.Len())
		}
	}
}

// What the upload routes cannot serve is refused in the module's format: a number that is none, a digest that is none or not the bytes',
// an upload that is not there and a server that has no blob storage.
func TestTheExampleModulesUploadsRefuseWhatTheyCannotServe(t *testing.T) {
	part := &lateBlob{}
	w := newWorld(t, part)
	do := uploaderOf(t, w, blobsOf(t, w, part))
	path, lease := do.begin(t)
	missing := "/v2/acme/uploads/" + uuid.NewString()
	for name, c := range map[string]struct {
		method, path string
		headers      map[string]string
		want         int
	}{
		"an offset that is no number": {http.MethodPatch, path, map[string]string{examplemodule.HeaderOffset: "x"}, http.StatusBadRequest},
		"a size that is no number":    {http.MethodPut, path, map[string]string{examplemodule.HeaderSize: "x"}, http.StatusBadRequest},
		"a digest that is no hex":     {http.MethodPut, path, map[string]string{examplemodule.HeaderLease: lease, examplemodule.HeaderDigest: "zz"}, http.StatusBadRequest},
		"an id that is none":          {http.MethodPatch, "/v2/acme/uploads/nope", nil, http.StatusNotFound},
		"an upload that is not there": {http.MethodPatch, missing, nil, http.StatusNotFound},
		"a read of one not there":     {http.MethodGet, missing + "/content", nil, http.StatusNotFound},
	} {
		if res := do(c.method, c.path, c.headers, ""); res.Code != c.want {
			t.Errorf("%s: %d, want %d", name, res.Code, c.want)
		}
	}
	// A commit under the digest of other bytes abandons the upload.
	wrong := map[string]string{examplemodule.HeaderLease: lease, examplemodule.HeaderSize: "0", examplemodule.HeaderDigest: digestOf("x")}
	if res := do(http.MethodPut, path, wrong, ""); res.Code != http.StatusBadRequest {
		t.Errorf("a digest of other bytes: %d", res.Code)
	}
	other, otherLease := do.begin(t)
	for name, headers := range map[string]map[string]string{
		"an offset that is no number of a read": {examplemodule.HeaderOffset: "x"},
		"a size that is no number of a read":    {examplemodule.HeaderSize: "x"},
	} {
		if res := do(http.MethodGet, other+"/content", headers, ""); res.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, res.Code)
		}
	}
	if res := do(http.MethodGet, other+"/content", map[string]string{examplemodule.HeaderOffset: "-1", examplemodule.HeaderLease: otherLease}, ""); res.Code == http.StatusOK {
		t.Errorf("a read from before the start: %d", res.Code)
	}
	bare := uploaderOf(t, w, nil)
	if res := bare(http.MethodPost, "/v2/acme/uploads", nil, ""); res.Code != http.StatusInternalServerError {
		t.Errorf("a server with no blob storage: %d", res.Code)
	}
}
