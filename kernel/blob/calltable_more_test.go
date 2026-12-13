package blob_test

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
)

// The calls of the queries added after the first table. They are written with small helpers, one line for each query, because
// every query of a kind has the same shape: make the arguments, say what was given, run it, say what came back.

// rowsCall is a query that returns the number of rows it changed.
func rowsCall[P any](name string, mk func(call.Values) P, given func(*[]string, P), do func(context.Context, *blobdb.Queries, P) (int64, error)) call.Call[blobdb.Queries] {
	return call.Call[blobdb.Queries]{Name: name, Run: func(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
		var out call.Outcome
		a := mk(v)
		call.Tune(tune, name, &a)
		given(&out.Given, a)
		n, err := do(ctx, qr, a)
		out.Err, out.Number, out.HasNumber = err, n, true
		return out
	}}
}

// oneCall is a query that returns one value the table does not look into.
func oneCall[P any, R any](name string, mk func(call.Values) P, given func(*[]string, P), do func(context.Context, *blobdb.Queries, P) (R, error)) call.Call[blobdb.Queries] {
	return call.Call[blobdb.Queries]{Name: name, Run: func(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
		var out call.Outcome
		a := mk(v)
		call.Tune(tune, name, &a)
		given(&out.Given, a)
		_, err := do(ctx, qr, a)
		out.Err = err
		return out
	}}
}

// listCall is a query that returns rows, whose identifiers and texts are collected to be looked at.
func listCall[P any, R any](name string, mk func(call.Values) P, given func(*[]string, P), do func(context.Context, *blobdb.Queries, P) ([]R, error), each func(*[]string, R)) call.Call[blobdb.Queries] {
	return call.Call[blobdb.Queries]{Name: name, Run: func(ctx context.Context, qr *blobdb.Queries, v call.Values, tune call.TuneFunc) call.Outcome {
		var out call.Outcome
		a := mk(v)
		call.Tune(tune, name, &a)
		given(&out.Given, a)
		rows, err := do(ctx, qr, a)
		out.Err = err
		call.Each(&out.Returned, rows, each)
		return out
	}}
}

func orgOnly(dst *[]string, org uuid.UUID) { call.ID(dst, org) }

func moreCalls() []call.Call[blobdb.Queries] {
	return append(append(moreCallsA(), moreCallsB()...), policyCalls()...)
}

func moreCallsA() []call.Call[blobdb.Queries] {
	at := callTime()
	return []call.Call[blobdb.Queries]{
		oneCall("AnyActiveHold", func(v call.Values) uuid.UUID { return v.OrgID() }, orgOnly,
			func(ctx context.Context, q *blobdb.Queries, p uuid.UUID) (int64, error) {
				return q.AnyActiveHold(ctx, p)
			}),
		rowsCall("ClaimPart", func(v call.Values) blobdb.ClaimPartParams {
			return blobdb.ClaimPartParams{OrgID: v.OrgID(), ID: v.ID(), SessionID: v.ID(), PartNumber: 1, Size: 1, Checksum: make([]byte, 32), Etag: "e", Now: at}
		}, func(d *[]string, p blobdb.ClaimPartParams) {
			call.ID(d, p.OrgID)
			call.ID(d, p.ID)
			call.ID(d, p.SessionID)
		},
			func(ctx context.Context, q *blobdb.Queries, p blobdb.ClaimPartParams) (int64, error) {
				return q.ClaimPart(ctx, p)
			}),
		rowsCall("EraseObject", func(v call.Values) blobdb.EraseObjectParams {
			return blobdb.EraseObjectParams{OrgID: v.OrgID(), ID: v.ID()}
		},
			func(d *[]string, p blobdb.EraseObjectParams) { call.ID(d, p.OrgID); call.ID(d, p.ID) },
			func(ctx context.Context, q *blobdb.Queries, p blobdb.EraseObjectParams) (int64, error) {
				return q.EraseObject(ctx, p)
			}),
		oneCall("HasCacheDependents", func(v call.Values) blobdb.HasCacheDependentsParams {
			return blobdb.HasCacheDependentsParams{OrgID: v.OrgID(), ObjectID: v.ID()}
		}, func(d *[]string, p blobdb.HasCacheDependentsParams) { call.ID(d, p.OrgID); call.ID(d, p.ObjectID) },
			func(ctx context.Context, q *blobdb.Queries, p blobdb.HasCacheDependentsParams) (bool, error) {
				return q.HasCacheDependents(ctx, p)
			}),
		rowsCall("MarkErasing", func(v call.Values) blobdb.MarkErasingParams {
			return blobdb.MarkErasingParams{OrgID: v.OrgID(), Now: at, Due: at}
		},
			func(d *[]string, p blobdb.MarkErasingParams) { call.ID(d, p.OrgID) },
			func(ctx context.Context, q *blobdb.Queries, p blobdb.MarkErasingParams) (int64, error) {
				return q.MarkErasing(ctx, p)
			}),
		listCall("NextObjects", func(v call.Values) blobdb.NextObjectsParams {
			return blobdb.NextObjectsParams{OrgID: v.OrgID(), Batch: 10}
		},
			func(d *[]string, p blobdb.NextObjectsParams) { call.ID(d, p.OrgID) },
			func(ctx context.Context, q *blobdb.Queries, p blobdb.NextObjectsParams) ([]blobdb.NextObjectsRow, error) {
				return q.NextObjects(ctx, p)
			},
			func(d *[]string, r blobdb.NextObjectsRow) { call.ID(d, r.ID); call.Text(d, r.Store) }),
	}
}

func moreCallsB() []call.Call[blobdb.Queries] {
	at := callTime()
	return []call.Call[blobdb.Queries]{
		listCall("NextSessions", func(v call.Values) blobdb.NextSessionsParams {
			return blobdb.NextSessionsParams{OrgID: v.OrgID(), Until: at.AddDate(10, 0, 0), Batch: 10}
		}, func(d *[]string, p blobdb.NextSessionsParams) { call.ID(d, p.OrgID) },
			func(ctx context.Context, q *blobdb.Queries, p blobdb.NextSessionsParams) ([]blobdb.NextSessionsRow, error) {
				return q.NextSessions(ctx, p)
			},
			func(d *[]string, r blobdb.NextSessionsRow) { call.ID(d, r.ID); call.Text(d, r.State) }),
		listCall("NextTombstones", func(v call.Values) blobdb.NextTombstonesParams {
			return blobdb.NextTombstonesParams{OrgID: v.OrgID(), Due: call.Ptr(at), Batch: 10}
		}, func(d *[]string, p blobdb.NextTombstonesParams) { call.ID(d, p.OrgID) },
			func(ctx context.Context, q *blobdb.Queries, p blobdb.NextTombstonesParams) ([]blobdb.NextTombstonesRow, error) {
				return q.NextTombstones(ctx, p)
			},
			func(d *[]string, r blobdb.NextTombstonesRow) { call.ID(d, r.ID); call.Text(d, r.State) }),
		listCall("ExistingIDs", func(v call.Values) blobdb.ExistingIDsParams {
			return blobdb.ExistingIDsParams{OrgID: v.OrgID(), Ids: []uuid.UUID{v.ID()}}
		}, func(d *[]string, p blobdb.ExistingIDsParams) { call.ID(d, p.OrgID) },
			func(ctx context.Context, q *blobdb.Queries, p blobdb.ExistingIDsParams) ([]uuid.UUID, error) {
				return q.ExistingIDs(ctx, p)
			},
			func(d *[]string, r uuid.UUID) { call.ID(d, r) }),
		rowsCall("AddToSliceNumbered", func(v call.Values) blobdb.AddToSliceNumberedParams {
			return blobdb.AddToSliceNumberedParams{OrgID: v.OrgID(), Slice: 0, DFreeBytes: 1, DFreeObjects: 1}
		}, func(d *[]string, p blobdb.AddToSliceNumberedParams) { call.ID(d, p.OrgID) },
			func(ctx context.Context, q *blobdb.Queries, p blobdb.AddToSliceNumberedParams) (int64, error) {
				return q.AddToSliceNumbered(ctx, p)
			}),
		listCall("ReserveOneSlice", func(v call.Values) blobdb.ReserveOneSliceParams {
			return blobdb.ReserveOneSliceParams{OrgID: v.OrgID(), Bytes: 1, Objects: 1, Start: 0}
		}, func(d *[]string, p blobdb.ReserveOneSliceParams) { call.ID(d, p.OrgID) },
			func(ctx context.Context, q *blobdb.Queries, p blobdb.ReserveOneSliceParams) ([]int16, error) {
				return q.ReserveOneSlice(ctx, p)
			},
			func(*[]string, int16) {}),
		rowsCall("SetContentDigest", func(v call.Values) blobdb.SetContentDigestParams {
			return blobdb.SetContentDigestParams{OrgID: v.OrgID(), ID: v.ID(), ContentDigestSealed: crypttest.Envelope(), Was: "asserted"}
		}, func(d *[]string, p blobdb.SetContentDigestParams) { call.ID(d, p.OrgID); call.ID(d, p.ID) },
			func(ctx context.Context, q *blobdb.Queries, p blobdb.SetContentDigestParams) (int64, error) {
				return q.SetContentDigest(ctx, p)
			}),
		rowsCall("SetPartETag", func(v call.Values) blobdb.SetPartETagParams {
			return blobdb.SetPartETagParams{OrgID: v.OrgID(), SessionID: v.ID(), PartNumber: 1, Checksum: make([]byte, 32), Etag: "e"}
		}, func(d *[]string, p blobdb.SetPartETagParams) { call.ID(d, p.OrgID); call.ID(d, p.SessionID) },
			func(ctx context.Context, q *blobdb.Queries, p blobdb.SetPartETagParams) (int64, error) {
				return q.SetPartETag(ctx, p)
			}),
		oneCall("StoreHoldsOpenSessions", func(v call.Values) blobdb.StoreHoldsOpenSessionsParams {
			return blobdb.StoreHoldsOpenSessionsParams{OrgID: v.OrgID(), KindName: v.Text(), Store: v.Text()}
		}, func(d *[]string, p blobdb.StoreHoldsOpenSessionsParams) {
			call.ID(d, p.OrgID)
			call.Text(d, p.KindName)
			call.Text(d, p.Store)
		},
			func(ctx context.Context, q *blobdb.Queries, p blobdb.StoreHoldsOpenSessionsParams) (bool, error) {
				return q.StoreHoldsOpenSessions(ctx, p)
			}),
		oneCall("TryLockSetup", func(v call.Values) string { return v.OrgID().String() }, func(d *[]string, p string) { call.Text(d, p) },
			func(ctx context.Context, q *blobdb.Queries, p string) (bool, error) { return q.TryLockSetup(ctx, p) }),
	}
}
