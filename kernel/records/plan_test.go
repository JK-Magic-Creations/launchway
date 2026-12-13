package records_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// skewed is a trail of thirteen months in which one kind, one actor and one thing make up most entries, a few others share the
// rest, and one rare kind, actor and thing appear once, in the oldest month: the worst case for a read that walks the key.
type skewed struct {
	w                        *world
	org                      uuid.UUID
	ids                      []uuid.UUID
	entries                  []ledgerfix.Entry
	rareActor, commonActor   uuid.UUID
	rareTarget, commonTarget uuid.UUID
	from, until              time.Time
}

const (
	skewMonths   = 13
	skewPerMonth = 1500
	rareKind     = "api.rare"
	commonKind   = "api.call"
)

// newSkewed writes the trail and leaves it without statistics: autovacuum is held off, and a test analyzes when it wants them.
func newSkewed(t *testing.T) skewed {
	t.Helper()
	w := newWorld(t)
	s := skewed{w: w, org: w.a.Organization().ID(), rareActor: uuid.New(), commonActor: uuid.New(), rareTarget: uuid.New(), commonTarget: uuid.New()}
	others := make([]uuid.UUID, 7)
	for i := range others {
		others[i] = uuid.New()
	}
	first := month(2027, 2)
	var all []ledgerfix.Entry
	for m := range skewMonths {
		for i := range uint32(skewPerMonth) {
			e := ledgerfix.Entry{N: i, TxnAt: first.AddDate(0, m, 0).Add(time.Duration(i) * time.Minute), Kind: commonKind, Actor: s.commonActor, Target: s.commonTarget}
			if i%10 != 0 { // nine in ten are the common ones; the tenth is one of seven others
				all = append(all, e)
				continue
			}
			o := int(i/10) % len(others)
			e.Kind, e.Actor, e.Target = fmt.Sprintf("api.other_%d", o), others[o], others[o]
			if m == 0 && i == 10 {
				e.Kind, e.Actor, e.Target = rareKind, s.rareActor, s.rareTarget
			}
			all = append(all, e)
		}
	}
	testlib.HoldAnalyze(t, w.url, "kernel.record_entries")
	s.entries = all
	s.ids = ledgerfix.Write(t, w.url, s.org, all)
	var err error
	if s.from, s.until, err = records.Window(time.Date(2028, 2, 10, 12, 0, 0, 0, time.UTC), time.Time{}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	return s
}

func lit(s string) string       { return "'" + s + "'" }
func ts(at time.Time) string    { return lit(at.Format(time.RFC3339Nano)) + "::timestamptz" }
func uid(id uuid.UUID) string   { return lit(id.String()) + "::uuid" }
func (s skewed) orgLit() string { return uid(s.org) }
func recordsDir() string        { return "kernel/records/internal/recordsdb" }

// planByIndex is the statement a read runs before its stretch and its page (tenancy.PlanByIndex), so the probes plan as the read does.
func planByIndex(t *testing.T) string {
	return testlib.GeneratedQuery(t, "kernel/tenancy/internal/tenancydb", "planByIndex")
}
func pageArg() string { return fmt.Sprint(records.DefaultPageSize + 1) }

// maxRead is the most rows one statement of a page may read: a stretch of ScanSize entries of the index, and one more row of each
// month the statement looks in, which a scan of a month reads before it knows the stretch has ended.
func maxRead(months int) int64 { return int64(records.ScanSize + months) }

// filter is one way to search: the column its index starts with, the queries of its stretch and its page, and its value as a literal.
type filter struct {
	name, edge, page string
	value            string
	has              func(e ledgerfix.Entry) bool
}

// filters are the searches, each with a rare value, one no entry has, and the common one.
func (s skewed) filters() []filter {
	var out []filter
	for _, v := range []struct {
		name          string
		kind          string
		actor, target uuid.UUID
	}{{"rare", rareKind, s.rareActor, s.rareTarget}, {"absent", "api.absent", uuid.New(), uuid.New()}, {"common", commonKind, s.commonActor, s.commonTarget}} {
		out = append(out,
			filter{"kind " + v.name, "scanEdgeOfKind", "listEntriesOfKind", lit(v.kind), func(e ledgerfix.Entry) bool { return e.Kind == v.kind }},
			filter{"actor " + v.name, "scanEdgeOfActor", "listEntriesOfActor", uid(v.actor), func(e ledgerfix.Entry) bool { return e.Actor == v.actor }},
			filter{"target " + v.name, "scanEdgeOfTarget", "listEntriesOfTarget", uid(v.target), func(e ledgerfix.Entry) bool { return e.Target == v.target }})
	}
	return append(out,
		filter{name: "the whole trail", edge: "scanEdge", page: "listEntries", has: func(ledgerfix.Entry) bool { return true }},
		filter{name: "a request", edge: "scanEdge", page: "listEntriesOfRequest", value: lit("req-none"), has: func(ledgerfix.Entry) bool { return true }})
}

// edge is where the stretch of a filter below top and from low ends: the lowest of the newest ScanSize entries it holds.
func (s skewed) edge(f filter, low, top uuid.UUID) uuid.UUID {
	var in []uuid.UUID
	for i, e := range s.entries {
		if id := s.ids[i]; f.has(e) && compareIDs(id, low) >= 0 && compareIDs(id, top) < 0 {
			in = append(in, id)
		}
	}
	slices.SortFunc(in, compareIDs)
	if len(in) == 0 {
		return uuid.Nil
	}
	return in[max(len(in)-records.ScanSize, 0)]
}

// probe plans and runs the stretch and the page of one filter in one window, and checks what they read.
func (s skewed) probe(t *testing.T, mode testlib.PlanMode, f filter, from, until time.Time, months int) {
	t.Helper()
	low, top := records.IDBounds(from, until, uuid.Max)
	edgeArgs := []string{s.orgLit(), uid(top), uid(low), fmt.Sprint(records.ScanSize)}
	pageArgs := []string{s.orgLit(), uid(top), uid(s.edge(f, low, top)), ts(from), ts(until)}
	if f.value != "" && f.page != "listEntriesOfRequest" {
		edgeArgs = append([]string{s.orgLit(), f.value}, edgeArgs[1:]...)
		pageArgs = append([]string{s.orgLit(), f.value}, pageArgs[1:]...)
	}
	if f.page == "listEntriesOfRequest" {
		pageArgs = append(pageArgs, f.value)
	}
	pageArgs = append(pageArgs, pageArg())
	// The stretch sorts its own ids to find the lowest (at most ScanSize of them); the page sorts nothing larger than itself.
	for _, q := range []struct {
		name    string
		args    []string
		maxSort int64
	}{{f.edge, edgeArgs, records.ScanSize}, {f.page, pageArgs, records.DefaultPageSize + 1}} {
		plan := testlib.ExplainBound(t, s.w.url, s.org.String(), mode, planByIndex(t), recordsDir(), q.name, q.args...)
		if len(plan.SeqScans) != 0 || plan.Read > maxRead(months) || plan.Sorted > q.maxSort {
			t.Errorf("%s, %s plan, %s: read %d rows (at most %d), sorted %d, seq scans %v, indexes %v",
				f.name, mode, q.name, plan.Read, maxRead(months), plan.Sorted, plan.SeqScans, plan.Indexes)
		}
	}
}

// A page of a search reads a bounded stretch of its own index and no more, whatever the value of the filter, the window, the
// statistics and the plan: a rare kind, actor or thing, one no entry has and the most common; the whole trail and a request; over
// the thirteen months and over one hour; with no statistics and with fresh ones; planned for any value and for the values given.
// No plan reads a table from end to end or sorts more than a page.
func TestEveryPageReadsABoundedStretchWhateverTheFilterWindowStatisticsAndPlan(t *testing.T) {
	s := newSkewed(t)
	hour := month(2027, 7).Add(600 * time.Minute)
	for _, stats := range []string{"no statistics", "fresh statistics"} {
		if stats == "fresh statistics" {
			testlib.Analyze(t, s.w.url, "kernel.record_entries")
		}
		for _, mode := range []testlib.PlanMode{testlib.Generic, testlib.Custom} {
			for _, f := range s.filters() {
				t.Run(stats+"/"+string(mode)+"/"+f.name, func(t *testing.T) {
					s.probe(t, mode, f, s.from, s.until, skewMonths+1)
					s.probe(t, mode, f, hour, hour.Add(time.Hour), 2)
				})
			}
		}
	}
}

// Every read of the ledger names the Organization in the condition of every index it scans, as its own parameter: the wall is
// the second layer, not the only one. A read that left the Organization to the wall alone would show the wall's condition here
// and not the parameter.
func TestEveryReadOfTheLedgerNamesTheOrganizationInEveryIndexItScans(t *testing.T) {
	s := newSkewed(t)
	testlib.Analyze(t, s.w.url, "kernel.record_entries")
	june := month(2027, 6)
	inJune := s.ids[4*skewPerMonth+700]
	low, top := records.IDBounds(s.from, s.until, uuid.Max)
	win := []string{ts(s.from), ts(s.until)}
	scan := fmt.Sprint(records.ScanSize)
	cases := []struct {
		query string
		args  []string
	}{
		{"listEntriesOfRequest", append(append([]string{s.orgLit(), uid(top), uid(low)}, win...), lit("req-none"), pageArg())},
		{"scanEdge", []string{s.orgLit(), uid(top), uid(low), scan}},
		{"getEntry", []string{s.orgLit(), uid(inJune), ts(june), ts(june.AddDate(0, 1, 0))}},
		{"getPrivate", []string{s.orgLit(), uid(inJune), ts(june.Add(700 * time.Minute))}},
		{"listEntries", append(append([]string{s.orgLit(), uid(top), uid(low)}, win...), pageArg())},
	}
	for _, f := range []struct{ name, value string }{{"Kind", lit(commonKind)}, {"Actor", uid(s.commonActor)}, {"Target", uid(s.commonTarget)}} {
		cases = append(cases,
			struct {
				query string
				args  []string
			}{"scanEdgeOf" + f.name, []string{s.orgLit(), f.value, uid(top), uid(low), scan}},
			struct {
				query string
				args  []string
			}{"listEntriesOf" + f.name, append(append([]string{s.orgLit(), f.value, uid(top), uid(low)}, win...), pageArg())})
	}
	for _, c := range cases {
		plan := testlib.ExplainGenericBound(t, s.w.url, s.org.String(), recordsDir(), c.query, c.args...)
		if len(plan.IndexConds) == 0 {
			t.Errorf("%s scanned no index", c.query)
		}
		for i, cond := range plan.IndexConds {
			if !strings.Contains(cond, "org_id = $1") {
				t.Errorf("%s scans %s on %q, which does not name the Organization it was given", c.query, plan.Indexes[min(i, len(plan.Indexes)-1)], cond)
			}
		}
	}
}

// A read holds the planner of its transaction to the indexes before its stretch and its page (the statement the plan tests run
// before each probe), whatever its filter: after the read, the transaction still plans without whole-table scans or sorts.
func TestAReadHoldsThePlannerToTheIndexesForItsStretchAndItsPage(t *testing.T) {
	w := newWorld(t)
	for _, q := range []records.Query{{}, {Kind: "api.call"}, {Actor: uuid.New()}, {Target: uuid.New()}, {Request: uuid.NewString()}} {
		got := map[string]string{}
		err := tenancy.InOrg(t.Context(), w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
			if _, rerr := records.Read(ctx, tx, w.a, q); rerr != nil {
				return rerr
			}
			for _, name := range []string{"enable_seqscan", "enable_bitmapscan", "enable_sort"} {
				v, serr := fixturedb.New(tx).Setting(ctx, name)
				if serr != nil {
					return serr
				}
				got[name] = v
			}
			return nil
		})
		if err != nil || got["enable_seqscan"] != "off" || got["enable_bitmapscan"] != "off" || got["enable_sort"] != "off" {
			t.Errorf("after the read %+v the planner is %v: %v", q, got, err)
		}
	}
}
