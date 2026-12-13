package records_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
)

// skewed is a trail of thirteen months in which one kind, one actor and one thing make up most entries, a few others share the
// rest, and one rare kind, actor and thing appear once, in the oldest month: the worst case for a read that walks the key.
type skewed struct {
	w                        *world
	org                      uuid.UUID
	ids                      []uuid.UUID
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
	s.ids = ledgerfix.Write(t, w.url, s.org, all)
	testlib.Analyze(t, w.url, "kernel.record_entries")
	var err error
	if s.from, s.until, err = records.Window(time.Date(2028, 2, 10, 12, 0, 0, 0, time.UTC), time.Time{}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	return s
}

func lit(s string) string            { return "'" + s + "'" }
func ts(at time.Time) string         { return lit(at.Format(time.RFC3339Nano)) + "::timestamptz" }
func uid(id uuid.UUID) string        { return lit(id.String()) + "::uuid" }
func (s skewed) top() string         { return uid(uuid.Max) }
func (s skewed) orgLit() string      { return uid(s.org) }
func (s skewed) window() []string    { return []string{ts(s.from), ts(s.until)} }
func recordsDir() string             { return "kernel/records/internal/recordsdb" }
func (s skewed) page() string        { return fmt.Sprint(records.DefaultPageSize + 1) }
func (s skewed) maxDiscarded() int64 { return int64(records.DefaultPageSize + 1) }

// A search by kind, actor or thing reads its page from the index that starts with the Organization and that filter, whatever the
// value: a rare one (one entry, in the oldest month), one that no entry has, and the one most entries have. No plan walks the key
// and throws away the entries of other values, so the rows a page throws away stay within the page.
func TestASearchByKindActorOrThingReadsItsOwnIndexAndThrowsAwayNoMoreThanAPage(t *testing.T) {
	s := newSkewed(t)
	for _, f := range []struct {
		filter, query, column string
		rare, absent, common  string
	}{
		{"kind", "listEntriesOfKind", "topic", lit(rareKind), lit("api.none"), lit(commonKind)},
		{"actor", "listEntriesOfActor", "actor_ref", uid(s.rareActor), uid(uuid.New()), uid(s.commonActor)},
		{"target", "listEntriesOfTarget", "target_id", uid(s.rareTarget), uid(uuid.New()), uid(s.commonTarget)},
	} {
		for _, v := range []struct{ name, value string }{{"rare", f.rare}, {"absent", f.absent}, {"common", f.common}} {
			args := append([]string{s.orgLit(), v.value, s.top()}, append(s.window(), s.page())...)
			plan := testlib.ExplainGenericBound(t, s.w.url, s.org.String(), recordsDir(), f.query, args...)
			t.Logf("%-6s %-6s indexes %d, seq scans %v, rows %d, discarded %d", f.filter, v.name, len(plan.Indexes), plan.SeqScans, plan.Returned, plan.Discarded)
			if len(plan.SeqScans) != 0 || len(plan.Indexes) == 0 {
				t.Errorf("%s %s: seq scans %v, indexes %v", f.filter, v.name, plan.SeqScans, plan.Indexes)
			}
			for _, ix := range plan.Indexes {
				if !strings.Contains(ix, "_"+f.column+"_") {
					t.Errorf("%s %s read the index %s, not its own", f.filter, v.name, ix)
				}
			}
			if plan.Discarded > s.maxDiscarded() {
				t.Errorf("%s %s threw away %d rows, more than a page (%d)", f.filter, v.name, plan.Discarded, s.maxDiscarded())
			}
		}
	}
	// The trail itself reads its page from the key; a request looks at no more than its stretch.
	plain := testlib.ExplainGenericBound(t, s.w.url, s.org.String(), recordsDir(), "listEntries", append([]string{s.orgLit(), s.top()}, append(s.window(), s.page())...)...)
	if plain.Discarded > s.maxDiscarded() || len(plain.SeqScans) != 0 {
		t.Errorf("the trail threw away %d rows (seq scans %v)", plain.Discarded, plain.SeqScans)
	}
	edge := s.ids[len(s.ids)-records.ScanSize]
	req := testlib.ExplainGenericBound(t, s.w.url, s.org.String(), recordsDir(), "listEntriesOfRequest",
		append([]string{s.orgLit(), s.top(), uid(edge)}, append(s.window(), lit("req-none"), s.page())...)...)
	if req.Discarded > records.ScanSize || len(req.SeqScans) != 0 {
		t.Errorf("a request threw away %d rows, more than its stretch (seq scans %v)", req.Discarded, req.SeqScans)
	}
}

// Every read of the ledger names the Organization in the condition of every index it scans, as its own parameter: the wall is
// the second layer, not the only one. A read that left the Organization to the wall alone would show the wall's condition here
// and not the parameter.
func TestEveryReadOfTheLedgerNamesTheOrganizationInEveryIndexItScans(t *testing.T) {
	s := newSkewed(t)
	june := month(2027, 6)
	inJune := s.ids[4*skewPerMonth+700]
	win := s.window()
	pageArgs := func(head ...string) []string { return append(append(head, win...), s.page()) }
	for _, c := range []struct {
		query string
		args  []string
	}{
		{"listEntries", pageArgs(s.orgLit(), s.top())},
		{"listEntriesOfKind", pageArgs(s.orgLit(), lit(commonKind), s.top())},
		{"listEntriesOfActor", pageArgs(s.orgLit(), uid(s.commonActor), s.top())},
		{"listEntriesOfTarget", pageArgs(s.orgLit(), uid(s.commonTarget), s.top())},
		{"listEntriesOfRequest", append([]string{s.orgLit(), s.top(), uid(uuid.Nil)}, append(win, lit("req-none"), s.page())...)},
		{"scanEdge", append([]string{s.orgLit(), s.top()}, append(win, fmt.Sprint(records.ScanSize))...)},
		{"getEntry", []string{s.orgLit(), uid(inJune), ts(june), ts(june.AddDate(0, 1, 0))}},
		{"getPrivate", []string{s.orgLit(), uid(inJune), ts(june.Add(700 * time.Minute))}},
	} {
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
