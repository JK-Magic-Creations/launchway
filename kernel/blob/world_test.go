package blob_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/sigv4"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/filesystem"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/remote"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/s3"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/s3/fakes3"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/keystore"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// The names of the stores of a world.
const (
	FSStore        = "fs"
	DedicatedStore = "private"
	S3Store        = "s3"
	AgentStore     = "agent"
	// SecondFS is a second filesystem store in another region, for the placement tests.
	SecondFS = "fs-eu"
)

// Bucket is the bucket of the fake S3 server.
const Bucket = "blobs"

// worldOptions changes a world.
type worldOptions struct {
	// Config changes the configuration of the service before it is made.
	Config func(*blob.Config)
	// Faulty puts a faultyStore in front of the filesystem store (testWorld.Faulty).
	Faulty bool
	// WrapFS wraps the filesystem store, to inject faults.
	WrapFS func(store.Store) store.Store
	// NoKeys leaves the key service out of the part's configuration (the queue still has it).
	NoKeys bool
	// NoCheck leaves the stores unchecked: the self-check is not run when the world is made.
	NoCheck bool
	// IgnoreConditional makes the fake S3 overwrite where a create-only write is asked.
	IgnoreConditional bool
	// RealPolicy keeps the undo windows of the kinds as declared (7 days, 1 hour); otherwise every kind has an undo window of 15
	// minutes, so a test that deletes does not have to wait for days.
	RealPolicy bool
	// PoolSize is the size of the cell's pool; zero is the default.
	PoolSize wall.Pool
	// NoContentScopes leaves the authority over content scopes out of the part's configuration.
	NoContentScopes bool
	// DatabaseClock leaves ErasureClock unset, so the erasure is judged by the database's clock; otherwise it is the world's clock.
	DatabaseClock bool
}

// testWorld is a cell, a service on top of it, the stores and two Organizations.
type testWorld struct {
	T    testing.TB
	Cell *admin.Cell
	// AppURL is the address of the database as the application login, for the plan tests.
	AppURL string
	Clock  *clock.Fake
	Svc    *blob.Service
	// Ledger is the recorder: the entries of the Organizations' ledgers.
	Ledger *ledger
	Queue  *operate.Queue
	// jobs is what the service enqueues through.
	jobs *forward
	// Keys is the key service: the Organizations' keys, which the objects are sealed under and the queue seals what jobs carry
	// with. It is the cell's first participant of a deletion.
	Keys *crypt.Service
	// KeysGone is the key service's participant of a deletion, as the cell runs it, with a way to make it fail and to see when it
	// destroyed the keys.
	KeysGone *keysFirst
	// Person is who acts in the requests of a test (Ctx).
	Person uuid.UUID
	// Operator is the operator of the installation who deletes Organizations in a test (Op).
	Operator uuid.UUID
	// FS is the filesystem store; FSDir is its directory.
	FS *filesystem.Store
	// Faulty wraps the filesystem store when worldOptions.Faulty is set.
	Faulty *faultyStore
	FSDir  string
	S3     *s3.Store
	// HTTP is a client that may reach the fake S3 server on the loopback, as a holder of a signed URL would.
	HTTP  *httpclient.Client
	Fake  *fakes3.Server
	Agent *remote.Fake
	// A and B are two Organizations.
	A, B tenancy.Scope

	// Scopes is the authority over content scopes: every scope may be read and written unless the test closes it.
	Scopes *scopeAuthority

	stores *blob.Stores
}

// scopeAuthority is a content scope authority whose answers a test sets: closed scopes may be neither read nor written.
type scopeAuthority struct {
	mu     sync.Mutex
	closed map[uuid.UUID]bool
	asked  int
}

// Close makes a content scope one the actor may not read or write.
func (a *scopeAuthority) Close(contentScope uuid.UUID) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closed[contentScope] = true
}

// Asked is how many times the part asked.
func (a *scopeAuthority) Asked() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.asked
}

func (a *scopeAuthority) may(contentScope uuid.UUID) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.asked++
	return !a.closed[contentScope]
}

func (a *scopeAuthority) MayRead(_ context.Context, _ tenancy.Scope, contentScope uuid.UUID) (bool, error) {
	return a.may(contentScope), nil
}

func (a *scopeAuthority) MayWrite(_ context.Context, _ tenancy.Scope, contentScope uuid.UUID) (bool, error) {
	return a.may(contentScope), nil
}

// Op is the context of a request of an operator of the installation, who deletes and sweeps Organizations: each call is a request
// of its own.
func (w *testWorld) Op() context.Context {
	return actortest.Operator(w.T.Context(), w.Operator, uuid.New())
}

// Ctx is the context of a request of the world's person: each call is a request of its own.
func (w *testWorld) Ctx() context.Context { return actortest.User(w.T.Context(), w.Person, uuid.New()) }

// startTime is the time of the clock at the start of a world.
func startTime() time.Time { return time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC) }

// UndoWindow is the undo window of every kind in an ordinary test world.
const UndoWindow = 15 * time.Minute

// MinPart is the smallest part of the world's filesystem uploads: small, so a test of parts is not a test of memory.
const MinPart = 64 << 10

// buildWorld makes a world. Placements are not set: a test says where each kind goes (PlaceAll).
func buildWorld(t testing.TB, o worldOptions) *testWorld {
	t.Helper()
	w := &testWorld{T: t, Clock: clock.NewFake(startTime()), FSDir: t.TempDir(), Person: uuid.New(), Operator: uuid.New()}
	w.Keys = crypttest.NewWith(t, crypttest.Ring(t), w.Clock)
	pool := o.PoolSize
	w.KeysGone = &keysFirst{inner: w.Keys.Participant()}
	pool.Participants = []tenancy.Participant{w.KeysGone, lateBlob{w}}
	pool.Erase = true
	w.Cell, w.AppURL = wall.NewCellWith(t, pool)
	fs, err := filesystem.New(w.FSDir)
	if err != nil {
		t.Fatal(err)
	}
	w.FS = fs
	w.Fake = fakes3.New(fakes3.Config{IgnoreConditional: o.IgnoreConditional, Clock: w.Clock, Bucket: Bucket, Credentials: sigv4.Credentials{AccessKeyID: "AKID" + "TESTBLOB", SecretAccessKey: "test-secret-" + "blob-0001"}})
	srv := httptest.NewServer(w.Fake)
	t.Cleanup(srv.Close)
	hc, err := httpclient.New(30*time.Second, httpclient.WithAllowedRange(httpclient.Range{Name: "loopback", Prefix: netip.MustParsePrefix("127.0.0.0/8")}))
	if err != nil {
		t.Fatal(err)
	}
	w.HTTP = hc
	w.S3, err = s3.New(s3.Config{Endpoint: srv.URL, Bucket: Bucket, Credentials: s3.Credentials{AccessKeyID: "AKID" + "TESTBLOB", SecretAccessKey: "test-secret-" + "blob-0001"}, Client: hc, Clock: w.Clock})
	if err != nil {
		t.Fatal(err)
	}
	w.Agent = remote.NewFake("agent")
	var fsStore store.Store = fs
	if o.Faulty {
		w.Faulty = newFaultyStore(fs)
		fsStore = w.Faulty
	}
	if o.WrapFS != nil {
		fsStore = o.WrapFS(fs)
	}
	dedicated, err := filesystem.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	eu, err := filesystem.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	w.A, w.B = w.org("blob-a"), w.org("blob-b")
	w.Ledger = newLedger(t, w.A, w.Clock)
	stores, err := blob.NewStores(
		blob.StoreSpec{ID: DedicatedStore, Region: "us", Store: dedicated, DedicatedTo: w.A.Organization().ID()},
		blob.StoreSpec{ID: FSStore, Region: "us", Store: fsStore},
		blob.StoreSpec{ID: SecondFS, Region: "eu", Store: eu},
		blob.StoreSpec{ID: S3Store, Region: "us", Store: w.S3},
		blob.StoreSpec{ID: AgentStore, Region: "site", Store: remote.New(w.Agent), Seam: blob.SeamAgent})
	if err != nil {
		t.Fatal(err)
	}
	w.stores = stores
	w.makeService(stores, o)
	return w
}

func (w *testWorld) makeService(stores *blob.Stores, o worldOptions) {
	t := w.T
	t.Helper()
	reg := operate.NewRegistry()
	cfg := blob.Config{Stores: stores, Cell: w.Cell, Recorder: w.Ledger, Clock: w.Clock, MinPartSize: MinPart, PartSize: MinPart * 4}
	if !o.DatabaseClock {
		cfg.ErasureClock = w.Clock
	}
	if !o.NoKeys {
		cfg.Keys = w.Keys
	}
	w.Scopes = &scopeAuthority{closed: map[uuid.UUID]bool{}}
	if !o.NoContentScopes {
		cfg.ContentScopes = w.Scopes
	}
	if !o.RealPolicy {
		cfg.Kinds = shortUndoKinds()
	}
	if o.Config != nil {
		o.Config(&cfg)
	}
	// The queue needs the registry before it is made, and the service needs the queue: the registry is filled by the service,
	// so the service is made with a forwarding queue.
	fwd := &forward{}
	cfg.Queue = fwd
	svc, err := blob.New(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = svc.Register(jobs.RegistryOf(reg)); err != nil {
		t.Fatal(err)
	}
	q, err := operate.NewQueue(operate.Config{Cell: w.Cell, Registry: reg, Clock: w.Clock, StateClock: w.Clock, Crypt: w.Keys, Recorder: w.Ledger, Units: wall.Checker(t, w.Cell)})
	if err != nil {
		t.Fatal(err)
	}
	fwd.q = jobs.QueueOf(q)
	w.Svc, w.Queue, w.jobs = svc, q, fwd
	if o.NoCheck {
		return
	}
	reports, err := svc.CheckStores(w.Ctx())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range reports {
		if !r.Passed && !o.IgnoreConditional {
			t.Fatalf("the store %s failed its self-check: %v", r.ID, r.Failures)
		}
	}
}

// validConfig is a configuration the part is made with, for a test that changes one thing in it.
func (w *testWorld) validConfig() blob.Config {
	w.T.Helper()
	cfg := blob.Config{Stores: w.stores, Cell: w.Cell, Keys: w.Keys, Recorder: w.Ledger, Queue: &forward{}, Clock: w.Clock}
	if _, err := blob.New(&cfg); err != nil {
		w.T.Fatalf("the configuration a test starts from: %v", err)
	}
	return cfg
}

// forward hands the service a queue that is made after it.
type forward struct {
	q *jobs.Queue
	// only, when set, is the one kind that reaches the queue: a test that counts its jobs keeps the others out.
	only string
}

func (f *forward) Enqueue(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string, payload any, opts ...jobs.Option) (jobs.JobID, error) {
	if f.only != "" && kind != f.only {
		return jobs.JobID{}, nil
	}
	return f.q.Enqueue(ctx, tx, scope, kind, payload, opts...)
}

func (w *testWorld) org(slug string) tenancy.Scope {
	w.T.Helper()
	o, err := w.Cell.Create(w.T.Context(), admin.CreateParams{Slug: slug})
	if err != nil {
		w.T.Fatal(err)
	}
	scope := admin.OrgScope(o)
	crypttest.Provision(w.T, w.Keys, scope)
	return scope
}

// PlaceAll sends every kind of the Organization to a store, sealed by the control plane.
func (w *testWorld) PlaceAll(scope tenancy.Scope, storeID string) {
	w.T.Helper()
	for _, d := range blob.DefaultKinds() {
		if _, err := w.Svc.SetPlacement(w.Ctx(), scope, blob.Placement{Kind: d.Kind, Store: storeID, SealMode: blob.SealHosted}); err != nil {
			w.T.Fatal(err)
		}
	}
}

// newHolder is a holder with a fresh id.
func newHolder() blob.Holder { return blob.Holder{Name: "test-record", ID: uuid.New()} }

// Upload makes an object of the kind with the content, through the control plane (the proxy path), cutting it into parts of the
// size given (zero is the service's).
func (w *testWorld) Upload(scope tenancy.Scope, kind string, data []byte, partSize int64) blob.Object {
	w.T.Helper()
	o, err := w.TryUpload(w.Ctx(), scope, kind, data, partSize, newHolder())
	if err != nil {
		w.T.Fatal(err)
	}
	return o
}

// TryUpload is Upload that returns the error.
func (w *testWorld) TryUpload(ctx context.Context, scope tenancy.Scope, kind string, data []byte, partSize int64, h blob.Holder) (blob.Object, error) {
	p := blob.SessionParams{Kind: kind, PlainSize: int64(len(data)), PartSize: partSize, Holder: h}
	if kind == blob.KindCache {
		p.Cache = &blob.CacheSource{}
	}
	sess, err := w.Svc.CreateSession(ctx, scope, p)
	if err != nil {
		return blob.Object{}, err
	}
	if err = w.SendParts(ctx, scope, sess, data); err != nil {
		return blob.Object{}, err
	}
	return w.Svc.Commit(ctx, scope, sess.ID)
}

// SendParts uploads every part of a session through the control plane.
func (w *testWorld) SendParts(ctx context.Context, scope tenancy.Scope, sess blob.Session, data []byte) error {
	for n := 1; n <= sess.Parts; n++ {
		lo := int64(n-1) * sess.PartSize
		hi := min(int64(len(data)), lo+sess.PartSize)
		part := data[lo:hi]
		if _, err := w.Svc.UploadPart(ctx, scope, sess.ID, n, bytes.NewReader(part), int64(len(part)), store.SHA256Hex(part)); err != nil {
			return err
		}
	}
	return nil
}

// Read reads a whole object through the control plane.
func (w *testWorld) Read(scope tenancy.Scope, id uuid.UUID, off, length int64) ([]byte, error) {
	r, err := w.Svc.Open(w.Ctx(), scope, id, off, length)
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	_, err = b.ReadFrom(r)
	if cerr := r.Close(); err == nil {
		err = cerr
	}
	return b.Bytes(), err
}

// Run runs a job of the service for the Organization.
func (w *testWorld) Run(scope tenancy.Scope, kind string, id uuid.UUID) {
	w.T.Helper()
	if err := w.RunErr(scope, kind, id); err != nil {
		w.T.Fatal(err)
	}
}

// RunErr is Run that returns the error.
func (w *testWorld) RunErr(scope tenancy.Scope, kind string, id uuid.UUID) error {
	payload := []byte(`{"id":"` + id.String() + `"}`)
	return w.Svc.RunJob(actortest.Job(w.T.Context(), kind, uuid.New()), scope, kind, payload)
}

// Settle runs the fold until nothing is left.
func (w *testWorld) Settle(scope tenancy.Scope) {
	w.T.Helper()
	w.Run(scope, blob.JobFold, uuid.Nil)
}

// Send makes the request a holder of a grant would: its method, URL and headers, with the body, and returns the status and the
// body of the answer.
func (w *testWorld) Send(g blob.Grant, body []byte) (int, []byte) {
	w.T.Helper()
	req, err := http.NewRequestWithContext(w.T.Context(), g.Method, g.URL, bytes.NewReader(body))
	if err != nil {
		w.T.Fatal(err)
	}
	if len(body) == 0 {
		req.Body = http.NoBody
	}
	for k, v := range g.Header {
		if !strings.EqualFold(k, "Content-Length") {
			req.Header.Set(k, v)
		}
	}
	if g.Method == http.MethodPut {
		req.ContentLength = int64(len(body))
	}
	resp, err := w.HTTP.Do(w.T.Context(), req)
	if err != nil {
		w.T.Fatal(err)
	}
	b, err := io.ReadAll(resp.Body)
	if err = errors.Join(err, resp.Body.Close()); err != nil {
		w.T.Fatal(err)
	}
	return resp.StatusCode, b
}

// NewOrg makes another Organization.
func (w *testWorld) NewOrg(slug string) tenancy.Scope { return w.org(slug) }

// Forget lets go of every reference of an object and deletes it, as a caller that owns the references would.
func (w *testWorld) Forget(scope tenancy.Scope, id uuid.UUID) error {
	err := tenancy.InOrg(w.Ctx(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, derr := blobdb.New(tx).DeleteRefsOfObject(ctx, blobdb.DeleteRefsOfObjectParams{OrgID: scope.Organization().ID(), ObjectID: id})
		return derr
	})
	if err != nil {
		return err
	}
	return w.Svc.Delete(w.Ctx(), scope, id)
}

// lateBlob is the participant of the blob part, made when the cell is: the service does not exist yet (it needs the queue, which
// needs the cell), so it is reached through the world when it is asked.
type lateBlob struct{ w *testWorld }

func (lateBlob) Name() string { return blob.ParticipantName }

func (l lateBlob) Refuse(ctx context.Context, scope tenancy.Scope) error {
	return l.w.Svc.DeletionParticipant().Refuse(ctx, scope)
}

func (l lateBlob) Erase(ctx context.Context, e *tenancy.Erasure) (bool, error) {
	return l.w.Svc.DeletionParticipant().Erase(ctx, e)
}

// shortUndoKinds is the declared kinds with an undo window of UndoWindow for each, so a test that deletes does not wait for days.
func shortUndoKinds() []blob.KindDecl {
	kinds := blob.DefaultKinds()
	for i := range kinds {
		kinds[i].UndoSeconds = int(UndoWindow / time.Second)
	}
	return kinds
}

// hold is the holder of a hold of the case named: the same name is the same holder.
func hold(name string) blob.Holder {
	return blob.Holder{Name: "legal.case", ID: uuid.NewSHA1(uuid.NameSpaceOID, []byte(name))}
}

// keysFirst is the key service's participant with a fault that a test can turn on, and a hook that runs when it has destroyed the
// keys of an Organization. It keeps the name and the mark of the first participant, so the cell still holds it to the first place.
type keysFirst struct {
	inner tenancy.First

	mu        sync.Mutex
	fail      error
	onDestroy func(uuid.UUID)
	destroyed map[uuid.UUID]bool
}

func (k *keysFirst) Name() string { return k.inner.Name() }
func (k *keysFirst) ErasesFirst() { k.inner.ErasesFirst() }

func (k *keysFirst) Refuse(ctx context.Context, scope tenancy.Scope) error {
	return k.inner.Refuse(ctx, scope)
}

func (k *keysFirst) Erase(ctx context.Context, e *tenancy.Erasure) (bool, error) {
	k.mu.Lock()
	fail, hook := k.fail, k.onDestroy
	k.mu.Unlock()
	if fail != nil {
		return false, fail
	}
	done, err := k.inner.Erase(ctx, e)
	if err != nil || !done {
		return done, err
	}
	// What the key service says it did is checked in its table: every key of the Organization is destroyed.
	var left int
	err = e.InOrg(ctx, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		recs, lerr := keystore.New().List(ctx, tx, e.Organization())
		for _, r := range recs {
			if r.State != crypt.StateDestroyed {
				left++
			}
		}
		return lerr
	})
	if err == nil && left > 0 {
		err = fmt.Errorf("the key participant said it was done and %d keys are not destroyed", left)
	}
	if err != nil {
		return false, err
	}
	k.mu.Lock()
	if k.destroyed == nil {
		k.destroyed = map[uuid.UUID]bool{}
	}
	k.destroyed[e.Organization()] = true
	k.mu.Unlock()
	if hook != nil {
		hook(e.Organization())
	}
	return true, nil
}

// Fail makes the destruction of keys fail with err, until it is called with nil.
func (k *keysFirst) Fail(err error) {
	k.mu.Lock()
	k.fail = err
	k.mu.Unlock()
}

// OnDestroy runs fn each time the keys of an Organization have been destroyed.
func (k *keysFirst) OnDestroy(fn func(uuid.UUID)) {
	k.mu.Lock()
	k.onDestroy = fn
	k.mu.Unlock()
}

// Destroyed says whether the keys of the Organization were destroyed by its deletion.
func (k *keysFirst) Destroyed(org uuid.UUID) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.destroyed[org]
}
