package blob_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
)

func reportOf(t *testing.T, w *testWorld, id string) blob.StoreReport {
	t.Helper()
	for _, r := range w.Svc.StoreReports() {
		if r.ID == id {
			return r
		}
	}
	t.Fatalf("no report for %s", id)
	return blob.StoreReport{}
}

func TestEveryKindOfStorePassesItsSelfCheck(t *testing.T) {
	w := newWorld(t)
	for _, id := range []string{FSStore, SecondFS, S3Store, AgentStore} {
		r := reportOf(t, w, id)
		if !r.Passed || len(r.Failures) != 0 || r.CheckedAt.IsZero() {
			t.Errorf("%s: %+v", id, r)
		}
	}
	if r := reportOf(t, w, S3Store); r.ClockSkew != 0 || len(r.Notes) != 0 {
		t.Errorf("the S3 store tells its time and lists, so nothing is left unchecked: %+v", r)
	}
	if r := reportOf(t, w, AgentStore); len(r.Notes) == 0 {
		t.Error("what an agent store is trusted for is not said")
	}
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Errorf("the check left %d files behind", n)
	}
	if objs := w.Fake.Objects(); len(objs) != 0 || w.Fake.OpenUploads() != 0 {
		t.Errorf("the check left %v and %d uploads at the S3 store", objs, w.Fake.OpenUploads())
	}
}

func TestAStoreThatOverwritesOnASecondWriteFailsItsCheckAndGetsNoNewWrites(t *testing.T) {
	w := buildWorld(t, worldOptions{IgnoreConditional: true})
	r := reportOf(t, w, S3Store)
	if r.Passed || !slices.ContainsFunc(r.Failures, func(f string) bool { return strings.Contains(f, "create-only") }) {
		t.Fatalf("a store that does not refuse a second write passed: %+v", r)
	}
	if !reportOf(t, w, FSStore).Passed {
		t.Error("the other stores are held to the failure of this one")
	}
	w.PlaceAll(w.A, S3Store)
	_, err := w.Svc.CreateSession(t.Context(), w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 10, Holder: newHolder()})
	if !errors.Is(err, blob.ErrStoreNotUsable) {
		t.Errorf("a session for a store that failed its check: %v", err)
	}
	if objs := w.Fake.Objects(); len(objs) != 0 {
		t.Errorf("the probe objects were not removed: %v", objs)
	}
}

func TestAStoreThatWasNeverCheckedIsNotUsed(t *testing.T) {
	w := buildWorld(t, worldOptions{NoCheck: true})
	w.PlaceAll(w.A, FSStore)
	_, err := w.Svc.CreateSession(t.Context(), w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 10, Holder: newHolder()})
	if !errors.Is(err, blob.ErrStoreNotUsable) {
		t.Errorf("a session for a store that was never checked: %v", err)
	}
	if _, err = w.Svc.CheckStores(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err = w.Svc.CreateSession(t.Context(), w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 10, Holder: newHolder()}); err != nil {
		t.Errorf("after the check: %v", err)
	}
}

// skewed is a store that tells a time other than ours.
type skewed struct {
	store.Store
	by time.Duration
	at func() time.Time
}

func (s skewed) ServerTime(context.Context) (time.Time, error) { return s.at().Add(s.by), nil }

func TestAStoreWhoseClockIsFarFromOursFailsItsCheck(t *testing.T) {
	for name, c := range map[string]struct {
		by     time.Duration
		passes bool
	}{"fast": {2 * time.Minute, false}, "slow": {-2 * time.Minute, false}, "within a tenth of the lifetime": {20 * time.Second, true}} {
		t.Run(name, func(t *testing.T) {
			var w *testWorld
			w = buildWorld(t, worldOptions{NoCheck: true, WrapFS: func(fs store.Store) store.Store {
				return skewed{Store: fs, by: c.by, at: func() time.Time { return w.Clock.Now() }}
			}})
			if _, err := w.Svc.CheckStores(t.Context()); err != nil {
				t.Fatal(err)
			}
			r := reportOf(t, w, FSStore)
			if r.Passed != c.passes || r.ClockSkew != c.by {
				t.Errorf("a clock %v from ours: %+v", c.by, r)
			}
		})
	}
}

func TestAStoreThatListsWrongOrCannotReadBackFailsItsCheck(t *testing.T) {
	w := buildWorld(t, worldOptions{NoCheck: true, WrapFS: func(fs store.Store) store.Store { return forgetful{mustLister(t, fs)} }})
	if _, err := w.Svc.CheckStores(t.Context()); err != nil {
		t.Fatal(err)
	}
	r := reportOf(t, w, FSStore)
	if r.Passed || !slices.ContainsFunc(r.Failures, func(f string) bool { return strings.Contains(f, "listing") }) {
		t.Errorf("a listing that does not show the object: %+v", r)
	}
}

type storeLister interface {
	store.Store
	store.Lister
}

// forgetful lists nothing.
type forgetful struct{ storeLister }

func (forgetful) List(context.Context, string, string, int) ([]store.Entry, error) { return nil, nil }

func mustLister(t *testing.T, s store.Store) storeLister {
	t.Helper()
	l, ok := s.(storeLister)
	if !ok {
		t.Fatal("the store cannot list")
	}
	return l
}
