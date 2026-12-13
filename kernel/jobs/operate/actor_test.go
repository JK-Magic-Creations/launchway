package operate

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

const jobDone entry.Kind = "jobs.test.done"

// A handler records what it did, and the entry says the system did it by way of this job: the job's kind as the operation and its
// id as the request, never a person. The handler says nothing about who acts; the server stamps it before the handler runs.
func TestAJobsEntryIsTheSystemsByWayOfTheJob(t *testing.T) {
	reg := entry.NewRegistry()
	if err := reg.Declare("jobs", entry.Spec{Kind: jobDone, Explain: "A test job did its work."}); err != nil {
		t.Fatal(err)
	}
	var (
		recordErr error
		rec       *records.Recorder
	)
	w := newWorld(t, func(w *world) {
		var err error
		rec, err = records.New(t.Context(), reg, func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
			return admin.Housekeep(ctx, w.cell, fn)
		}, entry.WithClock(w.clock))
		if err != nil {
			t.Fatal(err)
		}
		handler := func(ctx context.Context, tx tenancy.Tx, lease Lease, _ []byte) error {
			recordErr = rec.Record(ctx, tx, lease.Scope, entry.Entry{Kind: jobDone, Target: entry.Ref{Kind: "jobs.job", ID: lease.Job}})
			return recordErr
		}
		if err = w.reg.register("record", handler, KindOptions{}); err != nil {
			t.Fatal(err)
		}
	}, func(c *Config) { c.Recorder = rec }) // one ledger, as the server has: its entries are the unit's own
	a := w.org("actor-a")
	id := w.enqueue(a, "record", `"x"`)
	if n := w.drain(w.q); n != 1 || recordErr != nil {
		t.Fatalf("ran %d jobs; the handler's record: %v", n, recordErr)
	}
	var got []entry.Row
	err := tenancy.InOrg(t.Context(), a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		got, err = records.List(ctx, tx, a, jobsDone())
		return err
	})
	if err != nil || len(got) != 1 {
		t.Fatalf("%d entries, %v", len(got), err)
	}
	r := got[0]
	if r.Actor != (entry.Actor{Kind: entry.ActorSystem, Via: entry.ViaJob}) || r.Operation != "record" || r.Request != id.String() || r.Target.ID != id {
		t.Errorf("the entry of the job is %+v", r)
	}
}

// The short transaction that records the result of a job of the long form runs as the job too.
func TestTheRecordOfALongJobIsTheSystemsByWayOfTheJob(t *testing.T) {
	reg := entry.NewRegistry()
	if err := reg.Declare("jobs", entry.Spec{Kind: jobDone, Explain: "A test job did its work."}); err != nil {
		t.Fatal(err)
	}
	var (
		recordErr error
		rec       *records.Recorder
	)
	w := newWorld(t, func(w *world) {
		var err error
		rec, err = records.New(t.Context(), reg, func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
			return admin.Housekeep(ctx, w.cell, fn)
		}, entry.WithClock(w.clock))
		if err != nil {
			t.Fatal(err)
		}
		long := func(_ context.Context, lease Lease, _ []byte) (txRecord, error) {
			return func(ctx context.Context, tx tenancy.Tx) error {
				recordErr = rec.Record(ctx, tx, lease.Scope, entry.Entry{Kind: jobDone, Target: entry.Ref{Kind: "jobs.job", ID: lease.Job}})
				return recordErr
			}, nil
		}
		if err = w.reg.registerLong("long-record", long, KindOptions{}); err != nil {
			t.Fatal(err)
		}
	}, func(c *Config) { c.Recorder = rec }) // one ledger, as the server has: its entries are the unit's own
	a := w.org("actor-long")
	id := w.enqueue(a, "long-record", `"x"`)
	if n := w.drain(w.q); n != 1 || recordErr != nil {
		t.Fatalf("ran %d jobs; the record of the result: %v", n, recordErr)
	}
	var got []entry.Row
	err := tenancy.InOrg(t.Context(), a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		got, err = records.List(ctx, tx, a, jobsDone())
		return err
	})
	if err != nil || len(got) != 1 || got[0].Actor.Kind != entry.ActorSystem || got[0].Request != id.String() {
		t.Errorf("the entries of the long job: %+v, %v", got, err)
	}
}

// Global work a job asks for is recorded in the installation's trail as the system's by way of that job: its kind as the operation
// and its id as the request, so the trail says which job asked.
func TestTheGlobalWorkOfAJobIsRecordedInTheJobsName(t *testing.T) {
	var globalErr error
	w := newWorld(t, func(w *world) {
		long := func(ctx context.Context, _ Lease, _ []byte) (txRecord, error) {
			globalErr = admin.Global(ctx, w.cell, "jobs.test_global", func(context.Context, tenancy.Tx) error { return nil })
			return func(context.Context, tenancy.Tx) error { return nil }, globalErr
		}
		if err := w.reg.registerLong("global-work", long, KindOptions{}); err != nil {
			t.Fatal(err)
		}
	}, nil)
	a := w.org("actor-global")
	id := w.enqueue(a, "global-work", `"x"`)
	if n := w.drain(w.q); n != 1 || globalErr != nil {
		t.Fatalf("ran %d jobs; the global work: %v", n, globalErr)
	}
	trail, err := w.cell.Trail(t.Context(), uuid.Nil, admin.MaxPageSize)
	if err != nil {
		t.Fatal(err)
	}
	var found []map[string]any
	for _, e := range trail {
		if e.Kind != "jobs.test_global" {
			continue
		}
		facts := map[string]any{}
		if err = json.Unmarshal(e.Facts, &facts); err != nil {
			t.Fatal(err)
		}
		if e.ActorKind != "system" || e.OperatorRef != uuid.Nil {
			t.Errorf("the job's global work is in the name of %q %s", e.ActorKind, e.OperatorRef)
		}
		found = append(found, facts)
	}
	if len(found) != 1 || found[0]["operation"] != "global-work" || found[0]["request"] != id.String() {
		t.Errorf("the job's global work left %v", found)
	}
}

// jobsDone asks for the entries of finished jobs over the months that can be searched now.
func jobsDone() records.Query {
	from, until := records.SearchWindow(time.Now())
	return records.Query{Kind: jobDone, From: from, Until: until}
}
