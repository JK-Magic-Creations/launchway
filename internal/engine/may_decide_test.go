package engine

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

const gatedByNamed = `
pipeline: demo
steps:
  build: {image: x, run: b}
  approve:
    kind: approval
    needs: build
    message: Deploy?
    approvers: { groups: [release-managers], users: [zoe], count: 2 }
  deploy: {image: x, run: d, needs: approve}
`

// MayDecide must say exactly what DecideAs would do, for approving and rejecting, in each case: the list of Clearances
// that wait on a person and the action on one can never disagree.
func TestMayDecideEqualsTheDecisionPath(t *testing.T) {
	type tc struct {
		name    string
		who     Decider
		self    bool          // self-approval allowed on the installation
		before  []Decider     // people who approved already
		wait    time.Duration // the clock moves on before the question
		approve bool          // may approve
		reject  bool          // may reject
	}
	dana := Decider{Actor: "dana", Groups: []string{"release-managers"}} // started the run
	cases := []tc{
		{name: "a person of the approvers' group", who: ann, approve: true, reject: true},
		{name: "a user the list names", who: Decider{Actor: "zoe"}, approve: true, reject: true},
		{name: "someone not named", who: Decider{Actor: "eve", Groups: []string{"devs"}}},
		{name: "the starter, self-approval off: may only reject", who: dana, reject: true},
		{name: "the starter, self-approval allowed", who: dana, self: true, approve: true, reject: true},
		{name: "already approved: may only reject", who: ann, before: []Decider{ann}, reject: true},
		{name: "expired", who: ann, wait: 25 * time.Hour},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			open := func() (*Engine, string) {
				self, clk := c.self, newClock()
				e, err := Open(Options{Database: testdb.New(t), LeaseTTL: ttl, Now: clk.Now, AllowSelfApproval: &self})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { e.Close() })
				id := create(t, e, gatedByNamed, onMain) // started by dana
				ok(t, e, take(t, e), nil)
				for _, b := range c.before {
					if _, err := e.DecideAs(e.LiveScope(), id, "approve", true, b, ""); err != nil {
						t.Fatal(err)
					}
				}
				clk.Add(c.wait)
				return e, id
			}
			for _, approve := range []bool{true, false} {
				e, id := open()
				ap, rj := e.MayDecide(id, "approve", c.who)
				got, want := rj, c.reject
				if approve {
					got, want = ap, c.approve
				}
				if (got == nil) != want {
					t.Fatalf("approve=%v: MayDecide says %v, expected may=%v", approve, got, want)
				}
				_, err := e.DecideAs(e.LiveScope(), id, "approve", approve, c.who, "")
				if (err == nil) != (got == nil) || (err != nil && !errors.Is(err, errKind(got))) {
					t.Fatalf("approve=%v: MayDecide %v but DecideAs %v", approve, got, err)
				}
			}
		})
	}
}

// errKind is the sentinel an error wraps, so two refusals can be compared by kind.
func errKind(err error) error {
	for _, k := range []error{ErrForbidden, ErrConflict, ErrNotFound, ErrInvalid} {
		if errors.Is(err, k) {
			return k
		}
	}
	return err
}

// The same for a Clearance of a change: the person who wrote a commit of it, or started it, or is known by a commit author's
// address, may reject it but not approve it, and MayDecide says so before DecideChange does, for approving and rejecting.
func TestMayDecideEqualsTheDecisionPathForAChange(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	addPeople(t, e, "ann", "bob", "cy")
	if _, err := e.db.Exec(`UPDATE users SET email = 'bob@example.com', email_verified = 1 WHERE username = 'bob'`); err != nil {
		t.Fatal(err)
	}
	e.SetChangeRange(func(project, to, from string) (ChangeRange, bool) {
		return ChangeRange{Files: 3, Paths: []string{"src/a.go"}, Authors: []CommitAuthor{{Name: "Bob", Email: "Bob@Example.com"}, {Name: "Zed", Email: "zed@elsewhere.test"}}}, true
	})
	t.Cleanup(func() { e.SetChangeRange(nil) })
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.0")
	c := theChange(t, e, id)
	people := []struct {
		who     ChangeDecider
		approve bool // may approve
	}{
		{ChangeDecider{Actor: "bob"}, false},                                             // wrote a commit
		{ChangeDecider{Actor: "ann"}, false},                                             // started it
		{ChangeDecider{Actor: "someone", Emails: []string{"ZED@elsewhere.test"}}, false}, // known by a commit author's address
		{ChangeDecider{Actor: "cy"}, true},
	}
	for _, p := range people {
		ap, rj := e.MayDecide(c.RunID, c.StepID, Decider{Actor: p.who.Actor, Emails: p.who.Emails})
		if (ap == nil) != p.approve || rj != nil {
			t.Fatalf("%s: MayDecide approve=%v reject=%v, want may approve=%v and may reject", p.who.Actor, ap, rj, p.approve)
		}
		if !p.approve {
			if _, err := e.DecideChange(c.ID, true, p.who, ""); !errors.Is(err, ErrForbidden) || !errors.Is(ap, ErrForbidden) {
				t.Fatalf("%s: the decision says %v, MayDecide %v", p.who.Actor, err, ap)
			}
		}
	}
	// A person who has already decided on it may not decide again.
	if _, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "cy"}, ""); err != nil {
		t.Fatal(err)
	}
	if ap, _ := e.MayDecide(c.RunID, c.StepID, Decider{Actor: "cy"}); ap == nil {
		t.Fatal("MayDecide offers a second approval by the same person")
	}
}

// WhereIn splits a long list into several IN lists joined by OR, so a person in several hundred Repositories does not hit the
// database's limit of bound values, and every Repository of every chunk is found (SQLite, and PostgreSQL when the suite runs on it).
func TestWhereInWithMoreThanOneChunk(t *testing.T) {
	e, _ := newEngine(t)
	for _, p := range []string{"repo-first", "repo-middle", "repo-last", "repo-never"} {
		if _, err := e.CreateRun(e.LiveScope(), NewRun{Project: p, Pipeline: parse(t, fanIn), Trigger: Trigger{Event: "push", Branch: "main", Actor: "ann"}, Source: Source{Kind: "dir", Path: "/tmp"}}); err != nil {
			t.Fatal(err)
		}
	}
	names := make([]string, 0, 900)
	for i := 0; i < 900; i++ {
		names = append(names, fmt.Sprintf("filler-%04d", i))
	}
	names[3], names[600], names[899] = "repo-first", "repo-middle", "repo-last" // one in each of three chunks
	cond, args := store.WhereIn("project", names)
	if !strings.Contains(cond, " OR ") || len(args) != 900 {
		t.Fatalf("expected several chunks: %q with %d values", cond, len(args))
	}
	got, err := e.ListRuns(RunFilter{Cond: cond, CondArgs: args, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, r := range got {
		seen[r.Project] = true
	}
	if len(got) != 3 || !seen["repo-first"] || !seen["repo-middle"] || !seen["repo-last"] || seen["repo-never"] {
		t.Fatalf("found %d runs of %v", len(got), seen)
	}
}
