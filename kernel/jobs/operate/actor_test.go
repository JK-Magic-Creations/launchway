package operate

import (
	"context"
	"testing"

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
	var recordErr error
	w := newWorld(t, func(w *world) {
		rec, err := records.New(t.Context(), reg, func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
			return admin.Housekeep(ctx, w.cell, fn)
		}, entry.WithClock(w.clock))
		if err != nil {
			t.Fatal(err)
		}
		handler := func(ctx context.Context, tx tenancy.Tx, lease Lease, _ []byte) error {
			recordErr = rec.Record(ctx, tx, lease.Scope, entry.Entry{Kind: jobDone, Target: entry.Ref{Kind: "jobs.job", ID: lease.Job}})
			return recordErr
		}
		if err = w.reg.Register("record", handler, KindOptions{}); err != nil {
			t.Fatal(err)
		}
	}, nil)
	a := w.org("actor-a")
	id := w.enqueue(a, "record", `"x"`)
	if n := w.drain(w.q); n != 1 || recordErr != nil {
		t.Fatalf("ran %d jobs; the handler's record: %v", n, recordErr)
	}
	var got []entry.Row
	err := tenancy.InOrg(t.Context(), a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		got, err = records.List(ctx, tx, a, records.Query{Kind: jobDone})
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
	var recordErr error
	w := newWorld(t, func(w *world) {
		rec, err := records.New(t.Context(), reg, func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
			return admin.Housekeep(ctx, w.cell, fn)
		}, entry.WithClock(w.clock))
		if err != nil {
			t.Fatal(err)
		}
		long := func(_ context.Context, lease Lease, _ []byte) (Record, error) {
			return func(ctx context.Context, tx tenancy.Tx) error {
				recordErr = rec.Record(ctx, tx, lease.Scope, entry.Entry{Kind: jobDone, Target: entry.Ref{Kind: "jobs.job", ID: lease.Job}})
				return recordErr
			}, nil
		}
		if err = w.reg.RegisterLong("long-record", long, KindOptions{}); err != nil {
			t.Fatal(err)
		}
	}, nil)
	a := w.org("actor-long")
	id := w.enqueue(a, "long-record", `"x"`)
	if n := w.drain(w.q); n != 1 || recordErr != nil {
		t.Fatalf("ran %d jobs; the record of the result: %v", n, recordErr)
	}
	var got []entry.Row
	err := tenancy.InOrg(t.Context(), a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		got, err = records.List(ctx, tx, a, records.Query{Kind: jobDone})
		return err
	})
	if err != nil || len(got) != 1 || got[0].Actor.Kind != entry.ActorSystem || got[0].Request != id.String() {
		t.Errorf("the entries of the long job: %+v, %v", got, err)
	}
}
