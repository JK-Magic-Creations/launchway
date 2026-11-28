package engine

import (
	"errors"
	"testing"
	"time"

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
					if _, err := e.DecideAs(id, "approve", true, b, ""); err != nil {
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
				_, err := e.DecideAs(id, "approve", approve, c.who, "")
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
