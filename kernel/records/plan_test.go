package records_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
)

// skewed is a trail, among sixty small Organizations' trails, of thirteen searchable months in which one kind, one actor, one thing and one request make up most entries, a
// few others share the rest, and one rare kind, actor, thing and request appear once, in the oldest month; two older months hold
// entries too, which no read may touch (they are archived). A second Organization holds three entries.
type skewed struct {
	w                        *world
	big, tiny                uuid.UUID
	rareActor, commonActor   uuid.UUID
	rareTarget, commonTarget uuid.UUID
	now                      time.Time
}

const (
	skewMonths   = 13
	skewPerMonth = 1500
	// smallOrganizations write three entries a month each.
	smallOrganizations = 60
	rareKind           = "api.rare"
	commonKind         = "api.call"
	rareRequest        = "11111111-1111-4111-8111-111111111111"
	commonRequest      = "22222222-2222-4222-8222-222222222222"
)

// newSkewed writes the trail and leaves it without statistics: autovacuum is held off, and a test analyzes when it wants them.
func newSkewed(t *testing.T) skewed {
	t.Helper()
	w := newWorld(t)
	s := skewed{w: w, big: w.a.Organization().ID(), tiny: w.b.Organization().ID(), rareActor: uuid.New(), commonActor: uuid.New(),
		rareTarget: uuid.New(), commonTarget: uuid.New(), now: time.Date(2028, 2, 10, 12, 0, 0, 0, time.UTC)}
	others := make([]uuid.UUID, 7)
	for i := range others {
		others[i] = uuid.New()
	}
	first := month(2027, 2)
	var all []ledgerfix.Entry
	for m := -2; m < skewMonths; m++ { // two archived months, then the thirteen searchable ones
		for i := range uint32(skewPerMonth) {
			e := ledgerfix.Entry{N: i, TxnAt: first.AddDate(0, m, 0).Add(time.Duration(i) * time.Minute), Kind: commonKind, Actor: s.commonActor, Target: s.commonTarget, Request: commonRequest}
			if i%10 == 0 { // nine in ten are the common ones; the tenth is one of seven others
				o := int(i/10) % len(others)
				e.Kind, e.Actor, e.Target, e.Request = fmt.Sprintf("api.other_%d", o), others[o], others[o], others[o].String()
			}
			if m == 0 && i == 10 {
				e.Kind, e.Actor, e.Target, e.Request = rareKind, s.rareActor, s.rareTarget, rareRequest
			}
			all = append(all, e)
		}
	}
	testlib.HoldAnalyze(t, w.url, "kernel.record_entries")
	ledgerfix.Write(t, w.url, s.big, all)
	ledgerfix.Write(t, w.url, s.tiny, []ledgerfix.Entry{{N: 1, TxnAt: month(2027, 3)}, {N: 2, TxnAt: month(2027, 9)}, {N: 3, TxnAt: month(2028, 1)}})
	// Many small Organizations beside the large one, so a plan for any Organization takes each for a small one.
	for range smallOrganizations {
		var few []ledgerfix.Entry
		for m := range skewMonths {
			for i := range uint32(3) {
				few = append(few, ledgerfix.Entry{N: i, TxnAt: first.AddDate(0, m, 0).Add(time.Duration(i) * time.Hour)})
			}
		}
		ledgerfix.Write(t, w.url, uuid.New(), few)
	}
	return s
}

// hold is the statement every read of the trails runs first (data.HoldToIndexes), so the probes plan as the reads do.
func hold(t *testing.T) string { return testlib.GeneratedQuery(t, "kernel/data", "holdToIndexes") }

// intended is the index each statement is written for.
var intended = map[string]string{
	"listEntries": records.TimeIndex, "listEntriesOfKind": records.KindIndex, "listEntriesOfActor": records.ActorIndex,
	"listEntriesOfTarget": records.TargetIndex, "listEntriesOfRequest": records.RequestIndex,
}

func lit(s string) string     { return "'" + s + "'" }
func ts(at time.Time) string  { return lit(at.Format(time.RFC3339Nano)) + "::timestamptz" }
func uid(id uuid.UUID) string { return lit(id.String()) + "::uuid" }
func recordsDir() string      { return "kernel/records/internal/recordsdb" }

// filter is one way to search: the query the read runs for it, its value as a literal (none for the whole trail), and whether the
// value is common (a page fills in the first month).
type filter struct {
	name, query, value string
	common             bool
}

func (s skewed) filters() []filter {
	out := []filter{{name: "the whole trail", query: "listEntries", common: true}}
	for _, v := range []struct {
		name          string
		kind, request string
		actor, target uuid.UUID
		common        bool
	}{
		{"rare", rareKind, rareRequest, s.rareActor, s.rareTarget, false},
		{"absent", "api.absent", uuid.NewString(), uuid.New(), uuid.New(), false},
		{"common", commonKind, commonRequest, s.commonActor, s.commonTarget, true},
	} {
		out = append(out,
			filter{"kind " + v.name, "listEntriesOfKind", lit(v.kind), v.common},
			filter{"actor " + v.name, "listEntriesOfActor", uid(v.actor), v.common},
			filter{"target " + v.name, "listEntriesOfTarget", uid(v.target), v.common},
			filter{"request " + v.name, "listEntriesOfRequest", lit(v.request), v.common})
	}
	return out
}

// maxBuffers is the most shared buffers one month's statement may use: the descent of the index (at most four levels at the
// ledger's sizes), the leaf pages its rows are on, and one page of the table for each row, for need rows.
func maxBuffers(need int) int64 { return int64(4 + 2*need) }

// readProblem says how a month's statement read more than its page allows, or "": it walks the index it is written for in the
// month's partition, reads the rows it returns, at most need, with nothing thrown away or sorted, within maxBuffers, and is not
// compiled.
func readProblem(plan testlib.Plan, query, part string, need int) string {
	want := data.PartitionIndexName(part, intended[query])
	switch {
	case len(plan.Indexes) != 1 || plan.Indexes[0] != want || len(plan.SeqScans) != 0:
		return fmt.Sprintf("read by %v and seq scans %v, not by %s", plan.Indexes, plan.SeqScans, want)
	case plan.Read > int64(need) || plan.Read != plan.Returned:
		return fmt.Sprintf("read %d rows to return %d (a page needs %d)", plan.Read, plan.Returned, need)
	case plan.Discarded != 0 || plan.Sorted != 0:
		return fmt.Sprintf("discarded %d, sorted %d", plan.Discarded, plan.Sorted)
	case plan.Buffers > maxBuffers(need):
		return fmt.Sprintf("%d buffers for %d rows", plan.Buffers, need)
	case plan.JIT:
		return "compiled before it ran"
	}
	return ""
}

// walk runs the statements of one read the way Read does, each with EXPLAIN, and checks each: it reads within its page
// (readProblem) and touches the partition of its month and no other. It returns how many statements the read ran.
func (s skewed) walk(t *testing.T, mode testlib.PlanMode, org uuid.UUID, f filter, from, until time.Time) int {
	t.Helper()
	got, ran := 0, 0
	limit := records.DefaultPageSize
	for _, m := range records.Months(from, until, nil) {
		need := limit + 1 - got
		args := []string{uid(org)}
		if f.value != "" {
			args = append(args, f.value)
		}
		args = append(args, ts(m.From), ts(m.Until), ts(m.Cursor.At), uid(m.Cursor.ID), fmt.Sprint(need))
		plan := testlib.ExplainBound(t, s.w.url, org.String(), mode, hold(t), recordsDir(), f.query, args...)
		ran++
		part := fmt.Sprintf("record_entries_%04d_%02d", m.From.Year(), int(m.From.Month()))
		if p := readProblem(plan, f.query, part, need); p != "" {
			t.Errorf("%s, %s: %s", f.name, part, p)
		}
		if len(plan.Touched) > 1 || len(plan.Touched) == 1 && plan.Touched[0] != part {
			t.Errorf("%s, %s: touched %v", f.name, part, plan.Touched)
		}
		got += int(plan.Returned)
		if got > limit {
			break
		}
	}
	return ran
}

// Every statement of every read, for every filter (rare, absent and common values) and the whole trail, over the thirteen
// searchable months and over one hour, for a large and a tiny Organization, with no statistics and with fresh ones, planned for
// any value and for its values, reads only the rows it returns from one partition, within the stated buffers; no read touches an
// archived month; and a read runs at most one statement for each month of its window. Each runs held to its indexes, as the
// program's reads are.
func TestEveryStatementOfAReadReadsOnlyWhatItReturnsFromOneMonth(t *testing.T) {
	s := newSkewed(t)
	for _, stats := range []string{"no statistics", "fresh statistics"} {
		if stats == "fresh statistics" {
			testlib.Analyze(t, s.w.url, "kernel.record_entries")
		}
		for _, c := range readCases(t, s) {
			t.Run(stats+"/"+c.name, func(t *testing.T) {
				ran := s.walk(t, c.mode, c.org, c.f, c.from, c.until)
				most := len(records.Months(c.from, c.until, nil))
				if ran > most || most > records.MaxMonths {
					t.Errorf("%d statements for %d months", ran, most)
				}
				if c.org == s.big && c.f.common && c.whole && ran != 1 {
					t.Errorf("a common value took %d statements: the first month fills the page", ran)
				}
			})
		}
	}
}

// readCase is one read of the matrix: a plan mode, an Organization, a filter and a window.
type readCase struct {
	name        string
	mode        testlib.PlanMode
	org         uuid.UUID
	f           filter
	from, until time.Time
	whole       bool // the window is every searchable month
}

// readCases are the reads of the matrix, for each plan mode, Organization, filter and window. The tiny Organization's rare and
// absent values are the large one's absent ones, so it is read only by its common values and the whole trail.
func readCases(t *testing.T, s skewed) []readCase {
	t.Helper()
	full, fullUntil, err := records.Window(s.now, time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	hour := month(2027, 8).Add(240 * time.Hour)
	windows := []readCase{{name: "thirteen months", from: full, until: fullUntil, whole: true}, {name: "one hour", from: hour, until: hour.Add(time.Hour)}}
	var out []readCase
	for _, mode := range []testlib.PlanMode{testlib.Generic, testlib.Custom} {
		for _, org := range []uuid.UUID{s.big, s.tiny} {
			for _, f := range s.filters() {
				if org == s.tiny && f.value != "" && !f.common {
					continue
				}
				for _, w := range windows {
					out = append(out, readCase{name: fmt.Sprintf("%s/%s/%s/%s", mode, orgName(s, org), f.name, w.name), mode: mode, org: org, f: f, from: w.from, until: w.until, whole: w.whole})
				}
			}
		}
	}
	return out
}

func orgName(s skewed, org uuid.UUID) string {
	if org == s.big {
		return "large"
	}
	return "tiny"
}

// The three ways an earlier design read more than its page: a month with nothing of the filter reads nothing; the bottom of the
// window stops the walk of the index (a one-hour window at the top of a full month reads its hour, not the month below it); and a
// read is never worth compiling.
func TestAReadOfAnEmptyMonthOrANarrowWindowReadsNothingMore(t *testing.T) {
	s := newSkewed(t)
	testlib.Analyze(t, s.w.url, "kernel.record_entries")
	m := month(2027, 6)
	for _, c := range []struct {
		name        string
		f           filter
		from, until time.Time
		want        int64
	}{
		{"a rare kind's empty month", filter{name: "rare", query: "listEntriesOfKind", value: lit(rareKind)}, m, m.AddDate(0, 1, 0), 0},
		{"an absent request", filter{name: "absent", query: "listEntriesOfRequest", value: lit(uuid.NewString())}, m, m.AddDate(0, 1, 0), 0},
		{"an hour at the month's top", filter{name: "whole", query: "listEntries"}, m.Add(1440 * time.Minute), m.Add(1500 * time.Minute), 51},
		{"the last minutes of the month's entries", filter{name: "whole", query: "listEntries"}, m.Add(1495 * time.Minute), m.AddDate(0, 1, 0), 5},
	} {
		for _, mode := range []testlib.PlanMode{testlib.Generic, testlib.Custom} {
			args := []string{uid(s.big)}
			if c.f.value != "" {
				args = append(args, c.f.value)
			}
			args = append(args, ts(c.from), ts(c.until), ts(c.until), uid(uuid.Max), "51")
			plan := testlib.ExplainBound(t, s.w.url, s.big.String(), mode, hold(t), recordsDir(), c.f.query, args...)
			part := fmt.Sprintf("record_entries_%04d_%02d", c.from.Year(), int(c.from.Month()))
			if p := readProblem(plan, c.f.query, part, 51); p != "" || plan.Returned != c.want {
				t.Errorf("%s, %s: %s; returned %d, want %d", c.name, mode, p, plan.Returned, c.want)
			}
		}
	}
}

// A read by id probes the key of each month of the window, planned for any id or for its own: it reads one row, by the keys
// alone, and no month outside the window.
func TestAReadByIDProbesTheKeyOfEachMonth(t *testing.T) {
	s := newSkewed(t)
	id := ledgerfix.Write(t, s.w.url, s.big, []ledgerfix.Entry{{ID: uuid.New(), TxnAt: month(2027, 6).Add(time.Hour)}})[0]
	from, until := records.SearchWindow(s.now)
	archived := fmt.Sprintf("record_entries_%04d_%02d", from.AddDate(0, -1, 0).Year(), int(from.AddDate(0, -1, 0).Month()))
	for _, stats := range []string{"no statistics", "fresh statistics"} {
		if stats == "fresh statistics" {
			testlib.Analyze(t, s.w.url, "kernel.record_entries")
		}
		for _, mode := range []testlib.PlanMode{testlib.Generic, testlib.Custom} {
			plan := testlib.ExplainBound(t, s.w.url, s.big.String(), mode, hold(t), recordsDir(), "getEntry", uid(s.big), uid(id), ts(from), ts(until))
			keys := slices.IndexFunc(plan.Indexes, func(ix string) bool { return !strings.HasSuffix(ix, "_pkey") }) < 0
			if plan.Read != 1 || plan.Returned != 1 || len(plan.SeqScans) != 0 || !keys || slices.Contains(plan.Touched, archived) {
				t.Errorf("%s, %s: read %d by %v, touched %v", stats, mode, plan.Read, plan.Indexes, plan.Touched)
			}
			// Each month a probe of its key: a few pages for the month that holds it and the root of the others.
			if plan.Buffers > int64(4*len(plan.Touched)+4) {
				t.Errorf("%s, %s: %d buffers for %d months", stats, mode, plan.Buffers, len(plan.Touched))
			}
		}
	}
}

// Every read of the ledger names the Organization in the condition of every index it scans, so the wall's policy is the second
// layer and not the only one: each month's statement of each filter, a read by id, and a read of private fields.
func TestEveryReadOfTheLedgerNamesTheOrganizationInEveryIndexItScans(t *testing.T) {
	s := newSkewed(t)
	testlib.Analyze(t, s.w.url, "kernel.record_entries")
	m := month(2027, 6)
	window := []string{ts(m), ts(m.AddDate(0, 1, 0)), ts(m.AddDate(0, 1, 0)), uid(uuid.Max), "51"}
	reads := map[string][]string{"getEntry": {uid(s.big), uid(uuid.New()), ts(m), ts(m.AddDate(0, 1, 0))}, "getPrivate": {uid(s.big), uid(uuid.New()), ts(m.Add(time.Hour))}}
	for _, f := range s.filters() {
		args := []string{uid(s.big)}
		if f.value != "" {
			args = append(args, f.value)
		}
		reads[f.query+" "+f.name] = append(args, window...)
	}
	for name, args := range reads {
		query, _, _ := strings.Cut(name, " ")
		for _, mode := range []testlib.PlanMode{testlib.Generic, testlib.Custom} {
			plan := testlib.ExplainBound(t, s.w.url, s.big.String(), mode, hold(t), recordsDir(), query, args...)
			if len(plan.IndexConds) == 0 || len(plan.SeqScans) != 0 {
				t.Errorf("%s, %s: scans %v by no index", name, mode, plan.SeqScans)
			}
			for _, cond := range plan.IndexConds {
				if !strings.Contains(cond, "(org_id = ") {
					t.Errorf("%s, %s: an index scanned on %s, which does not name the Organization", name, mode, cond)
				}
			}
		}
	}
}
