package blob_test

import (
	"context"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/call"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

const (
	planRows  = 3000 // per busy Organization, per table: more than an Organization has of anything that is read in a page
	quotaOrgs = 3000 // Organizations' worth of quota, placement and totals rows: the tables a cell has, not the few pages of the test's own Organizations
	noiseOrgs = 40   // other Organizations with a few rows each, so the table has the spread of Organizations a cell has
	queryDir  = "kernel/blob/internal/blobdb"
	planBatch = 100
)

func lit(id uuid.UUID) string { return "'" + id.String() + "'::uuid" }

// seedForPlans writes planRows rows of each table that a statement of the part reads by index, for both Organizations, through the
// part's own statements.
func seedForPlans(t *testing.T, w *testWorld) (object, session, growing uuid.UUID) {
	t.Helper()
	now := w.Clock.Now()
	kinds := []string{blob.KindSource, blob.KindArtifact, blob.KindLog}
	scopes := []tenancy.Scope{w.A, w.B}
	for i := range noiseOrgs {
		scopes = append(scopes, w.NewOrg(fmt.Sprintf("noise-%d", i)))
	}
	for _, scope := range scopes {
		rows := planRows
		if scope != w.A && scope != w.B {
			rows = 50
		}
		org := scope.Organization().ID()
		err := tenancy.InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			q := blobdb.New(tx)
			var first, second uuid.UUID
			for i := range rows {
				id, err := seedRow(ctx, q, org, i, kinds, now)
				if err != nil {
					return err
				}
				switch i {
				case 0:
					first = id
				case 1:
					second = id
				}
			}
			if scope == w.A {
				object, session = first, second
			}
			if err := seedQuota(ctx, q, org, now); err != nil {
				return err
			}
			big, err := seedGrowing(ctx, q, org, rows, now)
			if scope == w.A {
				growing = big
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	fillPerOrganizationTables(t, w.AppURL)
	for _, table := range []string{"blob_objects", "blob_refs", "blob_candidates", "blob_quota_changes", "blob_holds", "blob_sessions", "blob_parts", "blob_growing", "blob_growing_parts",
		"blob_quota_slices", "blob_quota_totals", "blob_placements"} {
		testlib.Analyze(t, w.AppURL, "kernel."+table)
	}
	return object, session, growing
}

// fillPerOrganizationTables gives the tables that hold a few rows for each Organization (the slices and totals of its quota, its
// placements) the rows of quotaOrgs other Organizations, written as the owner, so they are planned at the size a cell has them. A
// table of three pages is read in full by the planner's own choice once it is analyzed, and read by index while it is not: the
// plan of the test then depended on whether autovacuum had analyzed the table by the time it was planned.
func fillPerOrganizationTables(t *testing.T, appURL string) {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), testlib.OwnerURL(t, appURL))
	if err != nil {
		t.Fatalf("connect as the owner: %v", err)
	}
	defer pool.Close()
	// The wall holds the owner to one Organization at a time, so each Organization's rows are written with its id set, in one transaction.
	fill := `DO $fill$
		DECLARE org uuid;
		BEGIN
			FOR n IN 1..$1 LOOP
				org := gen_random_uuid();
				PERFORM set_config('launchway.org', org::text, true);
				INSERT INTO kernel.blob_quota_slices (org_id, id, slice, free_bytes, free_objects)
					SELECT org, gen_random_uuid(), s, 1 << 30, 1 << 20 FROM generate_series(0, $2) s;
				INSERT INTO kernel.blob_quota_totals (org_id, id, used_bytes, used_objects, held_bytes, held_objects) VALUES (org, gen_random_uuid(), 0, 0, 0, 0);
				INSERT INTO kernel.blob_placements (org_id, id, kind_name, store, allowed_stores, allowed_regions, retention_days, seal_mode, generation)
					VALUES (org, gen_random_uuid(), 'plan', 'fs', ARRAY['fs'], ARRAY[]::text[], 0, 'hosted', 1);
			END LOOP;
		END $fill$`
	fill = strings.NewReplacer("$1", strconv.Itoa(quotaOrgs), "$2", strconv.Itoa(blob.SliceCount-1)).Replace(fill)
	if _, err := pool.Exec(t.Context(), fill); err != nil {
		t.Fatalf("fill the per-Organization tables: %v", err)
	}
}

// growingSegments is how many segments the long-growing object of the plan data has: a day at a flush of a minute.
const growingSegments = 1440

// seedGrowing writes rows growing objects, a fifth in each state, each with one segment, and one object that has grown for a long
// time, whose id it returns: a read of its segments must not read the segments of other objects, nor the ones before the place.
func seedGrowing(ctx context.Context, q *blobdb.Queries, org uuid.UUID, rows int, now time.Time) (uuid.UUID, error) {
	big := uuid.New()
	if err := insertGrowing(ctx, q, org, big, now, growingSegments); err != nil {
		return uuid.Nil, err
	}
	for i := range rows {
		id := uuid.New()
		at := now.Add(time.Duration(i) * time.Second)
		if err := insertGrowing(ctx, q, org, id, at, 1); err != nil {
			return uuid.Nil, err
		}
		var err error
		switch i % 5 {
		case 1:
			_, err = q.CommitGrowing(ctx, blobdb.CommitGrowingParams{Now: &at, ContentCheck: "none", OrgID: org, ID: id, Token: 1, PlainSize: 10})
		case 2:
			if _, err = q.CommitGrowing(ctx, blobdb.CommitGrowingParams{Now: &at, ContentCheck: "none", OrgID: org, ID: id, Token: 1, PlainSize: 10}); err == nil {
				_, err = q.MarkComposed(ctx, blobdb.MarkComposedParams{Now: &at, OrgID: org, ID: id})
			}
		case 3:
			_, err = q.AbandonGrowing(ctx, blobdb.AbandonGrowingParams{OrgID: org, ID: id, Token: call.Ptr(int64(1)), IdleBefore: at})
		case 4:
			if _, err = q.CommitGrowing(ctx, blobdb.CommitGrowingParams{Now: &at, ContentCheck: "none", OrgID: org, ID: id, Token: 1, PlainSize: 10}); err == nil {
				_, err = q.QuarantineGrowing(ctx, blobdb.QuarantineGrowingParams{Now: &at, OrgID: org, ID: id})
			}
		}
		if err != nil {
			return uuid.Nil, err
		}
	}
	return big, nil
}

// insertGrowing starts a growing object and appends n segments of ten bytes to it, through the part's own statements.
func insertGrowing(ctx context.Context, q *blobdb.Queries, org, id uuid.UUID, now time.Time, n int) error {
	if err := q.InsertGrowing(ctx, blobdb.InsertGrowingParams{OrgID: org, ID: id, KindName: "plan", Store: FSStore, SealMode: "hosted", KeyVersion: call.Ptr(int32(1)),
		PlacementGeneration: 1, HolderName: "r", HolderID: id, LeaseUntil: now.Add(time.Hour), ReservedBytes: 1 << 30, Slices: []int16{0}, SliceBytes: []int64{1 << 30},
		SliceObjects: []int64{1}, Now: now}); err != nil {
		return err
	}
	for k := range n {
		added, err := q.AppendSegment(ctx, blobdb.AppendSegmentParams{ID: uuid.New(), PlainOffset: int64(k) * 10, PlainBytes: 10, StoredBytes: 74, Checksum: make([]byte, 32),
			ContentDigestSealed: crypttest.Envelope(), Now: now, LeaseUntil: now.Add(time.Hour), OrgID: org, ObjectID: id, Token: 1, MaxSegments: 100_000, MaxSize: 1 << 40})
		if err == nil && added != 1 {
			err = fmt.Errorf("the segment at %d of a growing object of the plan data was not added", k*10)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// seedRow writes the rows of one object of the plan data: the object, its session and part, a reference, a candidate and a change.
func seedRow(ctx context.Context, q *blobdb.Queries, org uuid.UUID, i int, kinds []string, now time.Time) (uuid.UUID, error) {
	id := uuid.New()
	kind := kinds[i%len(kinds)]
	expires := now.Add(time.Duration(i) * time.Second)
	p := blobdb.InsertObjectParams{OrgID: org, ID: id, KindName: kind, Store: FSStore, StoreKey: fmt.Sprintf("%s/%s/%s", org, kind, id),
		Size: 100, PlainSize: 80, Checksum: make([]byte, 32), ChecksumAlg: blob.AlgSHA256, PartSize: blob.DefaultPartSize, PartCount: 1, SealMode: blob.SealHosted,
		KeyVersion: call.Ptr(int32(1)), ContentCheck: "none", Now: &now, ExpiresAt: &expires}
	if i%2 == 0 {
		// Half the objects can be found by their content, in one of a few scopes.
		bidx := make([]byte, 33)
		if i > 0 { // the first is all zeros, which the plan's lookup names
			copy(bidx[1:], strconv.Itoa(i))
		}
		p.ContentCheck, p.ContentDigestSealed, p.ContentDigestBidx = "verified", crypttest.Envelope(), bidx
		p.ContentScope = call.Ptr(uuid.NewSHA1(org, []byte(strconv.Itoa(i%7))))
	}
	if err := q.InsertObject(ctx, p); err != nil {
		return uuid.Nil, err
	}
	if err := seedMore(ctx, q, org, id, i, kind, now); err != nil {
		return uuid.Nil, err
	}
	if err := q.InsertRef(ctx, blobdb.InsertRefParams{OrgID: org, ID: uuid.New(), ObjectID: id, HolderName: "r", HolderID: id, Now: now}); err != nil {
		return uuid.Nil, err
	}
	if err := q.InsertCandidate(ctx, blobdb.InsertCandidateParams{OrgID: org, ID: uuid.New(), ObjectID: id, DueAt: now.Add(time.Duration(i) * time.Second), Now: now}); err != nil {
		return uuid.Nil, err
	}
	if err := q.InsertChange(ctx, blobdb.InsertChangeParams{OrgID: org, ID: uuid.New(), Slice: int16(i % blob.SliceCount), DUsedBytes: 1, Now: now}); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// seedMore gives each object a session (with a part), and some of them a hold or a tombstone, so the statements over holds, sessions
// and parts are planned over tables of the size they have in use.
func seedMore(ctx context.Context, q *blobdb.Queries, org, id uuid.UUID, i int, kind string, now time.Time) error {
	if err := q.InsertSession(ctx, blobdb.InsertSessionParams{OrgID: org, ID: id, KindName: kind, Store: FSStore, StoreKey: fmt.Sprintf("%s/s/%s", org, id), IsMultipart: true,
		Size: 100, PlainSize: 100, PartSize: 100, PartCount: 1, SealMode: "none", ContentCheck: "none", HolderName: "r", HolderID: id, Slices: []int16{0},
		SliceBytes: []int64{1}, SliceObjects: []int64{1}, Now: now, ExpiresAt: now.Add(time.Duration(i) * time.Second)}); err != nil {
		return err
	}
	if _, err := q.ClaimPart(ctx, blobdb.ClaimPartParams{OrgID: org, ID: uuid.New(), SessionID: id, PartNumber: 1, Size: 100, Checksum: make([]byte, 32), Etag: "e", Now: now}); err != nil {
		return err
	}
	if i%3 == 1 {
		if err := q.InsertHold(ctx, blobdb.InsertHoldParams{OrgID: org, ID: uuid.New(), ObjectID: id, HolderName: "legal.case", HolderID: id, HolderKind: "customer", Now: now}); err != nil {
			return err
		}
	}
	if i%10 == 5 {
		at := now.Add(-time.Hour)
		_, err := q.TombstoneObject(ctx, blobdb.TombstoneObjectParams{OrgID: org, ID: id, Now: &at, RemoveAt: &at})
		return err
	}
	return nil
}

// seedQuota gives the Organization its slices and totals.
func seedQuota(ctx context.Context, q *blobdb.Queries, org uuid.UUID, now time.Time) error {
	for i := range blob.SliceCount {
		if err := q.InsertSlice(ctx, blobdb.InsertSliceParams{OrgID: org, ID: uuid.New(), Slice: int16(i), FreeBytes: 1 << 30, FreeObjects: 1 << 20}); err != nil {
			return err
		}
	}
	if _, err := q.InsertTotals(ctx, blobdb.InsertTotalsParams{OrgID: org, ID: uuid.New()}); err != nil {
		return err
	}
	return q.InsertPlacement(ctx, blobdb.InsertPlacementParams{OrgID: org, ID: uuid.New(), KindName: "plan", Store: FSStore, AllowedStores: []string{FSStore}, AllowedRegions: []string{}, SealMode: "hosted", Now: now})
}

func tstz(at time.Time) string {
	return "'" + at.UTC().Format("2006-01-02 15:04:05") + "'::timestamptz"
}

// envelope is a sealed value of the right shape, for a statement whose column checks one.
func envelope() string { return `'\x` + hex.EncodeToString(crypttest.Envelope().Bytes()) + `'::bytea` }

const zeros = `'\x0000000000000000000000000000000000000000000000000000000000000000'::bytea`

// planCase is one statement and the arguments to plan it with, in the order of its placeholders.
type planCase struct {
	name    string
	query   string
	args    []string
	returns int64 // at least this many rows come back or are changed
	maxJunk int64
}

// planCases are every statement of the part that reads or changes rows of a table that grows with an Organization's use. The
// statements that only insert a row have no plan to prove.
func planCases(org, object, session, growing uuid.UUID, now time.Time) []planCase {
	return append(objectPlanCases(org, object, session, now), growPlanCases(org, session, growing, now)...)
}

// objectPlanCases are the statements over objects, sessions, quotas and holds.
func objectPlanCases(org, object, session uuid.UUID, now time.Time) []planCase {
	o, ob, se := lit(org), lit(object), lit(session)
	late := tstz(now.Add(24 * time.Hour))
	at := tstz(now)
	return []planCase{
		{"getObject", "getObject", []string{o, ob}, 1, 0},
		{"listObjects", "listObjects", []string{o, "'source'", lit(uuid.Nil), "50"}, 50, 60},
		{"storeHoldsLiveObjects", "storeHoldsLiveObjects", []string{o, "'source'", "'fs'"}, 1, 5},
		{"storeHoldsNoObjects", "storeHoldsLiveObjects", []string{o, "'source'", "'elsewhere'"}, 1, 5},
		{"storeHoldsOpenSessions", "storeHoldsOpenSessions", []string{o, "'source'", "'fs'"}, 1, 5},
		{"takeCandidates", "takeCandidates", []string{o, late, fmt.Sprint(planBatch)}, planBatch, 500},
		{"takeChanges", "takeChanges", []string{o, fmt.Sprint(planBatch)}, planBatch, 500},
		{"getSession", "getSession", []string{o, se}, 1, 0},
		{"listParts", "listParts", []string{o, se}, 1, 0},
		{"getPart", "getPart", []string{o, se, "1"}, 1, 0},
		{"hasRef", "hasRef", []string{o, ob}, 1, 0},
		{"hasCacheDependents", "hasCacheDependents", []string{o, ob}, 1, 5},
		{"countActiveHolds", "countActiveHolds", []string{o, ob}, 1, 5},
		{"anyActiveHold", "anyActiveHold", []string{o}, 1, 5},
		{"existingIDs", "existingIDs", []string{o, "ARRAY[" + ob + "," + se + "]"}, 1, 5},
		{"nextSessions", "nextSessions", []string{o, late, fmt.Sprint(planBatch)}, planBatch, 500},
		{"nextObjects", "nextObjects", []string{o, fmt.Sprint(planBatch)}, planBatch, 500},
		{"nextTombstones", "nextTombstones", []string{o, late, fmt.Sprint(planBatch)}, planBatch, 500},
		{"lockObject", "lockObject", []string{o, ob}, 1, 0},
		{"lockObjectShared", "lockObjectShared", []string{o, ob}, 1, 0},
		{"quotaIsSet", "quotaIsSet", []string{o}, 1, 20},
		{"quotaState", "quotaState", []string{o}, 1, 20},
		{"pendingChanges", "pendingChanges", []string{o}, 1, 1500},
		{"reserveOneSlice", "reserveOneSlice", []string{"10", "1", o, "3"}, 1, 20},
		{"reserveQuota", "reserveQuota", []string{o, "1", "10"}, 1, 20},
		{"addToSlice", "addToSlice", []string{"1", "1", o}, 0, 20},
		{"addToSliceNumbered", "addToSliceNumbered", []string{"1", "1", o, "2"}, 0, 20},
		{"debitSlices", "debitSlices", []string{o, "1", "1"}, 0, 20},
		{"applyTotals", "applyTotals", []string{"1", "1", "1", "1", o}, 0, 20},
		{"getPlacement", "getPlacement", []string{o, "'source'"}, 1, 20},
		{"listPlacements", "listPlacements", []string{o}, 1, 20},
		{"tombstoneObject", "tombstoneObject", []string{at, at, o, ob}, 1, 0},
		{"claimSession", "claimSession", []string{"'aborted'", o, se, at}, 0, 0},
		{"commitSession", "commitSession", []string{at, o, se}, 0, 0},
		{"finishSession", "finishSession", []string{at, o, se}, 0, 0},
		{"setUploadHandle", "setUploadHandle", []string{"'t'", o, se}, 0, 0},
		{"setContentDigest", "setContentDigest", []string{zeros, o, se, "'asserted'"}, 0, 0},
		{"setPartETag", "setPartETag", []string{"'e'", o, se, "1", zeros}, 0, 0},
		{"markErasing", "markErasing", []string{"NULL", "1000", o}, 0, 5},
		{"deleteRef", "deleteRef", []string{o, ob, "'r'", ob}, 0, 0},
		{"deleteRefsOfObject", "deleteRefsOfObject", []string{o, ob}, 0, 0},
		{"deleteHoldsOfObject", "deleteHoldsOfObject", []string{o, ob}, 0, 5},
		{"releaseHold", "releaseHold", []string{at, o, ob, "'legal.case'", ob, "'customer'"}, 0, 5},
		{"erasureDue", "erasureDue", []string{"1000", "NULL", o}, 1, 5},
		{"isSuspended", "isSuspended", []string{o}, 0, 5},
		{"nextAsserted", "nextAsserted", []string{o, fmt.Sprint(planBatch)}, 0, 500},
		{"nextExpired", "nextExpired", []string{o, late, fmt.Sprint(planBatch)}, planBatch, 500},
		{"findByContent", "findByContent", []string{o, lit(uuid.NewSHA1(org, []byte("0"))), "ARRAY['\\x" + strings.Repeat("00", 33) + "'::bytea]"}, 1, 5},
		{"verifyObject", "verifyObject", []string{o, ob}, 0, 0},
		{"quarantineObject", "quarantineObject", []string{at, o, ob}, 0, 0},
		{"restoreObject", "restoreObject", []string{o, ob, at}, 0, 0},
		{"setExpiry", "setExpiry", []string{at, o, ob}, 0, 0},
		{"touchTotalsForSync", "touchTotalsForSync", []string{at, o}, 0, 5},
		{"touchObjects", "touchObjects", []string{at, late, o, "ARRAY[" + ob + "]", "'cache'"}, 0, 5},
		{"deleteSession", "deleteSession", []string{o, se}, 0, 0},
		{"deleteSessionParts", "deleteSessionParts", []string{o, se}, 0, 0},
		{"deleteObject", "deleteObject", []string{o, ob}, 0, 0},
		{"eraseSession", "eraseSession", []string{o, se}, 0, 0},
		{"eraseObject", "eraseObject", []string{o, ob}, 0, 0},
		{"claimRemoval", "claimRemoval", []string{o, ob, at}, 0, 0},
	}
}

// growPlanCases are the statements over growing objects and their segments.
func growPlanCases(org, session, growing uuid.UUID, now time.Time) []planCase {
	o, se, gr := lit(org), lit(session), lit(growing)
	late := tstz(now.Add(24 * time.Hour))
	at := tstz(now)
	return []planCase{
		{"existingIDsOfSegments", "existingIDs", []string{o, "ARRAY[" + gr + "]"}, 0, 5},
		{"getGrowing", "getGrowing", []string{o, gr}, 1, 0},
		{"getSegmentAt", "getSegmentAt", []string{o, gr, "7000"}, 1, 0},
		{"segmentsFrom", "segmentsFrom", []string{o, gr, "7005", "8000", "200"}, 100, 5},
		{"segmentsFromTheStart", "segmentsFrom", []string{o, gr, "0", "1000000", "200"}, 200, 5},
		{"nextIdleGrowing", "nextIdleGrowing", []string{o, late, fmt.Sprint(planBatch)}, planBatch, 500},
		{"nextCommittedGrowing", "nextCommittedGrowing", []string{o, late, fmt.Sprint(planBatch)}, planBatch, 500},
		{"nextEndedGrowing", "nextEndedGrowing", []string{o, late, fmt.Sprint(planBatch)}, planBatch, 500},
		{"nextGrowing", "nextGrowing", []string{o, fmt.Sprint(planBatch)}, planBatch, 500},
		{"nextQuarantinedGrowing", "nextQuarantinedGrowing", []string{o, fmt.Sprint(planBatch)}, planBatch, 500},
		{"quarantineGrowing", "quarantineGrowing", []string{at, o, gr}, 0, 0},
		{"appendSegment", "appendSegment", []string{"gen_random_uuid()", "14400", "10", "74", zeros, envelope(), at, late, o, gr, "1", "100000", "1099511627776"}, 0, 5},
		{"abandonGrowing", "abandonGrowing", []string{o, gr, "99", at}, 0, 0},
		{"commitGrowing", "commitGrowing", []string{at, zeros, "'none'", o, gr, "99", "1"}, 0, 0},
		{"deleteGrowing", "deleteGrowing", []string{o, lit(uuid.Nil)}, 0, 0},
		{"deleteSegments", "deleteSegments", []string{o, "ARRAY[" + lit(uuid.Nil) + "]"}, 0, 5},
		{"eraseGrowing", "eraseGrowing", []string{o, lit(uuid.Nil)}, 0, 0},
		{"extendReservation", "extendReservation", []string{"1", "ARRAY[0]::int2[]", "ARRAY[1]::int8[]", "ARRAY[0]::int8[]", o, gr, "99"}, 0, 0},
		{"markComposed", "markComposed", []string{at, o, gr}, 0, 0},
		{"renewLease", "renewLease", []string{late, o, gr, "99"}, 0, 0},
		{"setGrowingGeneration", "setGrowingGeneration", []string{"2", o, gr, "99"}, 0, 0},
		{"setSessionDigest", "setSessionDigest", []string{envelope(), "'verified'", o, se}, 0, 0},
		{"takeLease", "takeLease", []string{late, o, gr, at}, 0, 0},
	}
}

// Every statement that runs in a request, or in a batch of a job, over a table that grows with an Organization's use is served by an
// index: no table is read from beginning to end, and what a scan reads and throws away is small next to what it returns.
func TestStatementsOverTablesThatGrowAreServedByIndexes(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	w.PlaceAll(w.A, FSStore)
	object, session, growing := seedForPlans(t, w)
	org := w.A.Organization().ID()
	for _, c := range planCases(org, object, session, growing, w.Clock.Now()) {
		p := testlib.ExplainGenericBound(t, w.AppURL, org.String(), queryDir, c.query, c.args...)
		if len(p.SeqScans) != 0 {
			t.Errorf("%s reads %v from beginning to end", c.name, p.SeqScans)
		}
		if len(p.Indexes) == 0 {
			t.Errorf("%s reads no index", c.name)
		}
		if p.Returned < c.returns || p.Discarded > c.maxJunk+max(p.Returned, 1)*4 {
			t.Errorf("%s returned %d rows and threw %d away (indexes %v)", c.name, p.Returned, p.Discarded, p.Indexes)
		}
	}
}

// Every statement of the package has a plan case or is one that only inserts: a statement added without either is found here.
func TestEveryStatementIsPlannedOrInsertsOnly(t *testing.T) {
	planned := map[string]bool{}
	for _, c := range planCases(uuid.Nil, uuid.Nil, uuid.Nil, uuid.Nil, startTime()) {
		planned[c.query] = true
	}
	inserts := map[string]bool{"insertPlacement": true, "insertSession": true, "insertObject": true, "insertRef": true, "insertCandidate": true, "insertHold": true,
		"insertSlice": true, "insertTotals": true, "insertChange": true, "claimPart": true, "updatePlacement": true, "tryLockSetup": true, "insertGrowing": true}
	for _, name := range blobCalls().Names {
		lower := strings.ToLower(name[:1]) + name[1:]
		if !planned[lower] && !inserts[lower] {
			t.Errorf("the statement %s has no plan case", name)
		}
	}
}
