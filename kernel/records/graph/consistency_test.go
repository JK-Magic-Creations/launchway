package graph_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

func lockfiles(of string) graph.EvidenceScope {
	return graph.EvidenceScope{Source: "notes.lockfiles", About: repo(of)}
}

// disagreement says how the things the evidence of the scopes says differ from the evidenced things the graph holds; "" when they
// are the same, no more and no fewer.
func (w *world) disagreement(scopes []graph.EvidenceScope) string {
	w.t.Helper()
	org := w.a.Organization().ID()
	said, held := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
	w.read(w.a, func(ctx context.Context, tx tenancy.Tx) error {
		for _, s := range scopes {
			ids, err := graph.Said(ctx, tx, org, graph.ScopeID(org, "notes", s))
			if err != nil {
				return err
			}
			for _, id := range ids {
				said[id] = true
			}
		}
		return nil
	})
	for _, s := range w.spans(w.a, false) {
		if s.kind == "notes.package" && s.holds() {
			held[s.from] = true
		}
	}
	for _, s := range w.spans(w.a, true) {
		if s.kind == "notes.uses" && s.holds() {
			held[graph.EdgeSubject(org, s.kind, s.from, s.to)] = true
		}
	}
	if !maps.Equal(said, held) {
		return fmt.Sprintf("the evidence says %d things and the graph holds %d", len(said), len(held))
	}
	return ""
}

// agree fails the test unless the evidence and the graph say the same.
func (w *world) agree(after string, scopes []graph.EvidenceScope) {
	w.t.Helper()
	if diff := w.disagreement(scopes); diff != "" {
		w.t.Fatalf("after %s: %s", after, diff)
	}
}

// pages says a run of a scope a page at a time and stops after at most stop pages.
func (w *world) pages(s graph.EvidenceScope, run int64, size, stop int, items []graph.Evidence, after func()) {
	w.t.Helper()
	items = slices.Clone(items)
	if err := w.speak(w.a, func(_ context.Context, u *graph.Units, unit *work.Unit) error { return u.SortEvidence(unit, items) }); err != nil {
		w.t.Fatal(err)
	}
	var cursor graph.EvidenceCursor
	for range stop {
		n := min(size, len(items))
		r, err := w.page(w.a, graph.EvidencePage{Scope: s, Run: run, Commit: fmt.Sprint("c", run), Total: len(items), After: cursor, Items: items[:n], Last: n == len(items)})
		if err != nil {
			w.t.Fatal(err)
		}
		after()
		if r.Done {
			return
		}
		items, cursor = items[r.Taken:], r.Next
	}
}

func names(prefix string, n int) (out []string) {
	for i := range n {
		out = append(out, fmt.Sprintf("%s%02d", prefix, i))
	}
	return out
}

// A run that stops after its first page, which took nodes away and left their edges for later pages, is followed by one that says
// everything again: every edge holds.
func TestAStoppedRunAndARunThatRevertsItLoseNoEdge(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.repos("one")
	all := uses("one", "go.mod", names("p", 40)...)
	w.mustSay("one", 1, 100, all)
	w.pages(manifests("one"), 2, 20, 1, uses("one", "go.mod", names("p", 20)...), func() {})
	w.mustSay("one", 3, 100, all)
	w.wantHolding(40, 40)
	if diff := w.disagreement([]graph.EvidenceScope{manifests("one")}); diff != "" {
		t.Errorf("after the third run: %s", diff)
	}
}

// One source drops half of what it said and, between its pages, another says all of it: every edge holds.
func TestAnotherSourceBetweenThePagesOfADropLosesNoEdge(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.repos("one")
	all := uses("one", "go.mod", names("p", 40)...)
	w.mustSay("one", 1, 100, all)
	said := false
	w.pages(manifests("one"), 2, 20, 10, uses("one", "go.mod", names("p", 20)...), func() {
		if !said {
			said = true
			w.pages(lockfiles("one"), 1, 100, 1, uses("one", "go.sum", names("p", 40)...), func() {})
		}
	})
	w.wantHolding(40, 40)
	if diff := w.disagreement([]graph.EvidenceScope{manifests("one"), lockfiles("one")}); diff != "" {
		t.Errorf("after both: %s", diff)
	}
}

// dice are numbers that look like chance and are the same on every run of a seed.
type dice struct{ seed, n uint64 }

func (d *dice) roll(of int) int {
	d.n++
	sum := sha256.Sum256(fmt.Append(nil, d.seed, " ", d.n))
	return int(sum[0]) % of
}

// Random runs of two sources about two repositories, with stops, drops and reverts to what was said before: after every page the
// evidence and the graph say the same.
func TestTheGraphHoldsWhatTheEvidenceSaysAfterRandomRuns(t *testing.T) {
	for seed := range uint64(3) {
		t.Run(fmt.Sprint("seed ", seed), func(t *testing.T) {
			w := newWorld(t, graph.Settings{})
			w.repos("one", "two")
			scopes := []graph.EvidenceScope{manifests("one"), manifests("two"), lockfiles("one"), lockfiles("two")}
			random := &dice{seed: seed}
			var before [][]string
			for run := range 30 {
				s := scopes[random.roll(len(scopes))]
				if random.roll(8) == 0 {
					w.dropAndReopen(s)
					w.agree("a drop", scopes)
					continue
				}
				var said []string
				if len(before) > 0 && random.roll(3) == 0 {
					said = before[random.roll(len(before))]
				} else {
					for _, p := range names("p", 8) {
						if random.roll(2) == 0 {
							said = append(said, p)
						}
					}
					before = append(before, said)
				}
				stop := 100
				if random.roll(3) == 0 {
					stop = 1 + random.roll(3)
				}
				w.pages(s, int64(run+1), 1+random.roll(5), stop, uses(s.About.Key, s.Source, said...), func() {
					w.agree(fmt.Sprintf("run %d of %s about %s", run+1, s.Source, s.About.Key), scopes)
				})
			}
			if diff := w.disagreement(scopes); diff != "" {
				t.Errorf("after the last run: %s", diff)
			}
		})
	}
}

func (w *world) dropAndReopen(s graph.EvidenceScope) {
	w.t.Helper()
	if err := w.drop(w.a, s); err != nil {
		w.t.Fatal(err)
	}
	if err := w.speak(w.a, func(ctx context.Context, u *graph.Units, unit *work.Unit) error { return u.ReopenIn(ctx, unit, s) }); err != nil {
		w.t.Fatal(err)
	}
}

// An edge that has flapped to the most spans it may does not stop its scope from being said: its last span holds again, and the
// write says so.
func TestAnEdgeAtItsMostSpansHoldsAgainAndDoesNotRefuseTheScope(t *testing.T) {
	w := newWorld(t, graph.Settings{ReopenGap: graph.Gap(0), MaxEdgeSpans: 2})
	w.repos("one")
	with, without := uses("one", "go.mod", "a", "b"), uses("one", "go.mod", "b")
	for run, said := range [][]graph.Evidence{with, without, with, without} {
		w.mustSay("one", int64(run+1), 100, said)
	}
	got := w.mustSay("one", 5, 100, with)
	if got.EdgesAtLimit != 1 || got.EdgesBegun != 1 {
		t.Errorf("the fifth run changed %+v", got)
	}
	w.wantHolding(2, 2)
	w.agree("a flapping edge", []graph.EvidenceScope{manifests("one")})
}

// No key, file, property or commit holds a control character, a direction mark or bytes that are not text; a failure records why
// whatever the reason holds.
func TestTextThatDoesNotReadAsItIsIsRefused(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.repos("one")
	for name, bad := range map[string]string{"a NUL": "a\x00b", "a line break": "a\nb", "a direction mark": "a\u202eb", "not text": "a\xffb"} {
		if _, err := w.write(w.a, graph.Batch{Nodes: []graph.Node{{Ref: repo(bad), How: graph.Observed}}}); !errors.Is(err, graph.ErrBadWrite) {
			t.Errorf("%s in a key: %v", name, err)
		}
		if _, err := w.write(w.a, graph.Batch{Nodes: []graph.Node{repoNode("two", bad)}}); !errors.Is(err, graph.ErrBadWrite) {
			t.Errorf("%s in a property: %v", name, err)
		}
		if _, err := w.say(w.a, manifests("one"), 1, 10, uses("one", bad, "p")); !errors.Is(err, graph.ErrBadWrite) {
			t.Errorf("%s in a file: %v", name, err)
		}
		if _, err := w.page(w.a, graph.EvidencePage{Scope: manifests("one"), Run: 1, Commit: bad, Last: true}); !errors.Is(err, graph.ErrBadWrite) {
			t.Errorf("%s in a commit: %v", name, err)
		}
		if err := w.speak(w.a, func(ctx context.Context, u *graph.Units, unit *work.Unit) error {
			return u.FailIn(ctx, unit, manifests("one"), 1, "c1", bad+strings.Repeat("x", 2000))
		}); err != nil {
			t.Errorf("%s in a reason: %v", name, err)
		}
	}
	if err := w.speak(w.a, func(ctx context.Context, u *graph.Units, unit *work.Unit) error {
		state, err := u.EvidenceIn(ctx, unit, manifests("one"))
		if !strings.HasPrefix(state.Failure, "a") || strings.ContainsAny(state.Failure, "\x00\n\u202e") || len(state.Failure) > 1000 {
			t.Errorf("the reason kept: %q", state.Failure)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// A failure of a run names the commit of that run: the same number with another commit is stale, as a page of it is.
func TestAFailureOfAnotherCommitOfTheSameRunIsStale(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	w.repos("one")
	w.mustSay("one", 1, 10, uses("one", "go.mod", "p"))
	err := w.speak(w.a, func(ctx context.Context, u *graph.Units, unit *work.Unit) error {
		return u.FailIn(ctx, unit, manifests("one"), 1, "another", "no")
	})
	if !errors.Is(err, graph.ErrStaleRun) {
		t.Errorf("another commit of run 1: %v", err)
	}
}

// A scope holds at most so many bytes of text, and an Organization at most so many scopes, dropped ones included.
func TestAScopeAndAnOrganizationAreHeldToTheirLimits(t *testing.T) {
	w := newWorld(t, graph.Settings{MaxScopeBytes: 2000, MaxScopes: 2})
	w.repos("one", "two", "three")
	long := strings.Repeat("f", 500)
	_, err := w.say(w.a, manifests("one"), 1, 100, uses("one", long, names("p", 4)...))
	if !errors.Is(err, graph.ErrScopeFull) {
		t.Errorf("a run of more bytes than a scope holds: %v", err)
	}
	w.wantHolding(0, 0)
	w.mustSay("one", 2, 100, uses("one", long, "a"))
	w.mustSay("one", 3, 100, uses("one", long, "b")) // what is replaced no longer counts
	w.mustSay("two", 1, 100, uses("two", "go.mod", "a"))
	if _, err = w.say(w.a, manifests("three"), 1, 100, uses("three", "go.mod", "a")); !errors.Is(err, graph.ErrTooManyScopes) {
		t.Errorf("a third scope: %v", err)
	}
	if err = w.drop(w.a, manifests("two")); err != nil {
		t.Fatal(err)
	}
	if _, err = w.say(w.a, manifests("three"), 1, 100, uses("three", "go.mod", "a")); !errors.Is(err, graph.ErrTooManyScopes) {
		t.Errorf("a third scope after a drop: %v", err)
	}
	w.mustSay("one", 4, 100, uses("one", long, "a")) // a scope that is there is said as before
}

// The first large write of an Organization runs before the planner knows anything of the table. The probes of the node that holds
// walk the key of the nodes even so: walking the holding spans of the Organization for each node made a first run of 100,000
// things take five times as long.
func TestTheNodeProbesOfAWriteWalkTheKeyWithNoStatistics(t *testing.T) {
	w := newWorld(t, graph.Settings{})
	var b graph.Batch
	for _, n := range names("n", 1000) {
		b.Nodes = append(b.Nodes, repoNode(n, "main"))
	}
	w.mustWrite(b)
	org := w.a.Organization().ID()
	var ids []uuid.UUID
	var props, hows []string
	for _, n := range names("n", 200) {
		ids = append(ids, graph.NodeID(org, "notes.repository", n))
		props, hows = append(props, `{"branch":"other"}`), append(hows, "observed")
	}
	jsons := strings.Replace(texts(props...), "::text[]", "::jsonb[]", 1)
	hold := testlib.GeneratedQuery(t, "kernel/data", "holdToIndexes")
	for query, args := range map[string][]string{
		"missingNodes":    {uids(ids...), uid(org)},
		"nodesNotAsGiven": {uids(ids...), jsons, texts(hows...), uid(org)},
		"endChangedNodes": {"'r'", uid(org), uids(ids...), jsons, texts(hows...), "'notes'"},
	} {
		plan := testlib.ExplainBound(t, w.url, org.String(), testlib.Custom, hold, "kernel/records/internal/recordsdb", query, args...)
		if plan.Read > 4*int64(len(ids)) {
			t.Errorf("%s read %d rows for %d nodes, walking %v", query, plan.Read, len(ids), plan.Indexes)
		}
	}
}
