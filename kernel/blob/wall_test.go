package blob_test

import (
	"bytes"
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// parents remembers, for each Organization, the object and the session its seed wrote, so a query that needs a parent can name one.
type parents struct {
	m sync.Map
}

type parentIDs struct {
	object, session uuid.UUID
	key             string
}

func TestTheWallSuitePassesTheBlobTables(t *testing.T) {
	known := &parents{}
	wall.Run(t, wall.Module[blobdb.Queries]{
		Name: "kernel",
		Tables: []string{"blob_placements", "blob_objects", "blob_refs", "blob_candidates", "blob_holds", "blob_sessions", "blob_parts",
			"blob_quota_slices", "blob_quota_totals", "blob_quota_changes"},
		New:   func(tx tenancy.Tx) *blobdb.Queries { return blobdb.New(tx) },
		Calls: blobCalls(),
		Seed: func(ctx context.Context, q *blobdb.Queries, org uuid.UUID, tag string) error {
			return seedBlob(ctx, q, known, org, tag)
		},
		Tune: func(name string, params any) { tuneBlob(known, name, params) },
	})
}

// seedBlob writes a few rows of every table for one Organization, through the part's own queries.
func seedBlob(ctx context.Context, q *blobdb.Queries, known *parents, org uuid.UUID, tag string) error {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	obj, sess, holder := uuid.New(), uuid.New(), uuid.New()
	digest := bytes.Repeat([]byte{7}, 32)
	known.m.LoadOrStore(org, parentIDs{object: obj, session: sess, key: tag + "/s"})
	steps := []func() error{
		func() error {
			return q.InsertPlacement(ctx, blobdb.InsertPlacementParams{OrgID: org, ID: uuid.New(), KindName: tag, Store: tag, AllowedStores: []string{tag}, AllowedRegions: []string{}, SealMode: "hosted", Now: at})
		},
		func() error {
			return q.InsertObject(ctx, blobdb.InsertObjectParams{OrgID: org, ID: obj, KindName: "source", Store: tag, StoreKey: tag + "/k", Size: 10, PlainSize: 5, Checksum: digest,
				ChecksumAlg: "sha256", PartSize: 1, PartCount: 1, SealMode: "none", ContentCheck: "verified", ContentDigestSealed: crypttest.Envelope(),
				ContentDigestBidx: bytes.Repeat([]byte{8}, 33), ContentScope: &holder, Now: &at})
		},
		func() error {
			return q.InsertRef(ctx, blobdb.InsertRefParams{OrgID: org, ID: uuid.New(), ObjectID: obj, HolderName: tag, HolderID: holder, Now: at})
		},
		func() error {
			return q.InsertCandidate(ctx, blobdb.InsertCandidateParams{OrgID: org, ID: uuid.New(), ObjectID: obj, DueAt: at, Now: at})
		},
		func() error {
			return q.InsertHold(ctx, blobdb.InsertHoldParams{OrgID: org, ID: uuid.New(), ObjectID: obj, HolderName: tag, HolderID: holder, HolderKind: "customer", Now: at})
		},
		func() error {
			return q.InsertSession(ctx, blobdb.InsertSessionParams{OrgID: org, ID: sess, KindName: "source", Store: tag, StoreKey: tag + "/s", SealMode: "none", ContentCheck: "none", Size: 10, PlainSize: 10,
				PartSize: 10, PartCount: 1, HolderName: tag, HolderID: holder, Slices: []int16{0}, SliceBytes: []int64{10}, SliceObjects: []int64{1}, Now: at, ExpiresAt: at.Add(time.Hour)})
		},
		func() error {
			_, err := q.ClaimPart(ctx, blobdb.ClaimPartParams{OrgID: org, ID: uuid.New(), SessionID: sess, PartNumber: 1, Size: 10, Checksum: digest, Etag: tag, Now: at, StoreKey: tag + "/s"})
			return err
		},
		func() error {
			return q.InsertSlice(ctx, blobdb.InsertSliceParams{OrgID: org, ID: uuid.New(), Slice: 0, FreeBytes: 100, FreeObjects: 10})
		},
		func() error {
			_, err := q.InsertTotals(ctx, blobdb.InsertTotalsParams{OrgID: org, ID: uuid.New()})
			return err
		},
		func() error {
			return q.InsertChange(ctx, blobdb.InsertChangeParams{OrgID: org, ID: uuid.New(), DFreeBytes: 1, Now: at})
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return nil
}

// tuneBlob gives the queries values their constraints accept.
func tuneBlob(known *parents, _ string, params any) {
	digest := bytes.Repeat([]byte{7}, 32)
	parent := func(org uuid.UUID) parentIDs {
		v, ok := known.m.Load(org)
		if !ok {
			return parentIDs{}
		}
		ids, ok := v.(parentIDs)
		if !ok {
			return parentIDs{}
		}
		return ids
	}
	switch p := params.(type) {
	case *blobdb.InsertPlacementParams:
		p.KindName, p.SealMode, p.AllowedStores, p.AllowedRegions = "cache", "hosted", []string{"x"}, []string{}
	case *blobdb.InsertPlacementIfNoneParams:
		p.KindName, p.SealMode, p.AllowedStores, p.AllowedRegions = "cache", "hosted", []string{"x"}, []string{}
	case *blobdb.UpdatePlacementParams:
		p.SealMode, p.AllowedStores, p.AllowedRegions = "hosted", []string{"x"}, []string{}
	case *blobdb.InsertObjectParams:
		p.KindName, p.ChecksumAlg, p.SealMode, p.Checksum, p.PartCount, p.PartSize, p.KeyVersion = "cache", "sha256", "none", digest, 1, 1, nil
		p.ContentDigestSealed, p.ContentDigestBidx, p.ContentCheck = crypttest.Envelope(), bytes.Repeat([]byte{8}, 33), "verified"
		p.IsCache, p.ContentScope = true, call.Ptr(uuid.New())
	case *blobdb.InsertSessionParams:
		p.KindName, p.SealMode, p.PartCount, p.PartSize, p.KeyVersion, p.HolderName = "cache", "none", 1, 1, nil, "holder"
		p.ContentDigestSealed, p.ContentCheck = crypttest.Envelope(), "asserted"
		p.Slices, p.SliceBytes, p.SliceObjects, p.ExpiresAt = []int16{0}, []int64{1}, []int64{1}, time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	case *blobdb.ClaimPartParams:
		p.PartNumber, p.Checksum, p.Etag, p.SessionID, p.StoreKey = 1, digest, "etag", parent(p.OrgID).session, parent(p.OrgID).key
	case *blobdb.InsertHoldParams:
		p.ObjectID, p.HolderKind, p.HolderName = parent(p.OrgID).object, "customer", "legal.case"
	case *blobdb.ReleaseHoldParams:
		p.HolderKind, p.HolderName = "customer", "legal.case"
	case *blobdb.InsertRefParams:
		p.HolderName, p.ObjectID = "holder", parent(p.OrgID).object
	default:
		tuneBlobSmall(p, digest)
	}
}

// tuneBlobSmall is the part of tuneBlob for the statements that only need a value or two.
func tuneBlobSmall(params any, digest []byte) {
	switch p := params.(type) {
	case *blobdb.SetContentDigestParams:
		p.ContentDigestSealed, p.Was = crypttest.Envelope(), "asserted"
	case *blobdb.SetPartETagParams:
		p.PartNumber, p.Checksum, p.Etag = 1, digest, "etag"
	case *blobdb.AddToSliceNumberedParams:
		p.Slice = 0
	case *blobdb.InsertSliceParams:
		p.Slice = 1
	case *blobdb.InsertChangeParams:
		p.Slice = 0
	}
}

// The call table is written by a tool in the places that have a package to put it in; here it is kept by hand, so a query added to
// the package and left out of the table would go unproved. This test reads the package and says so.
func TestTheCallTableNamesEveryQuery(t *testing.T) {
	files, err := os.ReadDir("internal/blobdb")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	var methods []string
	for _, entry := range files {
		if !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		f, perr := parser.ParseFile(fset, "internal/blobdb/"+entry.Name(), nil, 0)
		if perr != nil {
			t.Fatal(perr)
		}
		methods = append(methods, queryMethods(f)...)
	}
	slices.Sort(methods)
	var named []string
	for _, c := range blobCalls().Calls {
		named = append(named, c.Name)
	}
	slices.Sort(named)
	if len(methods) == 0 || !slices.Equal(methods, named) {
		t.Fatalf("the package has the queries %v, the table names %v", methods, named)
	}
}

// queryMethods are the methods of Queries in a file, except the ones sqlc adds to every package.
func queryMethods(f *ast.File) []string {
	var out []string
	for _, d := range f.Decls {
		fn, ok := d.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || len(fn.Recv.List) != 1 {
			continue
		}
		star, ok := fn.Recv.List[0].Type.(*ast.StarExpr)
		if !ok {
			continue
		}
		if id, ok := star.X.(*ast.Ident); ok && id.Name == "Queries" && fn.Name.Name != "WithTx" {
			out = append(out, fn.Name.Name)
		}
	}
	return out
}
