package registry_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/blobworld"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/registryfix/registryfixdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry"
)

// The callers of the tests, by their token. Each is a member of acme but "stranger", who is a member of globex only; "both" is a
// member of both; "third" and "fourth" are members of initech. A member of an Organization holds the permissions of their role in it.
var callers = map[string]struct {
	id    uuid.UUID
	roles map[string][]string
}{
	"owner":      {uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b60"), map[string][]string{"acme": {"registry.read", "registry.push", "registry.delete", "registry.uploads"}}},
	"developer":  {uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b61"), map[string][]string{"acme": {"registry.read", "registry.push"}}},
	"viewer":     {uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b62"), map[string][]string{"acme": {"registry.read"}}},
	"maintainer": {uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b63"), map[string][]string{"acme": {"registry.read", "registry.delete"}}},
	"stranger":   {uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b64"), map[string][]string{"globex": {"registry.read", "registry.push", "registry.delete"}}},
	"third":      {uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b66"), map[string][]string{"initech": {"registry.read", "registry.push"}}},
	"fourth":     {uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b67"), map[string][]string{"initech": {"registry.read", "registry.push"}}},
	"both":       {uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4b65"), map[string][]string{"acme": {"registry.read", "registry.push", "registry.delete"}, "globex": {"registry.read", "registry.push", "registry.delete"}}},
}

type byToken struct{ now func() time.Time }

func (byToken) AuthenticateTransport(_ context.Context, header string) (api.Principal, error) {
	c, ok := callers[strings.TrimPrefix(header, "Bearer ")]
	if !ok {
		return api.Principal{}, api.ErrUnauthenticated
	}
	return api.Principal{ID: c.id, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
}

type byRole struct {
	slugs map[uuid.UUID]string
	// removed holds the ids of the callers who are members no more, and leaving those who are once they have been asked about once.
	removed, leaving *sync.Map
}

func (r byRole) Authorize(_ context.Context, req api.AuthzRequest) error {
	if _, gone := r.removed.Load(req.Principal.ID); gone {
		return api.ErrDenied
	}
	if _, goes := r.leaving.LoadAndDelete(req.Principal.ID); goes {
		defer r.removed.Store(req.Principal.ID, true)
	}
	for _, c := range callers {
		if c.id == req.Principal.ID && slices.Contains(c.roles[r.slugs[req.Organization.ID()]], req.Permission) {
			return nil
		}
	}
	return api.ErrDenied
}

// AuthorizeIn answers as Authorize does: the roles are in memory, so there is nothing to read in the unit.
func (r byRole) AuthorizeIn(ctx context.Context, _ *work.Unit, req api.AuthzRequest) error {
	return r.Authorize(ctx, req)
}

type world struct {
	queue  *jobs.Queue
	t      *testing.T
	clock  *clock.Fake
	rec    *recordtest.MemoryRecorder
	cell   *wall.Cell
	acme   tenancy.Scope
	globex tenancy.Scope
	door   http.Handler
	// removed and leaving are the Authorizer's (byRole).
	removed, leaving *sync.Map
	// api serves the module's operations.
	api http.Handler
	// blobs is where the storage the Organization uses is asked of.
	blobs *blob.Service
}

// remove makes the caller a member no more.
func (w *world) remove(token string) { w.removed.Store(callers[token].id, true) }

// removeOnceAsked removes the caller when the door has asked about them and let their next request in.
func (w *world) removeOnceAsked(token string) { w.leaving.Store(callers[token].id, true) }

func newWorld(t *testing.T, config ...func(*blob.Config)) *world {
	t.Helper()
	slugs := map[uuid.UUID]string{}
	removed, leaving := &sync.Map{}, &sync.Map{}
	authz := byRole{slugs: slugs, removed: removed, leaving: leaving}
	cell := blobworld.New(t, registry.Module{}, authz, time.Now(), config...)
	acme, globex := cell.Organization(t, "acme"), cell.Organization(t, "globex")
	slugs[acme.Organization().ID()], slugs[globex.Organization().ID()] = "acme", "globex"
	slugs[cell.Organization(t, "initech").Organization().ID()] = "initech"
	return &world{t: t, clock: cell.Clock, rec: cell.Recorder, cell: cell.Cell, blobs: cell.Blobs, queue: cell.Queue, acme: acme, globex: globex,
		door: newDoor(t, cell, authz), api: newAPI(t, cell, authz), removed: removed, leaving: leaving}
}

// ask sends one request of a caller ("" is no credential) and reads the answer.
func (w *world) ask(token, method, path string, body string, header ...string) *httptest.ResponseRecorder {
	w.t.Helper()
	return w.send(token, method, path, strings.NewReader(body), header...)
}

// send is ask with a body the test hands out as it likes.
func (w *world) send(token, method, path string, body io.Reader, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(w.t.Context(), method, "https://registry.example.com"+path, body)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res := httptest.NewRecorder()
	w.door.ServeHTTP(res, req)
	return res
}

// want holds an answer to a status.
func (w *world) want(status int, res *httptest.ResponseRecorder, what string) *httptest.ResponseRecorder {
	w.t.Helper()
	if res.Code != status {
		w.t.Fatalf("%s: %d %q, want %d", what, res.Code, res.Body.String(), status)
	}
	return res
}

// code is the protocol's code of a refusal.
func code(res *httptest.ResponseRecorder) string {
	var body struct {
		Errors []struct {
			Code string `json:"code"`
		} `json:"errors"`
	}
	if json.Unmarshal(res.Body.Bytes(), &body) != nil || len(body.Errors) == 0 {
		return ""
	}
	return body.Errors[0].Code
}

func digestOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return "sha256:" + hex.EncodeToString(sum[:])
}

const (
	manifestType = "application/vnd.oci.image.manifest.v1+json"
	indexType    = "application/vnd.oci.image.index.v1+json"
)

// pushBlob uploads a blob whole in one request, as the repository's address and the content, and answers its digest.
func (w *world) pushBlob(token, repo, content string) string {
	w.t.Helper()
	d := digestOf(content)
	w.want(http.StatusCreated, w.ask(token, http.MethodPost, "/v2/"+repo+"/blobs/uploads/?digest="+d, content), "push a blob to "+repo)
	return d
}

// image is the manifest of an image of a config and layers.
func image(config string, layers ...string) string {
	descriptor := func(c string) string {
		return `{"mediaType":"application/vnd.oci.image.layer.v1.tar","digest":"` + digestOf(c) + `","size":` + strconv.Itoa(len(c)) + `}`
	}
	parts := make([]string, len(layers))
	for i, l := range layers {
		parts[i] = descriptor(l)
	}
	return `{"schemaVersion":2,"mediaType":"` + manifestType + `","config":` + descriptor(config) + `,"layers":[` + strings.Join(parts, ",") + `]}`
}

// index is the manifest of an index of manifests.
func index(children ...string) string {
	parts := make([]string, len(children))
	for i, c := range children {
		parts[i] = `{"mediaType":"` + manifestType + `","digest":"` + digestOf(c) + `","size":` + strconv.Itoa(len(c)) + `}`
	}
	return `{"schemaVersion":2,"mediaType":"` + indexType + `","manifests":[` + strings.Join(parts, ",") + `]}`
}

// pushImage pushes an image's blobs and its manifest under the tag, and answers the manifest.
func (w *world) pushImage(token, repo, tag, config string, layers ...string) string {
	w.t.Helper()
	w.pushBlob(token, repo, config)
	for _, l := range layers {
		w.pushBlob(token, repo, l)
	}
	m := image(config, layers...)
	w.want(http.StatusCreated, w.ask(token, http.MethodPut, "/v2/"+repo+"/manifests/"+tag, m, "Content-Type", manifestType), "push "+repo+":"+tag)
	return m
}

// facts are the facts of the ledger's entries of a kind, in order.
func (w *world) facts(kind string) []map[string]any {
	var out []map[string]any
	for _, e := range w.rec.Entries() {
		if string(e.Kind) != kind {
			continue
		}
		f := map[string]any{}
		if err := json.Unmarshal(e.Facts, &f); err != nil {
			w.t.Fatal(err)
		}
		out = append(out, f)
	}
	return out
}

// later moves the clock and waits until the queue has nothing to do: the collection that was waiting for it has run. A job that
// came due is made ready by the queue's next round, so the queue is to be seen idle for many looks in a row, its clock ticking.
func (w *world) later(d time.Duration) {
	w.t.Helper()
	w.clock.Advance(d)
	watching, stop := context.WithTimeout(w.t.Context(), 60*time.Second)
	defer stop()
	const idleLooks = 50
	idle := 0
	var st jobs.Stats
	ended := wait.Every(watching, 10*time.Millisecond, func(ctx context.Context) {
		err := wall.InOrg(ctx, w.acme, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
			st, err = w.queue.Stats(ctx, tx, w.acme)
			return err
		})
		if idle++; err != nil || st.Running != 0 || st.Pending != 0 {
			idle = 0
		}
		if idle >= idleLooks {
			stop()
		}
		w.clock.Advance(time.Millisecond)
	})
	if idle < idleLooks {
		w.t.Fatalf("the queue did not come to rest: %+v: %v", st, ended)
	}
}

// holders counts the objects of blob storage the module holds, once blob storage's jobs have run.
func (w *world) holders() int {
	w.t.Helper()
	w.later(0)
	var held int64
	if err := wall.InOrg(w.t.Context(), w.acme, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		held, err = registryfixdb.New(tx).HeldObjects(ctx)
		return err
	}); err != nil {
		w.t.Fatal(err)
	}
	return int(held)
}

// call sends one operation of the contract as the caller and gives the status and the answer.
func (w *world) call(token, method, path, body string) (int, string) {
	w.t.Helper()
	req := httptest.NewRequestWithContext(w.t.Context(), method, "/v1/organizations/acme/registry/repositories"+path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	res := httptest.NewRecorder()
	w.api.ServeHTTP(res, req)
	return res.Code, res.Body.String()
}

// repositoryID is the id the API has for the repository of the name.
func (w *world) repositoryID(name string) string {
	w.t.Helper()
	status, answer := w.call("viewer", http.MethodGet, "", "")
	var page registry.RepositoryPage
	if err := json.Unmarshal([]byte(answer), &page); status != http.StatusOK || err != nil {
		w.t.Fatalf("the repositories: %d %s", status, answer)
	}
	for _, r := range page.Items {
		if r.Name == name {
			return r.ID
		}
	}
	w.t.Fatalf("there is no repository %s in %s", name, answer)
	return ""
}

// removeRepository deletes a repository as an Owner does, and waits for what it held to be taken out.
func (w *world) removeRepository(name string) {
	w.t.Helper()
	status, answer := w.call("owner", http.MethodPost, "/"+w.repositoryID(name)+"/delete", `{"confirm":"`+name+`"}`)
	if status != http.StatusNoContent {
		w.t.Fatalf("delete %s: %d %s", name, status, answer)
	}
	w.later(0)
}

// Authenticate is the callers' tokens at the API: a person who proved their passkey just now.
func (b byToken) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	p, err := b.AuthenticateTransport(ctx, r.Header.Get("Authorization"))
	p.AuthTime = b.now()
	return p, err
}

// newAPI is the module's operations as the server serves them.
func newAPI(t *testing.T, cell *blobworld.World, authz byRole) http.Handler {
	t.Helper()
	srv, err := api.NewServer(t.Context(), api.Config{Modules: cell.Started.API(), Units: cell.Units, Organizations: api.CellOrganizations(cell.Cell), Authenticator: byToken{now: cell.Clock.Now},
		Authorizer: authz, Clock: cell.Clock, Logger: slog.New(slog.NewTextHandler(t.Output(), nil)), CursorKeys: [][]byte{bytes.Repeat([]byte("k"), 32)},
		Recorder: cell.Recorder, Crypt: cell.Keys, Ready: cell.Started.Ready()})
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

// newDoor is the module's protocol door as the server makes it.
func newDoor(t *testing.T, cell *blobworld.World, authz byRole) http.Handler {
	t.Helper()
	doors := cell.Started.Protocols()
	if len(doors) != 1 {
		t.Fatalf("the module has %d doors", len(doors))
	}
	door, err := api.NewProtocol(api.ProtocolConfig{Module: doors[0].Module, ProtocolDecl: doors[0].Decl, Organizations: api.CellOrganizations(cell.Cell),
		Authenticator: byToken{now: cell.Clock.Now}, Authorizer: authz, Limiter: api.NewTokenBucket(cell.Clock, api.DefaultBuckets()),
		Recorder: cell.Recorder, Units: cell.Units, Clock: cell.Clock, Logger: slog.New(slog.NewTextHandler(t.Output(), nil)), Reserved: wall.CannotBeSlug})
	if err != nil {
		t.Fatal(err)
	}
	return door
}

// apiAsk asks the management API with no body.
func (w *world) apiAsk(token, method, path string) *httptest.ResponseRecorder {
	w.t.Helper()
	req := httptest.NewRequestWithContext(w.t.Context(), method, path, http.NoBody)
	req.Header.Set("Authorization", "Bearer "+token)
	res := httptest.NewRecorder()
	w.api.ServeHTTP(res, req)
	return res
}
