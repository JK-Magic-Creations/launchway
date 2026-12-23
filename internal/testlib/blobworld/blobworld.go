// Package blobworld is a cell as the server makes one for a module that keeps bytes: its database, blob storage over files, the
// keys, the job queue running, and the module started on them. A module imports only the kernel's surface, in its tests as in its
// code, so what needs more than that is made here. It is test code: no product imports it.
package blobworld

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/filesystem"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// World is the cell and what runs on it.
type World struct {
	Started  *module.Started
	Cell     *wall.Cell
	Blobs    *blob.Service
	Keys     *crypt.Service
	Recorder *recordtest.MemoryRecorder
	Clock    *clock.Fake
	Units    *work.Checker
	Queue    *jobs.Queue
}

// New makes a cell with the module started on it, asking the authorizer what a caller may do, and runs its queue until the test
// ends. Its clock stands at now, which is to be the time of the run: the age of what a store holds is judged by the store.
func New(t testing.TB, mod module.Module, authorizer api.UnitAuthorizer, now time.Time, config ...func(*blob.Config)) *World {
	t.Helper()
	set, err := module.Load(mod)
	if err != nil {
		t.Fatal(err)
	}
	w := &World{Keys: crypttest.New(t), Clock: clock.NewFake(now), Recorder: recordtest.Memory()}
	software, err := moduletest.GraphFor(set)
	if err != nil {
		t.Fatal(err)
	}
	places, err := projects.New(projects.Config{Recorder: w.Recorder, Clock: w.Clock, Kinds: set.ResourceKinds(), Graph: software})
	if err != nil {
		t.Fatal(err)
	}
	part := &blobsLate{}
	participants := append([]tenancy.Participant{w.Keys.Participant()}, set.Participants(w.Clock)...)
	man := mod.Manifest()
	w.Cell, _ = wall.NewCellWith(t, wall.Pool{Participants: append(participants, part), Settings: set},
		wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir}))

	forwarded := &queueLate{}
	w.Blobs = newBlobs(t, set, w, forwarded, config)
	reg := moduletest.NewRegistry()
	if err = w.Blobs.Register(jobs.RegistryOf(reg)); err != nil {
		t.Fatal(err)
	}
	var bookkeeping []work.Bookkeeping
	for _, m := range set.Manifests() {
		bookkeeping = append(bookkeeping, m.Bookkeeping...)
	}
	w.Units = wall.Checker(t, w.Cell, bookkeeping...)
	late := &jobs.Late{}
	w.Started, err = set.Start(t.Context(), module.Deps{Graph: software, Jobs: jobs.RegistryOf(reg), Queue: late.Units(), Clock: w.Clock, Logger: slog.New(slog.NewTextHandler(t.Output(), nil)),
		Projects: places.Units(), Blobs: module.NewBlobs(w.Blobs.Units(), w.Blobs.UploadUnits(), nil), Crypt: w.Keys,
		Authorizer: authorizer, Organizations: api.CellOrganizations(w.Cell)})
	if err != nil {
		t.Fatal(err)
	}
	queue, start := moduletest.Queue(t, moduletest.QueueParts{Cell: w.Cell, Registry: reg, Clock: w.Clock, Crypt: w.Keys, Recorder: w.Recorder, Units: w.Units})
	forwarded.q = queue
	w.Queue = queue
	if err = late.Set(queue); err != nil {
		t.Fatal(err)
	}
	part.s = w.Blobs
	if _, err = w.Blobs.CheckStores(t.Context()); err != nil {
		t.Fatal(err)
	}
	start()
	return w
}

// Organization is a new Organization of the cell, with its keys.
func (w *World) Organization(t testing.TB, slug string) tenancy.Scope {
	t.Helper()
	scope := wall.NewOrganization(t, w.Cell, slug)
	crypttest.Provision(t, w.Keys, scope)
	return scope
}

// newBlobs is blob storage for the world's cell, over a filesystem store, with its queue set later.
func newBlobs(t testing.TB, set *module.Set, w *World, queue *queueLate, config []func(*blob.Config)) *blob.Service {
	t.Helper()
	fs, err := filesystem.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	stores, err := blob.NewStores(blob.StoreSpec{ID: "disk", Region: "here", Store: fs})
	if err != nil {
		t.Fatal(err)
	}
	reg := w.Recorder.Registry()
	if err = errors.Join(api.DeclareKinds(reg), set.DeclareKinds(reg), projects.DeclareKinds(reg), blob.DeclareKinds(reg)); err != nil {
		t.Fatal(err)
	}
	cfg := &blob.Config{Stores: stores, DefaultStore: "disk", Cell: w.Cell, Keys: w.Keys, Recorder: w.Recorder, Clock: w.Clock,
		ErasureClock: w.Clock, Queue: queue, Kinds: append(blob.DefaultKinds(), set.BlobKinds()...)}
	for _, change := range config {
		change(cfg)
	}
	blobs, err := blob.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return blobs
}

// blobsLate is the blob part's participant in a deletion, for a cell that is made before the part is.
type blobsLate struct{ s *blob.Service }

func (*blobsLate) Name() string { return blob.ParticipantName }

func (l *blobsLate) Refuse(ctx context.Context, scope tenancy.Scope) error {
	return l.s.DeletionParticipant().Refuse(ctx, scope)
}

func (l *blobsLate) Erase(ctx context.Context, e *tenancy.Erasure) (bool, error) {
	return l.s.DeletionParticipant().Erase(ctx, e)
}

// queueLate hands what the blob part enqueues to the queue, which is made after the parts that fill its registry.
type queueLate struct{ q *jobs.Queue }

func (l *queueLate) Enqueue(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind string, payload any, opts ...jobs.Option) (jobs.JobID, error) {
	return l.q.Enqueue(ctx, tx, scope, kind, payload, opts...)
}
